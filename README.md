# batch65-go-safety-auth-19

模块路径：`gsb/batch65-go-safety-auth-19`
包名：`task`
实现文件：`bilateral_delegation.go`
用例目录：`tests/`

## 题面

受托方已经在系统里拿到委托方授予的权限，可双方都没有正式同意过；委托方撤销之后，受托方迟到的接受又把授权带了回来；同一对主体针对相近范围重复提议，结果并存了两条有效委托。需要把委托做成双边协议，提议只有在受托方明确接受之后才产生授权效果。在模块 gsb/batch65-go-safety-auth-19 的文件 bilateral_delegation.go 中实现包名 task、核心类型 BilateralDelegation 的双边委托协议：提议、接受、拒绝、撤销、按范围查询与步推进。

公开接口：NewBilateralDelegation(cfg DelegationConfig) *BilateralDelegation；Config() DelegationConfig；SetStep(step int) error；Propose(delegator, delegatee string, scopes []string, deadlineStep int) (Delegation, error)；Accept(delegationID, by string) (Delegation, error)；Reject(delegationID, by string) (Delegation, error)；Revoke(delegationID, by string) (Delegation, error)；Check(delegator, delegatee, scope string) (DelegationDecision, error)；Lookup(delegationID string) (Delegation, bool)；Stats() DelegationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 步只能前进：负值返回 ErrInvalidRequest，小于当前步返回 ErrStepRegression，与当前步相等视为成功。
2. 提议要求委托方、受托方与截止步都有效：标识为空、双方相同、范围集合为空或含空元素返回 ErrInvalidRequest，截止步不大于当前步返回 ErrInvalidDeadline。
3. 提议的范围先去空白、去重并排序；委托标识只由委托方、受托方与排序后的范围决定，同一组输入必须得到同一标识。
4. 同一对主体同一范围重复提议收敛到同一条记录，返回原记录且不新增计数；已撤销、已拒绝或已到期的记录不能被重新提议，返回 ErrDelegationClosed。
5. 同一对主体可以有针对不同范围的记录，但总数受 MaxRecordsPerPair 限制，非正表示不限制；超出返回 ErrRecordBudget 且不写入新记录。
6. 接受与拒绝只能由受托方发起，其他主体调用返回 ErrNotDelegatee；未知委托返回 ErrDelegationUnknown。
7. 接受只对已提议记录有效，成功后状态变为已生效并记录接受步；拒绝只对已提议记录有效，成功后状态变为已拒绝；对已生效或已关闭记录再次接受或拒绝返回 ErrNotPending。
8. 撤销可由委托方或受托方任一方发起，第三方调用返回 ErrNotParty；撤销对已提议与已生效记录都有效，成功后状态变为已撤销并记录撤销方与撤销步；委托方撤销后又收到受托方的迟到接受，必须保持已撤销而不是复活。
9. 查询按委托方、受托方与单个范围判定：只有已生效且范围包含该范围的记录才算生效；范围集合部分重叠时不得合并成一条，重叠部分按更窄范围单独判定。
10. 查询遇到已提议、已拒绝、已撤销或截止步已过的记录一律返回不生效；截止步已过但尚无撤销记录时必须按已到期处理，查询不得返回生效。
11. Stats 返回记录总数与各状态数量；Lookup 返回记录当前状态与各时间步字段。
12. 快照必须保留全部记录、状态、委托方与受托方、范围、截止步、各时间步与当前步；恢复后未接受的记录仍不生效，已撤销的记录不得复活。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一委托被并发接受时只能有一个调用成功，其余必须看到状态已不是已提议（并发/原子）；记录、状态、撤销方与当前步必须随快照往返，恢复后不得把已撤销或已到期的记录重新判为生效（快照/恢复）；重复提议必须收敛到同一条记录，步只增不减（幂等/顺序）。

请交回未接受前的授权结论、任一方撤销后的记录状态，以及部分重叠范围分别查询的结果。

## 运行方式

```bash
go test ./...
```
