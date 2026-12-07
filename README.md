# batch65-go-game-render-04

模块路径：`gsb/batch65-go-game-render-04`
包名：`task`
实现文件：`froxel_scattering_integrator.go`
用例目录：`tests/`

## 题面

体积雾在镜头穿过后出现横向条纹：同一密度场下，远景亮度和上一帧对不上；把注入做到一半切到下一帧时，读到的网格既有新密度又有旧光照；单条视线在网格深处的雾量还会整段消失。相同输入在同一台机器上重跑两次，远景亮度也不一致，说明累加过程混入了上一帧的残留状态。问题位于 `gsb/batch65-go-game-render-04` 的 `froxel_scattering_integrator.go`，包名 `task`，核心类型 `FroxelScatteringIntegrator`，负责 froxel 网格注入、消光与前向散射计算、双缓冲提交、逐视线累加与逐帧预算。

公开接口：NewFroxelScatteringIntegrator(cfg FroxelConfig) *FroxelScatteringIntegrator；Config() FroxelConfig；Frame() int；BeginFrame() error；InjectDensity(x, y, z int, density float64) error；InjectLight(x, y, z int, dir Vec3, irradiance RGB) error；CommitFrame() error；ExtinctionAt(x, y, z int) (float64, error)；ScatteringAt(x, y, z int) (RGB, error)；Phase(dot float64) float64；Ray(x, y int) (RayResult, error)；RayAll() ([]RayResult, error)；Stats() FroxelStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Reset() error。

需要落地的行为：
1. 配置在 BeginFrame 时校验：宽、高、深、MaxInjectionsPerFrame 与 MaxStepsPerRay 都必须为正，Extinction 必须为正，PhaseG 必须在 -0.99 到 0.99 之间，Ambient 三个分量必须在 0 到 1 之间，否则返回 ErrInvalidConfig。
2. 同一时间只能有一个未提交的帧；重复 BeginFrame 返回 ErrFrameOpen；未 BeginFrame 就注入返回 ErrFrameNotOpen。
3. 注入坐标必须落在网格范围内，否则返回 ErrInvalidFroxel；密度与辐照度必须有限且非负，光源方向必须是有限非零向量，否则返回 ErrInvalidValue。
4. 每帧的注入次数受 MaxInjectionsPerFrame 约束，密度注入与光照注入各计一次；超限返回 ErrInjectionBudget，已注入内容保留。
5. BeginFrame 清空后缓冲；注入只写后缓冲；CommitFrame 把后缓冲整体换到前缓冲并让帧号加一，前缓冲的读取方法在提交前看不到新内容。
6. 消光等于已提交密度乘 Extinction；散射系数等于已提交辐照度乘相位权重再乘密度；两者都只读前缓冲。
7. 相位函数对背向光源返回零；在朝向视线的半球内随夹角减小而单调增大；视线方向固定为 +Z。
8. 逐视线累加从近到远进行，每步用当前累积透射率加权该 froxel 的散射项，再用该步的透射率衰减；步数取网格深度与 MaxStepsPerRay 的较小值，Ray 结果携带列坐标、辐射度、最终透射率、实际步数与帧号。
9. 网格密度为零的 froxel 消光为零，但仍占用一个步进序号，不跳过该序号；光源位于 froxel 后方时相位权重为零，不产生负向贡献。
10. 累加步数超过网格深度时在最后一个 froxel 截断，剩余透射率并入环境项；环境项按最终累积透射率加入结果。
11. 快照包含前缓冲、未提交的后缓冲、帧号与计数器；恢复后 Ray 与 ExtinctionAt 必须返回与快照前一致的值，下一次提交从恢复的帧号继续递增；Stats 返回帧号、当前帧注入数、已求值视线数、提交次数与恢复次数；空载荷或无法识别的载荷返回 ErrBadSnapshot 且状态不变。

硬约束：一帧的注入与累加要么整帧提交到后缓冲再整体切换，要么完整保留上一帧结果，读取方不得看到半注入网格；单帧注入数与单条视线步数各有硬上限，超预算部分不参与累加并保持环境项；同一密度场、同一光源表与同一网格分辨率必须产生逐 froxel 相同的散射与逐视线相同的累加值。

请交回两帧之间前缓冲的一致性结论、单条视线在步骤上限下的累加值，以及一次提交前后 ExtinctionAt 的变化。

## 运行方式

```bash
go test ./...
```
