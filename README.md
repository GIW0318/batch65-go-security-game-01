# batch65-go-game-dev-15

模块路径：`gsb/batch65-go-game-dev-15`
包名：`task`
实现文件：`vendor_buyback_rack.go`
用例目录：`tests/`

## 题面

商人回购栏位出现了三类错账：栏位已满时新售出的物品被直接拒绝，回购列表里一直是最旧的几件；一件物品超过保留帧后仍能被回购，价格也还是原价；同一件物品回购后再次售出，栏位占用没有释放，回购价却沿用了上一件的停留帧数。栏位、过期帧与回购价分散在多次读写里，任何一次失败都会留下重复占用的槽位。需要在模块 gsb/batch65-go-game-dev-15 的文件 vendor_buyback_rack.go 中实现包名 task、核心类型 VendorBuybackRack 的商人回购栏：售出入栏、槽位占用、拥挤挤出、惰性过期、回购价折算与一次性回购。

公开接口：NewVendorBuybackRack(cfg RackConfig) *VendorBuybackRack；Config() RackConfig；Sell(req SaleRequest) (RackEntry, error)；Query(requestID string, frame int) (RackEntry, error)；Quote(requestID string, frame int) (int, error)；Buyback(requestID string, frame int) (Receipt, error)；Entries(frame int) []RackEntry；Occupancy(frame int) RackStatus；Lookup(requestID string) (RackEntry, bool)；Stats() RackStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 栏位数必须为正、保底价非负、最长保留帧数为正，否则售出返回 ErrInvalidConfig；请求号、物品标识非空，原价为正，售出帧非负，否则返回 ErrInvalidRequest。
2. 同一售出请求号只入栏一次；重复提交返回首次入栏的条目，不重复占用槽位，也不刷新过期帧。
3. 入栏时占用编号最小的空闲槽位，过期帧等于售出帧加最长保留帧数；条目状态为在栏，售出次数只增加一次。
4. 栏位已满时挤掉在栏条目中最旧的一条，按售出帧升序选择，售出帧相同按请求号升序选择；被挤出的条目立即转为已挤出并释放其槽位。
5. 新条目占用被挤出条目的槽位；挤出与入栏必须在同一步完成，不得出现两个条目共用一个槽位。
6. 条目在停留帧数超过最长保留帧数后失效；失效条目只在查询、回购、报价、列表或占用查询时惰性清除并释放槽位，不在后台主动扫描。
7. 过期条目再次查询返回 ErrEntryExpired，回购返回 ErrEntryExpired；被挤出条目查询返回 ErrEntryEvicted；已回购条目查询返回 ErrEntryBought。
8. 回购价由原价减去栏位停留帧数得出，每停留一帧扣减 1，且不得低于保底价；报价只计算不改变条目，回购按同一价格结算。
9. 回购成功后条目转为已回购并释放槽位，返回回执；同一请求号再次回购返回 ErrEntryBought，不重复扣减。
10. 同一物品回购后可以再次售出，但必须使用新的请求号并按新条目重新计时；旧请求号保持已回购状态，不得复用。
11. Entries 返回当前在栏条目，按售出帧升序、同帧按请求号升序；Occupancy 返回栏位数、已占用数与该栏位保留的条目总数；Lookup 返回原始条目与是否存在，未知请求号返回 false。
12. Stats 返回售出次数、回购次数、过期清除数、挤出数与拒绝数；Snapshot 与 Restore 必须保留条目、槽位占用、过期帧、状态与全部计数。

硬约束：入栏与槽位占用、挤出与释放、回购与释放都在同一临界区内完成，任一条件不满足则栏位保持原样（原子性）；同一售出请求号只入栏一次，同帧挤出按请求号升序，结果与并发提交顺序无关（幂等/顺序）；栏位数、保底价与最长保留帧数都受约束，超出即失败关闭（上限/预算）；回购价只由原价、停留帧数与保底价决定，同一输入在任何调用顺序下一致（确定性）。

请交回栏位已满时新物品的入栏槽位与被挤出条目、超过保留帧后的查询结果与占用数，以及同一请求号重复售出后的条目数。

## 运行方式

```bash
go test ./...
```
