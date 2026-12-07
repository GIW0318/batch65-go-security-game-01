# batch65-go-game-render-07

模块路径：`gsb/batch65-go-game-render-07`
包名：`task`
实现文件：`ssao_kernel_evaluator.go`
用例目录：`tests/`

## 题面

一段平直的墙面在镜头移动时会出现整片发灰的脏斑，地面与墙角的接触处反而没有暗部；换成旋转视角后同一像素的暗部还会跳动。范围是模块 `gsb/batch65-go-game-render-07` 的文件 `ssao_kernel_evaluator.go`，包名 `task`，核心类型 `SsaoKernelEvaluator`，负责逐像素核旋转、半球采样、深度范围校验、遮蔽归一与双边模糊。

公开接口：NewSsaoKernelEvaluator(cfg SsaoConfig) *SsaoKernelEvaluator；Config() SsaoConfig；RotationQuarter(x, y, frameID int) int；SetKernel(samples []KernelSample) error；Kernel() []KernelSample；Evaluate(frame SsaoFrame) (SsaoResult, error)；Blur(frame SsaoFrame, result SsaoResult) (SsaoResult, error)；OcclusionAt(result SsaoResult, x, y int) (float64, bool)；LastResult() (SsaoResult, bool)；Stats() SsaoStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 帧宽高必须为正、深度数组长度等于宽乘高、深度有限且非负，否则返回 ErrInvalidFrame；没有设置核时求值返回 ErrNoKernel。
2. 核样本由横纵偏移与深度偏置组成；深度偏置必须小于等于零，样本不能全部退化到零偏置与零偏移，否则返回 ErrInvalidKernel；Kernel 返回副本。
3. 旋转相位由像素横坐标、纵坐标与帧号三者相加后对四取余决定，同一像素同一帧恒定；相位每加一表示绕法线转四分之一圈，相邻像素与相邻帧都可以不同。
4. 每个像素只取核中前若干样本，样本数受每像素采样上限约束，超出部分不参与该像素的归一；上限非正表示不采样。
5. 每帧处理的像素数受上限约束，超出上限的像素输出零遮蔽并标记未求值；未求值像素不进入模糊，也不计入实际采样数。
6. 样本偏移按相位旋转后落到相邻像素；采样点深度等于本像素深度加深度偏置；采样点越界时按零遮蔽计，但仍计入该像素的样本数。
7. 只有采样点深度大于其投影像素的场景深度、且两者差值不超过遮蔽半径时，该样本才计遮蔽；超出半径按零遮蔽计，不按全遮蔽计。
8. 遮蔽率等于计入遮蔽的样本数除以该像素实际使用的样本数，再乘强度；强度为零时所有遮蔽为零。
9. 双边模糊在固定半径内对每个已求值像素取邻居；邻居权重等于一减去邻我深度差与深度范围的比值，差值达到或超过范围时权重为零；中心像素不参与邻居归一。
10. 邻居权重之和为零时保留原遮蔽率，不除以零；其余情形按加权平均写入，未求值像素保持原值。
11. 统计返回帧数、已求值像素数、实际采样数与因上限跳过的像素数；快照保留核、帧号、最近结果与统计，恢复后核与统计一致，空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一深度缓冲、同一核与同一帧号产生逐像素相同的遮蔽率，旋转相位不依赖遍历顺序（确定性）；每像素采样数与每帧像素数都是硬上限，超限像素输出零遮蔽并标记未求值（上限/预算）；帧号、核与最近结果必须随快照往返，恢复后同一像素不得重复累加样本（快照/恢复）。

请交回无遮挡平面与单侧遮挡两种场景下的遮蔽率、逐像素旋转相位随帧号变化的一组取值，以及双边模糊前后的对照。

## 运行方式

```bash
go test ./...
```
