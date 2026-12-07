# batch65-go-game-render-01

模块路径：`gsb/batch65-go-game-render-01`
包名：`task`
实现文件：`quad_pairing_planner.go`
用例目录：`tests/`

## 题面

同一份静态场景连续导出的两次结果对不上：有的三角形被两个四边形同时引用，有的内部边完全共面却没有合并，还有的四边形顶点顺序与相邻面相反。排查后确认问题出在 `gsb/batch65-go-game-render-01` 的 `quad_pairing_planner.go`，包名为 `task`，核心类型是 `QuadPairingPlanner`，它负责顶点登记、三角形邻接、候选边代价、一对一配对以及未配对封存。

公开接口：NewQuadPairingPlanner(cfg QuadPairingConfig) *QuadPairingPlanner；Config() QuadPairingConfig；AddVertex(pos Vec3) (int, error)；VertexCount() int；RegisterTriangle(a, b, c int, uva, uvb, uvc Vec2) (int, error)；TriangleCount() int；BuildAdjacency() (int, error)；Candidates() ([]QuadEdgeCandidate, error)；Plan() (QuadPlan, error)；LastPlan() QuadPlan；Stats() QuadPairingStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Reset() error。

需要落地的行为：
1. 顶点坐标含 NaN 或无穷时拒绝登记并返回 ErrInvalidVertex；合法顶点按登记顺序得到从 0 开始的下标。
2. 三角形的三个顶点下标必须互不相同且都在范围内，否则返回 ErrInvalidTriangle；顶点集相同、绕序只是循环移位的重复三角形返回 ErrDuplicateTriangle。
3. BuildAdjacency 以排序后的顶点下标对作为边的键，只保留恰好被两个三角形共用的边，返回这类内部边的数量；没有任何三角形时返回 ErrNoTriangles。
4. 每条内部边计算法线夹角、共享边两端 UV 差值的较大者以及两侧三角形面积比；夹角超过 CoplanarDegrees 记 RejectNormalAngle，UV 差值超过 MaxUVDelta 记 RejectUVSeam，面积比超过 MaxAreaRatio 记 RejectAreaRatio，多个条件同时越界时按这个先后顺序取第一个原因。
5. 候选代价由三个归一化分量加权求和，权重取 WeightAngle、WeightUV、WeightArea；候选按代价升序排列，代价相同时较小三角形下标先出，仍然相同时按较小顶点下标对排序。
6. 配对采用贪心：从代价最低的候选开始，只有两侧三角形都未被占用才合成四边形；每个三角形最多进入一个四边形。
7. 四边形顶点顺序沿共享边取两侧对顶点，共 4 个顶点，绕序跟随面积较大三角形的首顶点顺序；另一侧顶点的 UV 取自该三角形自己的角 UV。
8. 未配对的三角形按原下标升序进入 Unpaired，不改绕序、不复制顶点；已配对三角形不得出现在 Unpaired 中。
9. 单次配对的四边形数量受 MaxQuads 约束，检查的候选边数受 MaxEdgeChecks 约束；任一预算耗尽时立即停止，已完成的配对保留，其余三角形维持未配对，BudgetHit 置为 true。
10. 三角形表变化后旧邻接失效，Plan 返回 ErrAdjacencyStale 并完整保留上一份结果；三角形表和阈值都没变时重复调用 Plan 返回同一份计划且不重复计算。
11. 快照包含顶点、三角形、邻接、已检查的候选边数与已提交计划；Stats 返回顶点总数、三角形数、内部边数、四边形数、未配对数、实际规划次数与恢复次数；恢复后 LastPlan、Stats 与已配对三角形集合必须一致，下一次 Plan 不得再次引用已配对三角形。

硬约束：同一份三角形表、同一阈值与同一预算必须产生逐边相同的候选顺序与配对结果，不依赖邻接遍历的起点；一次配对要么整体生效，要么完整保留上一份结果，任何三角形都不能被两个四边形引用；邻接、占用位图与已提交计划必须随快照往返，恢复后不得重复配对同一三角形。

请交回同一份场景的四边形数量、未配对三角形下标与两次规划逐边一致的候选顺序，并说明预算耗尽时的停止位置。

## 运行方式

```bash
go test ./...
```
