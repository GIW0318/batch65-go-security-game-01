# batch65-go-safety-net-07

模块路径：`gsb/batch65-go-safety-net-07`
包名：`task`
实现文件：`amplification_budget.go`
用例目录：`tests/`

## 题面

无连接服务在一次小请求后回了一个远大于请求的应答，多个来源轮流发送小请求时，出口带宽被成倍放大；把每个请求的倍数单独限制后，同一来源连续发送的小请求仍然各自拿到完整额度，累计放大没有任何地方记账。另有应答在截断后没有计入已发字节，下一轮又把额度算多了；来源经过地址转换时，账目还记在了请求里自称的地址上，真正发起方与服务端看到的地址对不上。需要在模块 `gsb/batch65-go-safety-net-07` 的文件 `amplification_budget.go` 中实现包名 `task`、核心类型 `AmplificationBudget` 的放大预算：按服务端观察到的来源登记请求字节、按倍数上限约束应答、支持来源验证与时间窗回收。

公开接口：NewAmplificationBudget(cfg BudgetConfig) *AmplificationBudget；Config() BudgetConfig；SetNow(now time.Time)；SubmitRequest(req Request) (Quota, error)；Respond(source string, replyBytes int) (ReplyPlan, error)；VerifySource(source, proof string) error；SourceState(source string) (SourceAccount, bool)；ReapWindows() int；CloseSource(source string) error；Stats() BudgetStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 观察到的来源地址必须非空，单次请求字节必须在 1 到 65535 之间，否则返回 ErrInvalidRequest，且不建立账目。
2. 账目只按观察到的来源地址建立与累计，请求中声明的地址只作记录，不参与任何额度计算。
3. 每个来源的应答总额度等于累计请求字节乘以未验证倍数上限；未验证倍数小于 1 时按 1 计算。
4. 同一来源的多次请求共享同一份累计额度；并发到达的请求必须全部计入同一份账目。
5. 同时记账的来源数量受 MaxSources 限制，超限返回 ErrSourceBudget 且不建立账目；非正上限表示不限制。
6. Respond 只对已存在的来源返回应答计划；未知来源返回 ErrSourceUnknown；应答字节为负返回 ErrInvalidRequest。
7. 应答字节不超过剩余额度时按请求字节放行；超过时只放行剩余额度并把计划标记为截断，截断后的实际放行字节立即计入已发字节。
8. 剩余额度为零时放行字节为零并把计划标记为需要来源验证，不得先发后记账，也不得把超出部分留给下一次。
9. VerifySource 要求来源已存在且证明与配置中的验证凭证完全一致，否则返回 ErrInvalidVerification；验证通过后该来源按已验证倍数计算额度，验证标记不能由调用方直接写入。
10. 时间窗从来源第一条请求开始计算；窗口到期后账目整体回收，来源状态查询返回 false，新的请求从新窗口重新累计；窗口长度非正表示不回收；CloseSource 移除来源账目，未知来源返回 ErrSourceUnknown。
11. 同一来源并发发送多个小请求时预算必须共享，不能各自按单请求的倍数计算；应答被截断后仍要计入已发字节，截断部分不得视为未发送；来源地址经过转换时按服务端看到的地址记账，不能按请求内声明的地址。
12. 快照必须保留每个来源的请求字节、已发字节、验证标记、窗口起点与全部计数；恢复后的剩余额度必须从原账目继续计算；空载荷或无法识别的快照返回 ErrBadSnapshot 且现有账目不变。

硬约束：同一来源上的并发请求与应答必须串行记账，累计放行字节不得超过累计请求字节乘以倍数上限（并发/原子、上限/预算）；截断只能发生在放行之前，放行字节必须当场入账（顺序）；验证标记、窗口起点与账目必须随快照往返，恢复后未验证来源不得使用已验证额度（快照/恢复）。

请交回同一来源连续请求后的累计额度与截断放行字节、伪造验证证明后的实际倍数，以及窗口回收前后的来源计数。

## 运行方式

```bash
go test ./...
```
