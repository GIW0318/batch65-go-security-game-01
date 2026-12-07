# batch65-go-game-render-09

模块路径：`gsb/batch65-go-game-render-09`
包名：`task`
实现文件：`soft_particle_depth_fader.go`
用例目录：`tests/`

## 题面

水面与雾效里的粒子穿过地形时，要么整片突然消失，要么在几何表面切出一条硬边；同一颗粒子在镜头边缘重复提交时，淡出程度还会叠加。范围是模块 `gsb/batch65-go-game-render-09` 的文件 `soft_particle_depth_fader.go`，包名 `task`，核心类型 `SoftParticleDepthFader`，负责场景深度采样、遮挡判定、淡出带映射与单帧采样预算。

公开接口：NewSoftParticleDepthFader(cfg FadeConfig) *SoftParticleDepthFader；Config() FadeConfig；BeginFrame(frame DepthFrame) error；Fade(frag ParticleFragment) (FadeResult, error)；FadeBatch(frags []ParticleFragment) ([]FadeResult, error)；Result(fragmentID int) (FadeResult, bool)；SceneDepthAt(x, y int) (float64, bool)；SamplesUsed() int；FrameID() int；Stats() FadeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. BeginFrame 要求帧宽高为正、深度数组长度等于宽乘高、深度有限且非负，否则返回 ErrInvalidFrame，并保留上一帧状态；尚未载入帧时采样返回 ErrNoFrame。
2. 片元编号必须为正，屏幕坐标必须落在当前帧内，深度有限且非负，不透明度在零到一之间，否则返回 ErrInvalidFragment，且不占用采样名额。
3. 场景深度减去片元深度得到深度差；深度差小于零表示片元在几何后方，直接丢弃，输出不透明度为零。
4. 深度差大于零且小于淡出距离时，淡出系数等于深度差除以淡出距离，输出不透明度等于原不透明度乘系数；深度差等于零时系数为零，按完全透明处理而不是丢弃。
5. 深度差达到或超过淡出距离时不做淡出，输出原不透明度；淡出距离为零时不做除法，深度差为正按原不透明度、为负按丢弃。
6. 场景深度等于背景值的像素不做淡出，输出原不透明度，但仍占用一个采样名额。
7. 单帧已采样片元数受上限约束；名额用尽后提交的片元按原不透明度输出并标记未采样，不改变已经产生的结果。
8. 采样名额按片元编号升序分配，与提交顺序无关；同一批片元无论以何种顺序提交，每个编号得到的系数与是否采样都相同。
9. 同一片元在同一帧内只采样一次；重复提交返回首次结果，不重复占用名额，已经淡出的片元不回改。
10. FadeBatch 先校验整批片元，任一片元不合法则整批不生效并返回错误；整批输出按片元编号升序排列。
11. Result 返回已采样片元的结果与是否存在；SceneDepthAt 返回当前帧某像素的场景深度；SamplesUsed 返回本帧已用名额；Stats 返回帧数、片元数、已采样数、跳过数与丢弃数。
12. 快照保留配置、帧号、深度缓冲、已采样结果、已用名额与统计；恢复后继续使用剩余名额，同一片元不重复采样；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一片元位置、同一场景深度与同一淡出距离产生相同的淡出系数，与提交顺序无关（确定性）；单帧采样片元数有硬上限，超预算片元按原不透明度输出且不占用后续名额（上限/预算）；帧号、已用名额与已采样结果必须随快照往返，恢复后同一片元不得重复采样（快照/恢复）。

请交回半个淡出距离处的不透明度、片元落到几何后方时的丢弃结论，以及名额用尽后仍未采样的片元清单。

## 运行方式

```bash
go test ./...
```
