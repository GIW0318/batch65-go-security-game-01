# batch65-go-safety-net-02

模块路径：`gsb/batch65-go-safety-net-02`
包名：`task`
实现文件：`neighbor_reachability.go`
用例目录：`tests/`

## 题面

转发侧出现一组互相矛盾的邻居记录：某个邻居在可达状态收到链路层地址不同的邻居通告后被直接覆盖，旧地址随后仍然被用来封装；另一个邻居被上层反复使用，探测计数一次掉了好几格，最后没有发出任何探测就被标成不可达并清空链路层地址。这类地址覆盖是常见的链路层攻击面，必须在状态迁移上做防护。需要在模块 `gsb/batch65-go-safety-net-02` 的文件 `neighbor_reachability.go` 中实现包名 `task`、核心类型 `NeighborReachabilityTable` 的邻居可达状态表：按逻辑步推进未完成、可达、陈旧、延迟、探测与不可达之间的迁移，只有源地址与目标地址都匹配的邻居通告才能更新链路层地址与状态。

公开接口：NewNeighborReachabilityTable(cfg ReachabilityConfig) *NeighborReachabilityTable；Config() ReachabilityConfig；Advance(steps int) error；Step() int；Advertise(adv NeighborAdvertisement) error；MarkRouter(address string, router bool) error；Use(address string) (NeighborEntry, error)；Lookup(address string) (NeighborEntry, bool)；Remove(address string) error；Stats() NeighborStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 探测上限与可达步数构造时归一：非正探测上限按 3 次、非正可达步数按 10 步处理，Config 返回生效值。
2. Advance 只接受非负步数，负数返回 ErrInvalidStep 且不移动逻辑步；每前进一个逻辑步重新判定所有条目的迁移。
3. 邻居通告的源地址、目标地址与链路层地址都必须非空，否则返回 ErrInvalidAdvertisement；源地址与目标地址不同的通告直接忽略，不得新建条目。
4. 不存在的邻居收到合法邻居通告时建立条目并直接进入可达，记录最后确认步与链路层地址，探测计数回到上限。
5. 可达条目经过达到步数后转为陈旧；陈旧条目被使用时先进入延迟，不发送探测，也不改变最后确认步。
6. 延迟条目在下一个逻辑步进入探测并消耗一次探测计数；探测状态下每个逻辑步最多发送一次探测，计数用尽后的下一个逻辑步转为不可达并清空链路层地址。
7. 不可达条目在下一个逻辑步删除；删除前 Lookup 仍能看到不可达状态与空链路层地址。
8. 只有源地址与目标地址都匹配的通告才能把陈旧、延迟或探测中的条目推回可达，并重置探测计数与最后确认步。
9. 可达状态收到链路层地址不同的通告时必须忽略并计数，保留原链路层地址；地址相同的通告只刷新最后确认步。
10. 路由器标记只能由路由器通告设置，邻居通告不得清除该标记；MarkRouter 可为不存在的邻居建立未完成条目并设置或清除标记。
11. 未完成的条目被上层使用时只触发一次初始探测并占用一次计数；同一邻居被并发多次使用时探测计数不得重复递减；地址解析进行中收到匹配通告必须完成该条目，不得另建条目。
12. 快照必须保留逻辑步、每个条目的状态、链路层地址、最后确认步、剩余探测次数与路由器标记；恢复后迁移从原逻辑步继续。Restore 拒绝空载荷或无法识别的载荷并保持现有内容，Stats 返回各状态条目数、已发探测数与忽略的通告数。

硬约束：状态迁移按逻辑步确定性推进，同一输入序列得到相同状态序列（确定性/顺序）；探测次数是硬预算，用尽前不得删除条目，用尽后必须转为不可达并清空地址（上限/预算）；逻辑步、探测计数与路由器标记必须随快照往返，恢复后不得重置（快照/恢复）。

请交回探测计数用尽前后的状态迁移记录、可达转陈旧所需步数，以及快照恢复后下一次迁移的结论。

## 运行方式

```bash
go test ./...
```
