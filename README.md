# batch65-go-safety-auth-05

模块路径：`gsb/batch65-go-safety-auth-05`
包名：`task`
实现文件：`recovery_activation_window.go`
用例目录：`tests/`

## 题面

身份认证的恢复凭据切换出现了三段不一致：新凭据登记后还没到冷却截止就被激活；激活时旧凭据没有被同时作废，两个凭据在一段时间里都能用；冷却期内撤销新凭据后，旧凭据反而被一并清掉。根因是激活只看记录是否存在，没有把登记步、冷却截止、撤销标记与当前可用凭据放进同一个原子迁移。需要在模块 gsb/batch65-go-safety-auth-05 的文件 recovery_activation_window.go 中实现包名 task、核心类型 RecoveryActivationWindow 的恢复凭据激活窗口：登记后进入冷却、到期激活、冷却期撤销、丢弃当前凭据与快照恢复。

公开接口：NewRecoveryActivationWindow(cfg RecoveryConfig) *RecoveryActivationWindow；Config() RecoveryConfig；SetStep(step int) error；Step() int；RegisterCredential(credentialID string) (ActivationRecord, error)；Revoke(credentialID string) error；Activate(credentialID string) (ActivationRecord, error)；DropActive() error；ActiveCredential() (string, bool)；Record(credentialID string) (ActivationRecord, bool)；Status(credentialID string) string；Stats() RecoveryStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. SetStep 只接受不小于当前步的值，回退返回 ErrStepRollback 且当前步不变；负数返回 ErrInvalidRequest；Step 返回当前逻辑步。
2. RegisterCredential 要求凭据标识非空；同一标识已有记录（任何状态）返回 ErrCredentialExists；账号已有一条未激活记录时再登记返回 ErrPendingExists，后到者不得覆盖前一条。
3. 登记时按当前步与配置的冷却步数一次算出激活步，之后任何请求都不得改写该值；冷却步数小于等于 0 时激活步等于登记步。
4. 新记录初始为 pending；当前步达到激活步后状态变为 ready；激活成功后为 active；撤销后为 revoked；被替换后为 superseded；被丢弃后为 dropped。
5. Activate 在未到激活步时返回 ErrNotReady，且当前可用凭据与记录状态都不变；已撤销返回 ErrRevoked，已被替换返回 ErrSuperseded，已丢弃返回 ErrDropped，已在用返回 ErrAlreadyActive。
6. 激活成功必须在同一步完成两件事：把旧的可用凭据标记为 superseded，并把新凭据置为 active 且记录激活步；同一账号任何时刻最多只有一个可用凭据。
7. Revoke 只作用于未激活记录；撤销后记录不可再激活，旧可用凭据保持可用；撤销已激活记录返回 ErrAlreadyActive，撤销不存在记录返回 ErrCredentialUnknown。
8. 已撤销或已被替换的标识不能再次登记，重新登记必须使用新的凭据标识并重新进入冷却。
9. DropActive 丢弃当前可用凭据但不激活任何待激活记录；没有可用凭据时返回 ErrNoActive；被丢弃的记录状态为 dropped 且不可再次激活。
10. 丢弃旧凭据不得缩短待激活记录的冷却，也不得跳过激活步校验。
11. Stats 报告登记、撤销、激活、替换、丢弃与拒绝次数；Record 返回记录副本，Status 按当前步与记录标记给出结论。
12. Snapshot 保留当前步、记录顺序与全部标记、当前可用凭据与计数；恢复后激活步与状态必须从原值继续，Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，失败时现有窗口与记录不变。

硬约束：冷却截止只由登记步与冷却步数决定，任何请求都不能缩短或跳过（上限/预算）；激活与旧凭据失效必须在同一步完成，同一账号任何时刻只能有一个可用凭据（并发/原子）；当前步、记录标记与可用凭据必须随快照往返，恢复后激活步不得重新计算（快照/恢复）；同一标识、同一登记步与同一冷却步数只能得到一个激活步，调用顺序不影响结论（确定性）。

请交回冷却未满时的激活结论、旧凭据被丢弃后待激活记录的状态，以及恢复前后同一账号的激活步。

## 运行方式

```bash
go test ./...
```
