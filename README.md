# batch65-go-safety-net-10

模块路径：`gsb/batch65-go-safety-net-10`
包名：`task`
实现文件：`nat64_prefix_synthesizer.go`
用例目录：`tests/`

## 题面

NAT64 前缀集合扩容后出现合成漂移：同一个只有 A 记录的域名，在旧进程里得到 64:ff9b::/96 下的地址，在新进程里却落到另一个同长度前缀，过期后仍返回已撤销地址。旧实现分散维护前缀字节、生存期和代际，刷新时改写字节，同长度前缀随遍历顺序裁决，原生与合成 AAAA 混在一起。多前缀并存或快照恢复后重现，失败留下半更新状态。

需要在模块 `gsb/batch65-go-safety-net-10` 的文件 `nat64_prefix_synthesizer.go` 中实现包名 task、核心类型 Nat64PrefixSynthesizer 的 NAT64 前缀发现与 AAAA 合成：维护带 preferred 与 valid 生存期及代际的前缀集合，只在没有原生 AAAA 时按最长前缀合成，过期前缀立即停止合成、清空缓存并回退。

公开接口：NewNat64PrefixSynthesizer(cfg SynthConfig) *Nat64PrefixSynthesizer；Config() SynthConfig；AddPrefix(spec PrefixSpec) error；RefreshPrefix(spec PrefixSpec) error；RemovePrefix(prefixID string) error；Prefix(prefixID string) (PrefixRecord, bool)；Prefixes() []PrefixRecord；SelectPrefix() (PrefixRecord, error)；Synthesize(rec DnsRecord) (SynthResult, error)；Lookup(name string) (SynthResult, bool)；Advance(seconds uint64) error；Clock() uint64；Stats() SynthStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置校验：三个上限非正表示不限制；标识为空、前缀不是 32 到 96 之间且位数为 8 的倍数的 IPv6 前缀、主机位非零返回 ErrInvalidPrefix；valid 为零或 preferred 超过 valid 返回 ErrInvalidLifetime，失败不改状态。
2. 前缀登记：重复标识返回 ErrPrefixExists，数量达到上限返回 ErrPrefixBudget；成功时代际从一起算，登记序号从零递增，生存期自当前时刻起算。
3. 逻辑时钟：时钟从零开始，只有 Advance 能推进，不读墙钟；未到 preferred 为可用，达到 preferred 为弃用，达到 valid 为过期；推进时清掉过期前缀的缓存并累计淘汰。
4. 最长前缀选择：只在可用前缀中取位数最多者，位数相同按登记序号最小者胜出，代际不参与裁决；没有可用前缀返回 ErrNoActivePrefix。
5. 原生优先：存在原生 AAAA 时原样返回，Native 为真、Synthesized 为假，不选前缀、不写缓存、不占预算；只有 A 才合成，二者皆无返回 ErrNoSynthesisSource，名称或地址非法返回 ErrInvalidRecord。
6. 合成规则：取前缀网络字节、中间位清零，把 IPv4 写入最后四字节，按输入顺序生成；结果携带 PrefixID、Prefix、Generation 与 Synthesized，前缀合成数与总合成数各加一。
7. 缓存语义：以域名为键，代际一致且未过期才命中，弃用前缀仍可命中旧地址；命中返回 Cached 为真且不重复计数；刷新递增代际并清其缓存。
8. 弃用与回退：弃用后不再合成新址，新域名返回 ErrNoActivePrefix 并计回退，旧缓存仍可查询；过期必须清缓存并计入淘汰，同一 A 记录再次合成只能回退为无 AAAA。
9. 刷新约束：只能调整生存期，字节或位数不同返回 ErrPrefixImmutable，标识不存在返回 ErrPrefixNotFound；刷新自当前时刻起算并递增代际，过期前缀可复用。
10. 上限与原子：每前缀合成数达上限返回 ErrSynthesisBudget，缓存总数达上限返回 ErrCacheBudget，预算失败不得写缓存或加计数；移除未知前缀返回 ErrPrefixNotFound，移除成功清其缓存。
11. 快照与并发：快照保留配置、时钟、前缀字节、生存期、登记时刻、起算点、代际、登记序、合成计数、缓存与统计；恢复校验版本载荷，损坏返回 ErrBadSnapshot 且状态不变，配置随快照；写操作同处一个互斥区，并发合成只产生一条缓存与一次计数。

硬约束：合成、刷新、移除、推进与恢复必须同处一个互斥区，并发同名请求只产生一次合成与一条缓存（并发/原子）；前缀字节刷新前后不得改变，只允许生存期与代际变化（确定性/顺序）；前缀数、缓存数与每前缀合成数封顶，预算失败不留半更新（上限/预算）；快照必须保留前缀、代际、生存期、缓存与统计并往返一致（快照/恢复）。

请交回前缀过期后同一 A 记录的回退结论、同长度前缀冲突时选中的标识，以及并发合成的计数与缓存条目数。

## 运行方式

```bash
go test ./...
```
