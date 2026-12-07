# batch65-go-game-render-03

模块路径：`gsb/batch65-go-game-render-03`
包名：`task`
实现文件：`subsurface_transmission_evaluator.go`
用例目录：`tests/`

## 题面

角色皮肤在背光边缘出现一条硬边：本该透出的红色散射被整块压成零，另一侧却把透射与漫反射直接相加，超过入射能量；同一材质把厚度图换成更薄的一版之后，透射项没有变化。问题位于 `gsb/batch65-go-game-render-03` 的 `subsurface_transmission_evaluator.go`，包名 `task`，核心类型 `SubsurfaceTransmissionEvaluator`，负责材质登记、厚度采样、背光判定、相位加权、透射衰减与逐帧样本预算。

公开接口：NewSubsurfaceTransmissionEvaluator(cfg TransmissionConfig) *SubsurfaceTransmissionEvaluator；Config() TransmissionConfig；SetThicknessMap(width, height int, values []float64) error；ThicknessGeneration() int；RegisterMaterial(m SubsurfaceMaterial) error；MaterialCount() int；SubmitSamples(reqs []SampleRequest) error；PendingCount() int；ProcessFrame() (FrameResult, error)；Evaluate(req SampleRequest) (TransmissionSample, error)；Stats() TransmissionStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Reset() error。

需要落地的行为：
1. 配置在首次使用时校验：IncidentEnergy、MaxScatterRadius 与 MaxSamplesPerFrame 都必须为正且有限，否则返回 ErrInvalidConfig。
2. 厚度图要求宽高为正、元素个数等于宽乘高、每个值有限且非负，否则返回 ErrInvalidThicknessMap 且不改变当前图；每接受一张新图，代次加一。
3. 材质标识去除首尾空白后必须非空，散射颜色三个分量都在 0 到 1 之间，散射半径与厚度缩放不得为负，否则返回 ErrInvalidMaterial；重复标识返回 ErrMaterialExists。
4. Evaluate 先校验配置与材质，再校验厚度图：材质不存在返回 ErrMaterialNotFound，厚度图缺失返回 ErrNoThicknessMap；像素坐标越界不报错，采样时按边缘复制取值。
5. 透射路径长度取取样点自身与另一个采样点厚度的较小值，再乘以材质的厚度缩放；第二个采样点沿光照方向在厚度图平面上的 X、Y 水平分量各偏移一个纹素，分量为零则不偏移；厚度为零时路径长度为零，透射项为零，但背光标记仍按法线与光方向的点积判定。
6. 法线与光方向都归一化后取点积；点积小于零才算背光，相位权重取点积绝对值；点积为零时透射项为零，不取半强度。
7. 有效散射半径取材质半径与 MaxScatterRadius 的较小值；透射项按散射颜色、路径长度与有效半径做指数衰减，再乘相位权重，并逐通道钳制在入射能量以内。
8. 漫反射项逐通道取入射能量减去透射项后的剩余，两者之和不超过入射能量；散射半径为零时透射项为零，但仍按同一路径完成能量扣减，背光判定不跳过。
9. SubmitSamples 用一组请求整体替换待处理序列并重置游标；任一请求的材质缺失或法线、光方向为零向量时整组拒绝，原待处理序列保持不变。
10. ProcessFrame 每调用一次帧号加一，最多求值 MaxSamplesPerFrame 个样本；返回结果包含全部待处理样本，未轮到的样本返回上一次结果并标记未更新，游标只前进已求值的数量。
11. 快照包含材质表、厚度图与代次、待处理序列和游标；恢复后 PendingCount 与下一次 ProcessFrame 的处理位置必须与原状态一致；Stats 返回材质数、待处理数、已求值数、帧数、厚度图代次与恢复次数；空载荷或无法识别的载荷返回 ErrBadSnapshot 且状态不变。

硬约束：同一材质参数、同一厚度图与同一光方向必须产生逐样本相同的透射项与漫反射项，不依赖遍历顺序；单帧求值样本数有硬上限，超预算样本保持上一次结果并标记未更新；材质表、厚度图代次与游标必须随快照往返，恢复后从下一个待处理样本继续。

请交回厚度从 2 降到 1 时透射项的变化、透射接近入射能量时漫反射的剩余值，以及一次预算中断后的未更新样本数量。

## 运行方式

```bash
go test ./...
```
