# batch65-go-game-dev-17

模块路径：`gsb/batch65-go-game-dev-17`
包名：`task`
实现文件：`season_currency_sunset.go`
用例目录：`tests/`

## 题面

赛季切换时货币账目出现错乱：冻结期内的旧赛季货币被一次性全部折算，结转上限失效；冻结结束前未确认的余额既不冻结也不清零，冻结结束后反而仍能提交结转；同一结转请求号被反复结算，同一余额被折算两次。需要在模块 gsb/batch65-go-game-dev-17 的文件 season_currency_sunset.go 中，以包名 task 实现核心类型 SeasonCurrencySunset，管理赛季余额、冻结窗口、结转请求与清零确认。

公开接口：NewSeasonCurrencySunset(cfg SunsetConfig) *SeasonCurrencySunset；Config() SunsetConfig；OpenSeason(seasonID string) error；Credit(seasonID, playerID string, amount int) error；Adjust(seasonID, playerID string, delta int) error；Balance(seasonID, playerID string) (CurrencyBalance, bool)；BeginSunset(seasonID string) (SunsetState, error)；SubmitConversion(seasonID, playerID, requestID string) error；SettleConversions(seasonID, playerID string) ([]ConversionRecord, error)；AdvanceFrames(frames int) ([]ClearRecord, error)；ConfirmClear(seasonID, playerID string) (ClearAck, error)；SeasonState(seasonID string) (SunsetState, bool)；Stats() SunsetStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 赛季标识为空返回 ErrInvalidRequest；结转上限、折算分子、折算分母与冻结期帧数非正返回 ErrInvalidConfig；重复打开同一标识返回 ErrSeasonExists。
2. 只有流通中的赛季可以入账，金额必须为正；未知赛季返回 ErrSeasonNotFound，未知玩家或空玩家标识返回 ErrInvalidRequest，非法金额返回 ErrInvalidAmount。
3. 允许对余额做带符号修正，修正后的余额可以低于零，修正不补发新赛季货币。
4. BeginSunset 只接受流通中的赛季，把余额整体转为冻结并启动固定帧数的冻结窗口，阶段标记为 frozen；重复开始返回 ErrSeasonNotActive。
5. 结转请求必须在冻结期内提交；活动期提交返回 ErrSeasonNotActive，冻结期结束后提交返回 ErrFreezeEnded，未知玩家返回 ErrPlayerNotFound，请求标识为空返回 ErrInvalidRequest。
6. 同一请求号只折算一次：重复提交视为成功且不新增记录，已结算的请求号再次提交也视为成功。
7. 结算时按请求号升序逐个处理，结转上限以旧赛季的冻结计量为口径，每个请求最多折算到剩余上限；达到上限后的请求折算为零，但请求号仍记为已结算。
8. 新赛季货币按折算分子与分母做整数除法，余数舍去。
9. 冻结期内每推进一帧，剩余帧数递减；帧数必须为正，否则返回 ErrInvalidFrames；窗口归零后赛季进入 ended 阶段，不再接受任何结转请求。
10. 冻结窗口结束时，仍未折算的冻结余额全部清零并生成清除记录，记录里带确认标记；结转上限之外的部分在冻结期内保持冻结，直到窗口结束才清零；已折算的部分不参与清零。
11. 清零确认在冻结期内每名玩家只生效一次，重复确认返回 ErrAlreadyConfirmed，未知玩家返回 ErrPlayerNotFound；未确认的余额按默认规则在窗口结束时自动清零，清零记录标记为未确认；余额为负时只归零，不产生补偿。
12. 快照必须保存配置、赛季阶段、剩余帧数、每名玩家的冻结余额、已折算量、新货币、清除量与确认标记，以及待结算请求；恢复后能继续结算，恢复不得清空待结算请求，也不得把已确认改回未确认。Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有状态保持不变。

硬约束：折算扣减旧余额与写入新赛季货币必须在同一步完成，清零与阶段切换也必须原子完成（原子性）；同一请求号只折算一次，同一余额的多个请求按请求号升序结算，恢复后的已结算请求不得重新生效（幂等/顺序）；结转上限、折算率、冻结期帧数与确认次数都必须有界，越界时失败关闭（上限/预算）；同一余额在任何结算顺序下得到相同的折算总量（确定性）。

请交回冻结期内的折算记录顺序、清零记录与确认标记，以及冻结结束后的赛季阶段结论。

## 运行方式

```bash
go test ./...
```
