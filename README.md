# batch65-go-game-av-01

模块路径：`gsb/batch65-go-game-av-01`
包名：`task`
实现文件：`bus_graph_router.go`
用例目录：`tests/`

## 题面

演出音频工程里，一条总线把信号发送到另一条总线之后，整段音乐出现过持续的水声；回看换图记录，提交的目标图里同时存在 A 到 B、B 到 C、C 到 A 的发送，当时的处理只删掉最后登记的一条边就继续混音，结果一部分总线按新增益出声，另一部分仍按旧增益出声。范围是 gsb/batch65-go-game-av-01 的文件 bus_graph_router.go，包名 task，核心类型 BusGraphRouter，负责总线有向图的换图校验、拓扑混音序生成、块边界原子换图以及发送增益表的维护。

公开接口：NewBusGraphRouter(cfg RouterConfig) *BusGraphRouter；Config() RouterConfig；PlanOrder(buses []int, sends []SendSpec) ([]int, error)；RequestSwap(req SwapRequest) (SwapResult, error)；StartBlock(block int64) (BlockView, error)；CurrentOrder() []int；CurrentVersion() int；SendGain(fromBus, toBus int) (float64, bool)；MixWeight(bus int) (float64, error)；PendingRequestID() string；BusDetail(bus int) (BusStat, bool)；Stats() RouterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

1. 总线编号必须为正且在整张图内唯一；每条发送的起点和终点都必须属于该图；未知总线、重复的起点终点组合、负数或非有限增益一律返回 ErrInvalidRequest 或 ErrDuplicateSend，当前图不变。
2. 换图先做环检测；存在环路就整张拒绝并返回 ErrGraphCycle，不删除环上的任何一条边。自环与两条总线互相发送构成的两节点环同样按环处理，不因起点终点相同或边数少而忽略。
3. 通过环检测后按入度为零生成唯一的拓扑混音序；同一层按总线编号升序，与发送登记先后无关；空图得到空序。
4. 总线数与发送数各有硬上限；任一项超限返回 ErrGraphTooLarge，整张图拒绝，当前图与待生效图都不变。
5. 通过校验的图进入待生效状态；同一次块边界之前再次提交且被接受的请求覆盖上一份待生效图，只有最后一份在边界生效；被拒绝的请求不清空已有待生效图。
6. StartBlock 表示进入新的音频块，块号必须严格递增；边界到达时待生效图整张替换当前图，版本号加一，块视图给出新图的混音序与每个总线的发送增益。
7. 块开始后读取混音序、发送增益或总线混权重，都必须返回该块生效时的整张图，不出现部分总线使用新增益、部分使用旧增益。
8. 换图被拒绝时不得改变当前版本、当前块号或有效图；只有被接受的请求才计入接收数，被拒绝的计入拒绝数。
9. 增益为零的发送在增益表里保留记录，仍参与环检测与拓扑序，混权重累加为零；求值时不因零增益删除这条发送。
10. MixWeight 返回该总线全部出边增益之和；总线不在当前图时返回 ErrBusUnknown；SendGain 对不存在的发送返回 false；BusDetail 返回出边数与总增益。
11. 快照必须保留当前图、待生效图、版本号、当前块号与接收拒绝计数；恢复后块号继续递增，下一次 StartBlock 把待生效图整张生效，不得重复叠加，也不得把版本号回退。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，现有图、待生效图、版本号与块号保持不变。Stats 汇总块号、版本、总线数、发送数、接收与拒绝计数；PendingRequestID 在没有待生效图时返回空串。

硬约束：一次换图要么整张新图生效，要么完整保留旧图，不出现按总线拆分的中间态；总线数与发送数按图计数，超限必须失败关闭；同一图结构只产生一个拓扑混音序，同层按编号升序，不依赖边的登记顺序。

请交回环路被拒后当前混音序与版本号、块中途换图前后同一总线混权重与发送增益的对比，以及超限请求被拒时待生效图是否仍然存在。

## 运行方式

```bash
go test ./...
```
