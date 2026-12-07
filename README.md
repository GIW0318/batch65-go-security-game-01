# batch65-go-safety-other-01

模块路径：`gsb/batch65-go-safety-other-01`
包名：`task`
实现文件：`consent_grant_registry.go`
用例目录：`tests/`

## 题面

同一主体在撤回同意后，旧凭据仍被下游用途继续使用；再次授予后旧版本凭据又被重新识别为有效；一条下游用途同时由两条凭据支撑时，失效判定只看了其中一条。结果是对外导出的用途已经失去授权支撑，审计却仍显示有效。范围是 gsb/batch65-go-safety-other-01 的 consent_grant_registry.go，包名 task，核心类型 ConsentGrantRegistry，负责签发同意凭据、按目的消费、按主体与目的撤回、登记支撑关系并级联失效。

公开接口：NewConsentGrantRegistry(cfg ConsentConfig) *ConsentGrantRegistry；Config() ConsentConfig；Grant(subject string, purposes []string, issuer string) (ConsentGrant, error)；Consume(grantID, purpose, useID string) (PurposeUse, error)；Link(childUseID, parentUseID string) error；Revoke(subject string, purposes []string) (int, error)；GrantByID(grantID string) (ConsentGrant, bool)；UseByID(useID string) (PurposeUse, bool)；GrantsOf(subject string) []ConsentGrant；Stats() ConsentStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 每次授予生成一条凭据，绑定主体、目的集合、授予方与版本；主体或授予方为空、目的含空串返回 ErrInvalidRequest；目的按字典序去重保存；目的集合为空的授予按无效请求拒绝，空集合不得解释为全部目的。
2. 版本按主体单调递增：新凭据版本等于该主体已有最高版本加一；凭据标识由主体与版本决定，不同版本标识不同。
3. 每主体凭据数受 MaxGrantsPerSubject 限制，达到上限返回 ErrGrantBudget；单条凭据目的数受 MaxPurposesPerGrant 限制，超出返回 ErrPurposeBudget。
4. 消费只能在凭据的目的集合内进行；目的不在集合内返回 ErrPurposeNotGranted，且不消耗凭据、不产生下游用途；凭据已撤回返回 ErrGrantRevoked，不存在返回 ErrGrantNotFound。
5. 同一用途标识重复消费同一凭据同一目的时返回首次结果，不重复计数；用途标识已被另一凭据或另一目的占用返回 ErrInvalidRequest。
6. 撤回按主体与目的生效：撤回版本取该主体当时最高凭据版本，目的包含被撤回目的且版本不高于撤回版本的凭据立即失效；撤回返回本次新失效的凭据数。
7. 同一撤回请求重复提交只生效一次，第二次返回 0 且不改变凭据与用途状态；撤回版本之后新增的凭据不受该次撤回影响，再次授予必须得到更高版本，旧版本不得复活。
8. 由失效凭据支撑的下游用途逐级失效；支撑关系用 Link 登记，子用途深度等于父用途深度加一，超过 MaxLinkDepth 返回 ErrLinkDepth；循环支撑与不存在的用途按无效请求拒绝。
9. 同一用途可登记多条支撑，只要还有一条有效支撑路径且自身凭据有效，用途保持有效；支撑方失效而自身凭据仍有效时，用途随失效支撑一起失效。
10. 用途状态取 active 与 invalid，凭据状态取 active 与 revoked；撤回、凭据失效与下游级联失效在同一临界区提交，不得出现凭据已失效而用途仍有效的中间状态。
11. 快照保留凭据、用途、支撑关系、撤回记录与版本计数；恢复后旧版本凭据仍然失效，再授予从原版本继续递增；恢复失败返回 ErrBadSnapshot，现有状态不变。
12. 撤回与消费并发到达时以临界区提交顺序为准：撤回先提交则消费返回 ErrGrantRevoked，消费先提交则其用途随撤回一并失效。

硬约束：凭据版本只增不减，撤回版本之后不得复活旧版本（单调）；撤回、凭据失效与下游级联失效必须在同一临界区提交，不得出现部分失效（原子性）；每主体凭据数、单凭据目的数与支撑链深度都必须封顶，达到上限即失败关闭（上限）。

请交回目的集合外的消费拒绝结果、撤回后的级联失效用途数，以及重复授予得到的版本序列。

## 运行方式

```bash
go test ./...
```
