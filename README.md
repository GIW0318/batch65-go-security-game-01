# batch65-go-safety-other-02

模块路径：`gsb/batch65-go-safety-other-02`
包名：`task`
实现文件：`dual_control_gate.go`
用例目录：`tests/`

## 题面

一次高权限操作出现了两个人都签字却由同一人完成的执行记录；批准有效的执行凭据在第一次执行失败后仍能再次使用；批准撤回之后已签发的凭据还在有效期内继续生效。结果是职责分离形同虚设，凭据与操作参数也没有真正绑定。范围是 gsb/batch65-go-safety-other-02 的 dual_control_gate.go，包名 task，核心类型 DualControlGate，负责登记操作请求、收集批准、按职责组校验批准方、签发一次性执行凭据并校验参数摘要。

公开接口：NewDualControlGate(cfg DualControlConfig) *DualControlGate；Config() DualControlConfig；Tick() int；Advance(ticks int) int；Submit(requestID, action, target, paramsDigest, initiator string) (ControlRequest, error)；Approve(requestID, approver, dutyGroup string) error；Withdraw(requestID, approver string) error；Issue(requestID string) (ExecutionCredential, error)；Execute(credentialID, paramsDigest string) error；Credential(credentialID string) (ExecutionCredential, bool)；Request(requestID string) (ControlRequest, bool)；Stats() DualControlStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 提交请求时固定操作类型、目标标识、参数摘要与发起方，字段任一为空返回 ErrInvalidRequest；请求标识重复返回 ErrRequestExists；操作类型没有登记职责组同样按无效请求拒绝。
2. 请求初始状态为 pending；批准数达到所需数量后进入 approved；执行成功后进入 executed；请求与凭据状态只能按该顺序推进。
3. 批准方必须不同于发起方，同一人批准自己的请求返回 ErrSelfApproval 且不计入批准数；批准方的职责组必须属于该操作要求的职责组，否则返回 ErrDutyGroup。
4. 同一批准方对同一请求只计一次，重复批准返回 ErrDuplicateApproval；每请求批准数受 MaxApprovers 限制，超出返回 ErrApprovalLimit。
5. 批准数达到 RequiredApprovals 后才能签发凭据，数量不足返回 ErrNotEnoughApprovals；同一请求同时最多存在一条未执行凭据，重复签发返回首次签发的凭据。
6. 执行凭据绑定请求的参数摘要、签发刻度与到期刻度；有效期为 CredentialTTL 个逻辑刻度，执行时逻辑刻度大于等于到期刻度返回 ErrCredentialExpired。
7. 执行时重新比对的参数摘要与请求不一致返回 ErrParamsMismatch 并拒绝执行；执行成功后凭据标记为已使用，同一凭据再次执行返回首次结果，不重复生效。
8. 批准可以撤回：撤回后批准数减一；已签发且未执行的凭据立即作废，执行作废凭据返回 ErrCredentialVoided，请求回到 pending 并允许重新补足批准后签发新凭据。
9. 已执行或已到期的请求不能再次签发；因撤回而作废的凭据不占用新的签发轮次，每请求签发轮次受 MaxRounds 限制，超出返回 ErrRoundBudget。
10. 签发、执行、撤回与到期判定都使用同一个逻辑刻度；刻度由 Advance 推进；快照必须保留当前刻度、批准集合、请求与凭据状态。
11. 同一自然人持多个身份时按主体标识判定职责分离，标识不同即视为不同批准方；执行失败后凭据是否可再次使用按作废规则处理，参数不匹配即作废，不得复用同一条凭据。
12. 批准撤回与凭据签发同时到达时以临界区提交顺序为准，撤回先提交则签发失败或新凭据立即作废。

硬约束：批准方与发起方必须不同且每方只计一次批准（唯一）；同一请求只生成一个执行凭据，重复签发与重复执行都返回首次结果（幂等）；批准方数量、有效期与每请求签发轮次都必须封顶，达到上限即失败关闭（上限）。

请交回自批准不计数的批准数、参数摘要不符时的拒绝结果，以及撤回后新凭据与旧凭据的标识差异。

## 运行方式

```bash
go test ./...
```
