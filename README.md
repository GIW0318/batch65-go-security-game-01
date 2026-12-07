# batch65-go-game-dev-05

模块路径：`gsb/batch65-go-game-dev-05`
包名：`task`
实现文件：`world_flag_propagator.go`
用例目录：`tests/`

## 题面

剧情标记在分支选择后出现污染：一个选项写入的标记会通过蕴含规则扩散到后续章节，本应互斥的两个标记同时成立却没有任何报错；撤销某个选择时只移除了直接写入的标记，由它派生出来的标记还留在场上；同一个标记被两个选择同时写入后，撤销其中一个就把它整个删掉，另一个选择随即失效。需要在模块 `gsb/batch65-go-game-dev-05` 的文件 `world_flag_propagator.go` 中，以包名 `task`、核心类型 `WorldFlagPropagator` 重建标记写入、蕴含闭包与按组撤销。

公开接口：NewWorldFlagPropagator(cfg FlagConfig) *WorldFlagPropagator；Config() FlagConfig；AddRule(from, to string) error；AddConflict(a, b string) error；Commit(group int, flags []string) (CommitResult, error)；Revoke(group int) (RevokeResult, error)；Has(flag string) bool；Flags() []string；Groups() []GroupInfo；Stats() FlagStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 蕴含规则要求两端标记都非空且不相同，否则返回 ErrInvalidRule；重复注册同一条规则按已存在处理，不重复参与闭包。
2. 互斥对要求两个标记非空且不同，否则返回 ErrInvalidConflict；互斥关系对称，注册一次即对两个方向都成立。
3. Commit 写入一组直接标记后按规则注册序求闭包，每轮应用全部规则，直到某一轮不再产生新标记为止。
4. 单组直接标记数超过 MaxFlagsPerGroup 返回 ErrGroupBudget；非正上限表示不限制；直接标记去重后计数。
5. 闭包计算轮数超过 MaxClosureRounds 返回 ErrClosureBudget；此时整组拒绝，不留下任何直接或派生标记。
6. 闭包内任意时刻出现互斥对同时成立即返回 ErrGroupConflict，并整组回滚；已有标记、已有提交组与引用计数都不能被改动。
7. 单组写入成功后，直接标记与派生标记都计入该组，引用计数按组累加；派生标记必须能在 Has 与 Flags 中看到。
8. 同一提交组号重复提交返回首次结果，不重复累加引用计数，也不改变已有标记；即使两次传入的标记不同，也以首次结果为准。
9. 活跃提交组数达到 MaxCommitDepth 时，新的提交返回 ErrDepthBudget 且不改变任何状态；非正上限表示不限制。
10. Revoke 按提交组整组回退：移除该组全部直接与派生标记的引用，引用归零的标记从集合中消失；未提交或已撤销的组号返回 ErrGroupNotFound。
11. Revoke 返回被回退的组号与被移除的全部标记，标记按字母升序；Groups 只列出仍然活跃的提交组及其直接标记；Stats 分别统计标记数、活跃组数、规则数、互斥对数、提交次数与撤销次数。
12. 快照必须保留标记集合、引用计数、全部活跃提交组、规则表、互斥表与已用组号记录；恢复后重复提交旧组号仍返回首次结果，新组号继续可用。

硬约束：一组写入的全部标记与派生标记要么全部生效要么全部不生效；同一组号幂等、闭包按规则注册序求值；单组标记数、闭包轮数与提交组深度按上限失败关闭；快照恢复后引用计数与活跃组必须一致。

盲区提醒：闭包内两条规则互相派生时以不再增长为收敛；撤销一个已被后续提交组引用的标记时后续提交组一并回退；同一标记被多个提交组写入时按引用次数决定是否移除。

请交回互斥冲突被拒绝后的标记集合、撤销末组后的直接与派生标记，以及闭包展开得到的派生标记清单。

## 运行方式

```bash
go test ./...
```
