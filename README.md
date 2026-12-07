# batch65-go-game-other-03

模块路径：`gsb/batch65-go-game-other-03`
包名：`task`
实现文件：`community_goal_warden.go`
用例目录：`tests/`

## 题面

全服目标在跨服合并后出现贡献重复计入：同一场战斗的事件被两条链路各上报一次，累计值直接翻倍；某位玩家的贡献超过个人上限后，超出部分仍然把全服进度推过了下一阶段；一次大额贡献同时跨过两个阶段时只解锁了后一个，前一个阶段永远停在未解锁；目标全部阶段完成后，封存标记又被新贡献改回未封存。

范围是模块 gsb/batch65-go-game-other-03 的文件 community_goal_warden.go，包名 task，核心类型 CommunityGoalWarden，负责按事件编号去重累计贡献、按玩家个人上限截断、按阈值升序解锁阶段、按解锁顺序开放领取，并在全部阶段完成后封存目标。

公开接口：NewCommunityGoalWarden(cfg GoalConfig) *CommunityGoalWarden；Config() GoalConfig；Contribute(c Contribution) (GoalView, error)；ClaimStage(index int, frame int64) (GoalStage, error)；Stages() []GoalStage；Total() int64；PersonalTotal(playerID string) int64；Sealed() bool；PlayerContributionCount(playerID string) int；Stats() GoalStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 阈值列表不得为空、必须严格递增且全部为正，个人上限必须为正；不符合返回 ErrInvalidConfig。
2. 贡献要求事件编号与玩家标识非空、数量为正，否则返回 ErrInvalidContribution，且不产生任何记录。
3. 同一事件编号只累加一次；重复上报返回当前视图，累计值与阶段状态都不变，即使数量不同也不重新累加。
4. 每名玩家计入的贡献不超过个人上限；超过上限的部分不计入全服累计，事件编号仍被记录。
5. 每次计入后，从低到高检查所有尚未解锁的阶段，累计值达到阈值的阶段按阈值升序逐个解锁，并记录解锁帧。
6. 一次贡献跨过多个阈值时，这些阶段必须按阈值升序全部解锁，不能只解锁最高的一个。
7. 全部阶段解锁后目标标记为已封存；封存后新的贡献仍然计入累计并记录事件，但不再解锁任何阶段，封存状态不可回退。
8. 领取要求阶段序号合法，越界返回 ErrStageNotFound；未解锁返回 ErrStageLocked；已领取返回 ErrStageClaimed。
9. 领取必须按解锁顺序进行：领取某个阶段前，它之前的所有阶段必须已经领取，否则返回 ErrClaimOrder。
10. 领取成功后阶段转为已领取并记录领取帧；同一阶段只能领取一次。
11. 快照保存累计值、玩家个人累计、已见事件编号、各阶段状态与统计计数；恢复后重复上报旧事件不得再次累加，后续阶段仍能正常解锁。
12. 空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；统计返回累计值、参与玩家数、事件数、已解锁阶段数、已领取阶段数与封存标记。

硬约束：贡献累加与阶段解锁判定必须在同一步完成，并发上报不得丢失或重复累加（并发/原子）；同一事件编号只累加一次，跨多个阈值时按阈值升序逐个解锁（幂等/顺序）；单玩家贡献上限、阶段数与单阶段领取次数都是硬上限（上限/预算）；累计值、事件编号集合与阶段状态必须随快照往返（快照/恢复）。

请交回一次跨过两个阈值后的阶段状态与解锁帧、个人上限截断后的个人累计，以及恢复快照后重复上报同一事件的结果。

## 运行方式

```bash
go test ./...
```
