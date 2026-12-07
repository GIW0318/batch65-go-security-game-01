# batch65-go-game-render-06

模块路径：`gsb/batch65-go-game-render-06`
包名：`task`
实现文件：`bloom_pyramid_compositor.go`
用例目录：`tests/`

## 题面

关卡里的高亮光源一多，泛光就会随金字塔层数变化忽明忽暗，暗部边缘还会出现硬邦邦的台阶；同一帧重复合成两次，结果也不一致，美术无法确认最终亮度。范围是模块 `gsb/batch65-go-game-render-06` 的文件 `bloom_pyramid_compositor.go`，包名 `task`，核心类型 `BloomPyramidCompositor`，负责阈值分段、软膝映射、金字塔降采样、逐级加权、上采样叠加与能量归一。

公开接口：NewBloomPyramidCompositor(cfg BloomConfig) *BloomPyramidCompositor；Config() BloomConfig；KneeWeight(luma float64) float64；ThresholdFrame(frame BloomFrame) (BloomLevel, error)；BuildPyramid(frame BloomFrame) ([]BloomLevel, error)；Compose(frame BloomFrame) (BloomFrame, error)；Publish(frame BloomFrame) error；Current() (BloomFrame, bool)；Levels() ([]BloomLevel, bool)；Stats() BloomStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 帧的宽高必须为正，亮度数组长度必须等于宽乘高，所有亮度必须有限且非负，否则返回 ErrInvalidFrame，且已经发布的帧保持不变。
2. 软膝权重按亮度分段：低于阈值权重为零；进入阈值到阈值加膝宽之间按比值平方从零升到一；高于阈值加膝宽权重为一。
3. 亮度先按裁剪上限截断再参与计算，截断后的亮度减去阈值再乘软膝权重得到该像素的亮度贡献；裁剪上限不低于阈值时，超过上限的像素只按上限计入，不把超出部分带入更粗的级。
4. 单帧像素总数超过像素上限返回 ErrFrameBudget，整帧不进入金字塔，已经发布的结果保持不变；上限非正表示不限制。
5. 第零级是阈值化结果；随后每一级由上一级按两乘两邻域取平均降采样，宽高各自取半并向下取整，任一维降到零即停止。
6. 金字塔总级数受级数上限约束；超出上限的级不生成、不参与合成，也不计入累计处理像素数。
7. 合成从最粗一级开始，逐级把上一轮结果按最近邻放大到当前级尺寸，再加上当前级亮度乘该级权重，直到第零级。
8. 合成结果除以参与合成的各级权重之和；权重为零的级仍按自己的位置参与降采样链，只是不贡献亮度；权重之和为零时整帧输出为零。
9. Levels 返回最近一次合成使用的各级尺寸与权重；Current 返回已发布帧与是否存在；返回的亮度数组都是副本，调用方改写不得影响内部状态。
10. 发布必须整帧替换：先完成校验、金字塔与合成，再一次性替换；任何一步失败都保留上一帧。
11. 统计返回已发布帧数、生成级数、因上限跳过的级数与累计处理像素数。
12. 快照保留配置、已发布帧、最近一次合成的各级亮度与统计；恢复后的配置以快照为准，空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一输入帧、同一阈值与同一权重表必须产生逐像素相同的合成结果，与发布次数和调用顺序无关（确定性）；像素上限与级数上限都是硬上限，超限失败关闭（上限/预算）；整帧替换必须原子，任何中间失败都不得暴露半帧（原子性）。

请交回软膝过渡区的权重曲线取值、逐级归一前后的亮度对照，以及超预算帧被拒后仍保留的上一帧亮度。

## 运行方式

```bash
go test ./...
```
