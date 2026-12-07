# batch65-go-game-other-02

模块路径：`gsb/batch65-go-game-other-02`
包名：`task`
实现文件：`gift_parcel_warden.go`
用例目录：`tests/`

## 题面

节日活动上线后，赠礼链路出现多处不一致：发送者当天明明还有额度却被拒绝；礼物在接收者领取名额已满时被直接退回，接收者腾出名额后再也找不到它；同一件礼物被连续点击两次后，接收者看到两份不同的结算；发送者撤回一件已经领取的礼物，礼物从接收者那里消失但发送者额度没有变化。

范围是模块 gsb/batch65-go-game-other-02 的文件 gift_parcel_warden.go，包名 task，核心类型 GiftParcelWarden，负责按发送者每日预算生成礼物、按帧推进领取窗口、处理领取与撤回，并在窗口到期时退回。

公开接口：NewGiftParcelWarden(cfg GiftConfig) *GiftParcelWarden；Config() GiftConfig；Now() int64；AdvanceTo(frame int64) error；Send(req SendRequest) (Gift, error)；Claim(giftID string) (Gift, error)；Withdraw(giftID, senderID string) (Gift, error)；Gift(giftID string) (Gift, bool)；Inbox(receiverID string) []Gift；Stats() GiftStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置要求每日预算、领取上限、窗口帧数、每日帧数、单次推进帧数上限均为正，税费率为零到一百之间；不符合返回 ErrInvalidConfig。
2. 发送要求发送者、接收者、物品标识非空且数量为正，否则返回 ErrInvalidGift；发送者与接收者为同一人返回 ErrInvalidGift。
3. 礼物编号按发送顺序从 g-1 开始递增；编号计数器与序号必须随快照往返，恢复后不得重发旧编号。
4. 发送扣减发送者当日的预算，扣减额等于数量加税费，税费等于数量乘税费率除以一百向下取整；预算不足返回 ErrBudgetExhausted 且不生成礼物、不扣预算。
5. 跨过每日帧数边界后，发送预算与接收者领取计数按新的一天重新计数，旧的一天保持原值。
6. 领取只能针对待领取的礼物；礼物不存在返回 ErrGiftNotFound；已退回返回 ErrGiftReturned；已领取时重复领取返回首次结果，不重复结算。
7. 接收者当天领取数量达到领取上限时，领取返回 ErrClaimQuotaFull，礼物保持待领取，窗口在其等待期间不前进。
8. 礼物在窗口帧数内未被领取则退回发送者：状态转为已退回，记录退回帧，并把数量返还到发送当日的预算计数，已产生的税费不返还。
9. 撤回只能由发送者发起且只能针对待领取的礼物；非发送者返回 ErrNotSender，已领取的礼物不因撤回而改变，撤回已退回的礼物返回原结果。
10. 每次推进按帧逐步结算：窗口只在接收者当天领取计数未满的帧递减，减到零的帧即为退回帧；当前帧之后的推进才生效，帧号不得倒退。
11. 一次推进的帧数不得超过单次推进帧数上限，超过返回 ErrAdvanceLimit；同一帧内多件礼物按发送帧与发送序号排序，收件列表按同一顺序返回。
12. 快照保存当前帧、预算计数、领取计数、全部礼物与编号计数器；恢复后窗口剩余帧数、预算与领取计数必须与快照前一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：礼物生成与发送预算扣减必须在同一步完成，并发发送不得透支当日预算（并发/原子）；同一礼物只结算一次，重复领取返回首次结果，同帧多件礼物按发送帧与序号全序处理（幂等/顺序）；每日赠礼预算、接收者领取上限、领取窗口帧数与单次推进帧数都是硬上限（上限/预算）；当前帧、预算计数、窗口剩余帧数与编号计数器必须随快照往返（快照/恢复）。

请交回预算耗尽与领取上限满两种拒绝后的礼物状态、窗口到期与撤回各自的退回帧，以及同帧多件礼物的收件顺序。

## 运行方式

```bash
go test ./...
```
