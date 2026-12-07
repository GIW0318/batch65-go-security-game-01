# batch65-go-game-dev-01

模块路径：`gsb/batch65-go-game-dev-01`
包名：`task`
实现文件：`dot_tick_scheduler.go`
用例目录：`tests/`

## 题面

战斗日志里持续伤害的结算节奏反复对不上：同一来源的持续伤害被再次施加后，跳伤突然提前，像是重新起算；目标身上挂着两个实例时，同一帧的两次跳伤没有按施加先后结算；到期的那一帧明明没有到相位，却多扣了一次伤害；驱散之后目标还在继续掉血。需要在模块 `gsb/batch65-go-game-dev-01` 的文件 `dot_tick_scheduler.go` 中，以包名 `task`、核心类型 `DotTickScheduler` 重做持续伤害实例、跳伤相位与来源键登记。

公开接口：NewDotTickScheduler(cfg DotConfig) *DotTickScheduler；Config() DotConfig；Frame() int；SetFrame(frame int) error；Apply(spec DotSpec) (DotInstance, error)；Advance(toFrame int) ([]DotTick, error)；Dispel(targetID string) ([]DotInstance, error)；Active(targetID string) []DotInstance；Stats() DotStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 施加时来源键与目标标识都必须非空，伤害、跳伤间隔与持续时间都必须为正，否则返回 ErrInvalidSpec 且不产生实例。
2. 实例的跳伤相位由施加帧对跳伤间隔取模决定，只在该相位到点的帧结算；跳伤帧严格晚于施加帧，施加当帧不结算。
3. Advance 按帧顺序结算当前帧之后、目标帧（含）以内所有到点跳伤；返回的事件按帧号升序，同帧多个实例按实例编号也就是创建序升序。
4. 每次跳伤把伤害累加与已跳次数递增在同一步写入；未到相位的帧推进不产生伤害，已跳次数保持不变。
5. 同来源键同目标已有活动实例时，再次施加只把到期帧延长到新旧两者较大值并累加刷新次数，不新建实例、不改变实例编号。
6. 同目标的活动实例数受 MaxInstancesPerTarget 限制；达到上限返回 ErrTargetBudget 且不创建实例、不改动已有实例；非正上限表示不限制。
7. 单实例跳伤次数受 MaxTicksPerInstance 限制；达到上限的那一跳结算后实例立即移除；非正上限表示不限制。
8. 实例在到期帧移除；到期帧若正好是相位到点的帧，必须先结算这一跳再移除；到期帧不是跳伤帧则直接移除。
9. 同帧多个实例先后到期时，先按创建序结算各自到点的跳伤，再移除；被移除的实例不得再出现在 Active 中。
10. Dispel 移除目标全部活动实例并返回被移除实例，按实例编号升序；驱散不补发未到相位的伤害。
11. SetFrame 只允许向前，向后设置返回 ErrFrameBackwards；Advance 目标帧小于当前帧同样返回 ErrFrameBackwards 且不改变任何状态。
12. 快照必须保留当前帧、实例编号计数，以及各实例的相位、施加帧、到期帧与已跳次数；恢复后继续按原相位结算，不得把相位重置为新的施加帧。

硬约束：一跳的伤害累加与已跳次数递增必须原子完成，任一失败两者都不改变；同来源键同目标只保留一个实例，同帧结算顺序完全由创建序决定；实例数与跳伤次数都按上限失败关闭；快照恢复后已跳次数与到期帧必须与快照前一致。统计按活动实例、施加、刷新、跳伤、伤害与驱散分别累加。

盲区提醒：到期帧与跳伤相位同帧时，先结算最后一跳再移除；同源刷新保持原相位锚点，不随新的施加帧偏移；驱散移除不补发未跳伤害。

请交回相位未到点时推进前后的已跳次数、同源刷新前后的到期帧，以及同帧多实例的结算顺序记录。

## 运行方式

```bash
go test ./...
```
