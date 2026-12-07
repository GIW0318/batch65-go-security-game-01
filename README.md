# batch65-go-game-dev-11

模块路径：`gsb/batch65-go-game-dev-11`
包名：`task`
实现文件：`team_balance_shuffler.go`
用例目录：`tests/`

## 题面

新赛季开局分队连续出现三类互相矛盾的提交结果：同一批玩家两次读到的两队战力差不同；已经提交的分队在提交之后又发生了换边，对局加载时两队名单与结算记录对不上；还有一次换边把一名玩家从一队移出，却没有同时移入另一队，两队人数合计少了一人。分队过程把初分、换边和提交写在同一份可变名单上，任何一步失败都会留下半完成的分队。需要在模块 gsb/batch65-go-game-dev-11 的文件 team_balance_shuffler.go 中实现包名 task、核心类型 TeamBalanceShuffler 的开局分队：玩家登记、按战力初分、跨队换边、预算控制与整队提交。

公开接口：NewTeamBalanceShuffler(cfg ShuffleConfig) *TeamBalanceShuffler；Config() ShuffleConfig；RegisterPlayer(p Player) error；Player(id string) (Player, bool)；RemovePlayer(id string) error；PlayerCount() int；Shuffle() (Draft, error)；Swap(teamA, teamB []string) (SwapResult, error)；AutoRebalance() (Draft, error)；Commit() (Draft, error)；Draft() (Draft, bool)；Swaps() []SwapRecord；Stats() ShuffleStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 玩家标识非空、战力为非负整数，否则返回 ErrInvalidRequest；重复登记返回 ErrPlayerExists；查询未知玩家返回 false。
2. Shuffle 至少需要两名玩家，否则返回 ErrNotEnoughPlayers；按战力降序、战力相同按标识升序排序后交替分入两队，分完进入初分完成。
3. 两队人数差必须先满足再优化战力，初分人数差超过 MaxTeamGap 时返回 ErrTeamGap，且不改变原有分队。
4. 一次换边要求两侧人数相同且都非空，否则返回 ErrInvalidRequest；单侧人数超过 MaxSwapSide 返回 ErrSwapSize；MaxSwapSide 非正表示不限制。
5. 换边只接受使两队总战力差严格下降的组合；使差值不变或变大的组合返回 ErrSwapNotImproving，分队与换边记录保持不变。
6. 同一交换对只执行一次，按参与玩家标识排序后判定；重复提交返回 ErrSwapRepeated，不重复计入预算。
7. 换边预算按每次初分单独计算；每次成功换边消耗一次预算，预算用尽后不得再换边。
8. 每次成功换边在同一把锁内完成双方移出与移入，并记录序号、交换前差值与交换后差值；两队名单始终按玩家标识升序返回。
9. AutoRebalance 在预算内反复挑选使差值下降最多的交换，改善量相同按参与玩家标识全序取第一组；预算耗尽或已无可下降交换时直接提交当前分队。
10. Commit 把当前分队置为已锁定并返回最终名单；未初分返回 ErrNoSplit，已锁定再次提交返回 ErrSplitLocked。
11. 已锁定后不得再次初分或再次提交，迟到的换边请求返回 ErrSplitLocked；移除玩家会清空未锁定的分队并释放其换边记录。
12. Draft 返回当前分队副本，调用方改写返回切片不得影响内部状态；Stats 返回玩家数、初分次数、接受与拒绝的换边数、锁定次数；Snapshot 与 Restore 必须保留玩家、分队、已用交换对与预算进度。

硬约束：一次换边在同一临界区内同时移出与移入，名单、总分与记录不会出现半更新（并发/原子）；同一交换对只生效一次，改善量相同时按玩家标识全序取第一组，结果与提交顺序无关（幂等/顺序）；换边预算、单次换边人数与两队人数差都受上限约束，超出即失败关闭（上限/预算）；同一输入在任意调用顺序下的分队、差值与人选必须一致（确定性）。

请交回一次有效换边前后的差值与人选、预算耗尽后的分队阶段，以及并发提交同一交换对后的接受次数。

## 运行方式

```bash
go test ./...
```
