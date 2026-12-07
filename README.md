# batch65-go-game-dev-06

模块路径：`gsb/batch65-go-game-dev-06`
包名：`task`
实现文件：`quest_exclusivity_broker.go`
用例目录：`tests/`

## 题面

委托板上出现了两种彼此矛盾的现象：同一互斥组的两条委托被两名玩家在同一帧接走，之后两人的进度互相顶掉；另一批已经派发到板上的同组委托，在别人接取后仍然可以被点选，点进去才报失败。玩家放弃已接取的委托后，同组其余条目迟迟不再出现；有的条目已经完成，却还把同组其他条目压在锁定状态。需要把委托的派发、锁定、撤回、冷却与完成退出收敛到同一个裁决点。范围是 gsb/batch65-go-game-dev-06 中的 quest_exclusivity_broker.go，包名 task，核心类型 QuestExclusivityBroker，由它登记委托、按帧派发、裁决接取、处理放弃与完成，并支持状态查看和整包快照。

公开接口：NewQuestExclusivityBroker(cfg QuestConfig) *QuestExclusivityBroker；Config() QuestConfig；SetFrame(frame int) error；Frame() int；RegisterQuest(questID, groupID string) error；Dispatch() ([]string, error)；Accept(playerID, questID string, requestSeq int64) error；Abandon(playerID, questID string) error；Complete(playerID, questID string) error；Status(questID string) (QuestEntry, bool)；Board() []QuestEntry；Stats() QuestStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 委托标识与互斥组标识都必须非空；同一委托标识只能登记一次，重复登记返回 ErrQuestExists；未知委托返回 ErrQuestNotFound。
2. 一个互斥组内的条目数受 MaxGroupSize 限制；达到上限再登记返回 ErrGroupBudget，且不留下任何条目。
3. 互斥组没有已接取条目时，新登记的条目处于可派发状态；Dispatch 按登记顺序返回本轮派发的委托标识并记为已派发，没有可派发条目时返回空结果。
4. 只有已派发的条目才能接取；对未派发、已撤回或已完成的条目接取返回 ErrQuestUnavailable。
5. 接取请求号必须为正；同一玩家同一请求号只生效一次，重复提交同一委托返回成功且不改变状态，换用另一委托复用请求号返回 ErrDuplicateRequest。
6. 接取成功后，同组尚未派发的条目转为锁定，已派发但未接取的条目转为撤回；此后新登记到该组的条目直接锁定；锁定条目接取返回 ErrGroupLocked，撤回条目不再回到板上。
7. 每名玩家同时接取的委托数受 MaxActivePerPlayer 限制；达到上限时新的接取返回 ErrActiveBudget，且不改变任何条目。
8. 放弃只能由接取者发起；非接取者或从未接取的委托返回 ErrNotAccepted。放弃后该互斥组进入冷却，冷却帧数取 CooldownFrames。
9. 冷却期间同组任何条目都不能接取，返回 ErrGroupCooling；帧号到达放弃帧加冷却帧数时，同组未完成且未撤回的条目恢复可派发。
10. 完成只能由接取者发起；完成后该条目永久退出互斥组并记为已完成，不再参与派发、接取、放弃或冷却。
11. 快照要保留当前帧号、全部条目状态、互斥组冷却截止帧与请求号记录；恢复后帧号必须从原值继续，冷却不得提前结束，重复请求仍要被识别。
12. Restore 收到空载荷或无法识别的载荷时返回 ErrBadSnapshot，现有状态保持不变；Stats 返回互斥组数、条目数、可派发数、锁定数、冷却数、已完成数与当前接取数。

硬约束：接取成功、同组条目锁定与未接取派发的撤回必须在同一步完成，不能出现同组两个条目同时可接取的中间态（并发/原子）；同一请求号只裁决一次，同帧多个接取按请求号升序处理（幂等/顺序）；互斥组大小、冷却帧数与单玩家接取数都按配置硬性封顶，超限一律失败关闭（上限/预算）；派发顺序与统计只由登记顺序和帧号决定，同一输入在任意调用顺序下结果一致（确定性/帧序）。

请交回同组互斥的接取结论、放弃后的冷却截止帧，以及快照恢复前后的条目状态对照。

## 运行方式

```bash
go test ./...
```
