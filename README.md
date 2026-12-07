# batch65-go-safety-net-06

模块路径：`gsb/batch65-go-safety-net-06`
包名：`task`
实现文件：`original_destination_binding.go`
用例目录：`tests/`

## 题面

透明代理在接管一条连接后，原本应转发到本机重定向记录里的原始目的地址，实际却把请求发往了请求头里的主机名；另一些连接在重定向记录已经消失时仍然被放行，代理因此变成了可被随意指定目标的开放入口。更严重的是，同一条记录被两条连接同时取走，后一条覆盖了前一条的绑定，已经建立的转发目标在运行中被悄悄替换，原始目的、代际与消费状态都无从核对。需要在模块 `gsb/batch65-go-safety-net-06` 的文件 `original_destination_binding.go` 中实现包名 `task`、核心类型 `OriginalDestinationBinding` 的原始目的绑定：登记重定向记录、核对连接标记、把记录绑定到连接，并且只在记录仍然有效时给出转发目标。

公开接口：NewOriginalDestinationBinding(cfg BindingConfig) *OriginalDestinationBinding；Config() BindingConfig；SetNow(now time.Time)；RegisterRecord(recordID, mark, address string, port int) (DestinationRecord, error)；LookupRecord(recordID string) (DestinationRecord, bool)；Takeover(req TakeoverRequest) (Binding, error)；Binding(connID string) (Binding, bool)；ForwardTarget(connID string) (Target, error)；CloseConnection(connID string) error；ConsumeRecord(recordID string) error；RetireRecord(recordID string) error；Stats() BindingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 记录标识、连接标记与原始地址都必须非空，端口必须落在 1 到 65535；不合法返回 ErrInvalidRequest，且不写入任何记录。
2. 同一记录标识重复登记返回 ErrRecordExists，不能覆盖原地址与原端口；记录数量受 MaxRecords 限制，超限返回 ErrRecordBudget；非正上限表示不限制。
3. 新登记记录的接管代际从 1 开始，LookupRecord 返回副本；未知记录标识返回 false。
4. Takeover 要求连接标识、记录标识与连接标记都非空，否则返回 ErrInvalidRequest；同一连接已有绑定时返回 ErrAlreadyBound，不得覆盖原绑定。
5. 记录不存在返回 ErrRecordMissing，已退役返回 ErrRecordRetired，已消费返回 ErrRecordConsumed；后到请求都不得创建绑定，也不得改动记录。
6. 请求携带的标记与记录不一致时返回 ErrMarkMismatch；核对失败只能拒绝，不得退化为按请求头中的主机名或端口转发。
7. 成功接管后，绑定里的地址、端口与代际只能取自记录，请求头中的主机与端口即使存在也必须完全忽略；一条记录一生只能绑定一条连接，重复接管返回 ErrRecordBound。
8. ForwardTarget 只对仍有活动绑定的连接返回目标；绑定不存在返回 ErrNoBinding；记录已被消费、已退役或绑定归属变化时返回 ErrStaleBinding，按异常终止处理，不得继续使用旧目标。
9. CloseConnection 清除活动绑定但不释放记录；未知连接或重复关闭返回 ErrNoBinding；关闭后的连接再次转发必须失败。
10. ConsumeRecord 标记记录已被消费，重复消费返回 ErrRecordConsumed；RetireRecord 标记记录退役，重复退役视为成功；两者对未知记录返回 ErrRecordNotFound，且都不删除记录本身。
11. 记录存在但端口为零时必须拒绝，不能按协议默认端口补齐；同一连接重放接管请求时第二次必须拒绝而不是覆盖绑定；记录已被消费但连接仍然活跃时，下一次取目标必须按异常终止，不得继续用旧目标。
12. 快照必须保留记录、绑定、消费与退役标记、接管代际以及拒绝计数；恢复后仍有效的绑定可以继续取目标，已消费记录不得重新接管；空载荷或无法识别的快照返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一记录上的并发接管只能有一个连接成功，其余必须返回 ErrRecordBound 且不得改写记录（并发/原子）；消费标记、退役标记、绑定归属与代际必须随快照往返，恢复后不得把已消费记录重新放行（快照/恢复）；转发目标只来自记录，请求头字段永远不参与选路，记录一旦不可信必须失败关闭（失败关闭/顺序）。

请交回请求头主机与记录目标不一致时的实际目标、两条连接争用同一记录时的成功计数，以及消费后再次接管的拒绝结论。

## 运行方式

```bash
go test ./...
```
