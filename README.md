# batch65-go-game-render-02

模块路径：`gsb/batch65-go-game-render-02`
包名：`task`
实现文件：`camera_shake_mixer.go`
用例目录：`tests/`

## 题面

爆炸事件结束后镜头晃动在一帧之内突然归零，另一次按同一帧号重放的镜头偏移与现场完全不同，还有镜头在创伤归零后仍保留上一帧的相位偏移。这些问题在同一次战斗回放里可以稳定复现。问题定位到 `gsb/batch65-go-game-render-02` 的 `camera_shake_mixer.go`，包名 `task`，核心类型 `CameraShakeMixer`，负责创伤登记、逐帧衰减、分层噪声合成、整体钳制与快照恢复。

公开接口：NewCameraShakeMixer(cfg ShakeConfig) *CameraShakeMixer；Config() ShakeConfig；SetSeed(seed uint64)；Seed() uint64；Frame() int；AddTrauma(amount float64) error；Trauma() float64；Amplitude() float64；AngleAmplitude() float64；AdvanceFrame() (ShakeOffset, error)；CurrentOffset() ShakeOffset；Layers() []float64；Stats() ShakeStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Reset() error。

需要落地的行为：
1. 配置在首次推进时校验：DecayRate 必须大于 0 且小于 1，MaxDisplacement 与 MaxAngle 必须为正，MaxLayers 必须在 1 到 MaxShakeLayers 之间，BaseFrequency 与 FrequencyStep 不得为负，ZeroThreshold 必须为正；任一不满足返回 ErrInvalidConfig。
2. AddTrauma 拒绝负值、NaN 与无穷并返回 ErrInvalidTrauma，零值视为成功但不改变状态；合法增量累加到当前创伤，登记值本身不设上限。
3. 晃动强度由创伤经平方映射得到，位移振幅为映射值与 MaxDisplacement 的乘积，角度振幅同理；创伤超过 1 时映射按 1 计算，但后续衰减仍从实际登记值开始。
4. 每次推进先用当前创伤合成偏移，再按 DecayRate 衰减；衰减结果低于 ZeroThreshold 时创伤精确置零并清空全部层相位；创伤在当帧降到零时仍输出本帧已合成的偏移，下一帧才完全静止。
5. 层频率由 BaseFrequency 与 FrequencyStep 按层号线性给出；每层的位移与旋转偏移由镜头种子、层号与帧号派生的确定性噪声给出，同一组合必须得到同一分量；Layers 返回长度等于 MaxLayers 的当前相位；某一层频率为零时该层退化为常量偏置，仍占用层名额。
6. 所有层的位移分量求和后得到位移向量，角度分量求和后得到角度向量；任一向量范数超过对应上限时，把该向量的全部分量按同一比例缩放到上限，不允许逐层截断。
7. 创伤为 0 时推进仍增加帧号，但返回的偏移各分量与振幅全部为零。
8. SetSeed 清空帧号、层相位与已提交偏移，但保留当前创伤值；Seed 返回当前种子。
9. AdvanceFrame 返回的 ShakeOffset 携带本帧使用的创伤、位移振幅、角度振幅与帧号，Clamped 标明本帧是否发生缩放；CurrentOffset 返回完全相同的字段；Stats 返回帧号、当前创伤、当前振幅、层数、累计推进次数与恢复次数。
10. 快照包含种子、帧号、创伤、各层相位与已提交偏移；恢复后 CurrentOffset 必须与原值逐分量相同，下一次推进从恢复的帧号继续。
11. Restore 拒绝空载荷与无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变；Reset 清空创伤、帧号、层相位与偏移，但保留种子与配置。

硬约束：同一镜头种子、同一帧号与同一创伤值必须产生逐分量相同的偏移，不允许依赖系统时钟或未播种的随机源；位移与角度各有硬上限，超限时按分量等比缩放，不逐层截断；创伤、各层相位与帧号必须随快照往返，恢复后同一帧重复请求返回同一偏移。

请交回同一帧重复请求的偏移一致性、创伤从 0.5 衰减到归零的逐帧振幅序列，以及一次快照往返前后的层相位对照。

## 运行方式

```bash
go test ./...
```
