# batch65-go-safety-auth-11

模块路径：`gsb/batch65-go-safety-auth-11`
包名：`task`
实现文件：`credential_dormancy_clock.go`
用例目录：`tests/`

## 题面

一批长期无人使用的凭据在新策略上线后仍然可以通过认证，按规则它们本应先进入休眠；另有运维反馈，只是在清单里看了一眼状态，原本该休眠的凭据就被重新算作活跃；还有凭据完成持有证明后立即又回到休眠，恢复等于没有生效。需要把活跃度判定与恢复流程收敛到一个模块中。这些问题在多个服务实例上同时出现，单看一条记录无法判断问题出在判定、读取还是恢复阶段。

范围是模块 `gsb/batch65-go-safety-auth-11` 的文件 `credential_dormancy_clock.go`，包名 `task`，核心类型 `CredentialDormancyClock`，负责登记凭据、记录最近成功使用步、判定休眠、受理带外持有证明并完成恢复，以及状态读取与快照往返。逻辑步由外部推进，模块不读取系统时间。所有错误以导出的错误变量返回，调用方按名称区分。

公开接口：NewCredentialDormancyClock(cfg DormancyConfig) *CredentialDormancyClock；Config() DormancyConfig；SetStep(step int64) error；CurrentStep() int64；Register(credentialID, secret, recoveryProof string) error；RegisterWithThreshold(credentialID, secret, recoveryProof string, threshold int64) error；Disable(credentialID string) error；Authenticate(credentialID, secret string) (AuthResult, error)；BeginRestore(credentialID string) (RestoreChallenge, error)；CompleteRestore(credentialID, challengeID, proof string) error；Status(credentialID string) (CredentialStatus, bool)；List() []CredentialStatus；Stats() DormancyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 凭据标识、口令与恢复证明都不能为空白；阈值不能为负；重复登记同一标识返回 ErrCredentialExists。
2. 登记把最近使用步写成当前步，逻辑步从 0 起；凭据代际从 1 起按登记顺序单调递增；未显式指定阈值时使用配置里的默认值。
3. 逻辑步只能前进；写入更小的步返回 ErrStepRegression 且当前步不变，写入相同步视为成功。
4. 最近使用步与当前步之差大于阈值时凭据转为休眠；差值等于阈值时仍算活跃。
5. 休眠凭据即使口令正确也返回 ErrCredentialDormant；停用凭据返回 ErrCredentialDisabled；口令错误返回 ErrSecretMismatch；认证、停用未知凭据返回 ErrCredentialNotFound，重复停用视为成功。
6. 认证成功才把最近使用步推进到判定开始时的步；判定开始后步再前进不影响本次结果，也不能让已休眠的凭据因竞争通过。
7. 查看单条状态、按标识升序列出清单与读取统计只做判定，不得刷新最近使用步，反复查看后的认证结论必须不变。
8. 只有休眠凭据可以发起恢复；活跃凭据返回 ErrRestoreNotNeeded，未知凭据返回 ErrCredentialNotFound，已有未完成挑战时返回同一挑战。
9. 完成恢复必须同时提供匹配的挑战标识与恢复证明；挑战标识不匹配返回 ErrNoRestore，证明错误返回 ErrRestoreMismatch，本次挑战作废且凭据保持休眠。
10. 恢复成功后凭据回到活跃，并同步推进最近使用步；代际保持不变；停用优先于休眠，停用凭据不能借恢复回到活跃。
11. 快照保留凭据记录、状态、最近使用步、阈值、代际、未完成挑战与全部计数；恢复快照后未完成挑战仍可继续，新挑战标识不得与旧标识重复。
12. 恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；统计按当前状态分别计数活跃、休眠、待恢复与停用凭据，并累计成功认证、拒绝、恢复与恢复失败次数。

硬约束：认证、休眠判定与恢复必须看到一致状态，已休眠凭据不得因并发认证通过；最近使用步、挑战与计数必须随快照往返；逻辑步与凭据代际只增不减。

请交回阈值边界上活跃与休眠两种结论、反复查看清单前后同一凭据的认证结果，以及恢复前后代际是否保持一致。

## 运行方式

```bash
go test ./...
```
