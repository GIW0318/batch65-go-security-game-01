# batch65-go-safety-net-14

模块路径：`gsb/batch65-go-safety-net-14`
包名：`task`
实现文件：`dhcpv6_pd_lease_arbiter.go`
核心类型：`Dhcpv6PdLeaseArbiter`
用例目录：`tests/`

## 题面

委派前缀最近出现了几处互相矛盾的故障：同一客户端重复申请拿到了同一段前缀，池里的前缀被重复下发；重绑之后旧前缀立刻又出现在空闲表中并被分给了别的客户端，而续租在 T2 已过、有效生存期未到时反而被接受，旧租约与新租约同时指向同一段地址。

需要在模块 gsb/batch65-go-safety-net-14 的 dhcpv6_pd_lease_arbiter.go 中实现包名 task、核心类型 Dhcpv6PdLeaseArbiter 的前缀委派租约仲裁：按请求长度从池中切分 IPv6 前缀，维护租约、逻辑时钟、每前缀代际与退役队列，封死续租、重绑与释放的失败路径。

公开接口：NewDhcpv6PdLeaseArbiter(cfg PdLeaseConfig) *Dhcpv6PdLeaseArbiter；Config() PdLeaseConfig；Now() int；Advance(seconds int) int；Request(clientID string, prefixLen int) (PdLease, error)；Renew(clientID, prefix string) (PdLease, error)；Rebind(clientID, prefix string, prefixLen int) (PdLease, error)；Release(clientID, prefix string) error；Lease(clientID, prefix string) (PdLease, bool)；ClientLeases(clientID string) []PdLease；Leases() []PdLease；Retired() []RetiredPrefix；FreePrefixes() []string；Generation(prefix string) uint64；Phase(clientID, prefix string) (string, bool)；Stats() PdLeaseStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造时解析 Pool，丢弃非法、非 IPv6、重复以及与已接受前缀重叠的条目，超过 MaxPool 的部分按输入顺序截断；保留下来的池按地址升序初始化空闲表。
2. 配置的 MinPrefixLen 与 MaxPrefixLen 圈定请求长度；Preferred 非正取 3600，Valid 不大于 Preferred 时取其两倍，T1、T2 非正时取 Preferred 的一半与五分之四并保证 T1 小于 T2、T2 小于 Valid，Retirement 为负按零处理。
3. Request 先校验客户端标识去空白后非空、请求长度落在闭区间，再同客户端同长度时返回 ErrDuplicateLease、超过 MaxPerClient 返回 ErrClientLimit、超过 MaxLeases 返回 ErrLeaseLimit，失败不得改动池或租约。
4. 分配时在空闲块中选取地址最小且前缀长度不大于请求长度的块，逐层对半切分并始终保留低半段，高半段放回空闲表，直到目标长度；找不到可用块时返回 ErrPoolExhausted。
5. 成功授出的租约记录客户端、前缀、长度、首选期、有效生存期、T1、T2、授予时刻、到期时刻与该前缀代际，状态为 active，Granted 加一。
6. Renew 只接受同一客户端同一前缀的活动租约，把授予与到期时刻整体推到当前时刻之后并保持前缀与代际不变；到达 T2 但未到有效期时返回 ErrRenewWindowClosed，租约保持原样。
7. Rebind 先分配新前缀，再在同一临界区内把旧前缀移出活动租约并压入退役队列，旧前缀立即失效且退役期内不得分配；分配失败时返回错误并完整保留旧租约。
8. Release 只接受活动租约，把前缀直接放回空闲表、该前缀代际加一并递增 Released；对不存在或已失效的租约重复释放返回 ErrUnknownLease。
9. Advance 推进逻辑时钟并返回新时刻，负增量按零处理；所有到期租约在同一轮移出活动集合、前缀回池且代际加一，退役期满的前缀同轮回池。
10. 退役队列记录前缀、进入时刻、结束时刻与退役时的代际；Retired、Leases、ClientLeases 与 FreePrefixes 按确定顺序输出，空闲块按地址升序，退役记录按结束时刻再按地址；退役期内的前缀不出现在空闲表。
11. Snapshot 稳定编码保存时钟、租约、空闲表、退役队列、各前缀代际与累计计数，Restore 整体替换这些状态并校验版本、前缀格式与集合互斥，空载荷或坏载荷返回 ErrBadSnapshot。

硬约束：同一客户端的申请、续租、重绑与释放共用一把锁并在同一临界区提交，失败不得留下半分配状态（并发/原子）；空闲表、租约、退役队列与代际必须能通过快照往返一致（快照/恢复）；可用池、租约总数、每客户端前缀数与空闲块都必须封顶（上限/预算）；同一输入序列得到同一前缀切分与续租结论（确定性）。

请交回池耗尽与退役期内申请的失败结论、同一客户端并发申请的成功计数，以及快照恢复后租约、空闲表与代际的对照结果。

## 运行方式

```bash
go test ./...
```
