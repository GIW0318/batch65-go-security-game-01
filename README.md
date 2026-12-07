# batch65-go-game-render-05

模块路径：`gsb/batch65-go-game-render-05`
包名：`task`
实现文件：`shadow_bias_planner.go`
用例目录：`tests/`

## 题面

阴影贴图换到高分辨率之后，同一面墙的自阴影不但没有变淡，反而在掠射角处出现一圈亮边；总偏移上限调小后，正常方向上的法线偏移也被一起压掉，墙面重新长出条纹。问题位于 `gsb/batch65-go-game-render-05` 的 `shadow_bias_planner.go`，包名 `task`，核心类型 `ShadowBiasPlanner`，负责光源登记、纹素尺度推导、斜率因子、法线偏移申请、深度偏移补足与失效重建。

公开接口：NewShadowBiasPlanner(cfg ShadowBiasConfig) *ShadowBiasPlanner；Config() ShadowBiasConfig；RegisterLight(l ShadowLight) error；UpdateLight(l ShadowLight) (int, error)；LightCount() int；RegisterReceiver(r ShadowReceiver) error；ReceiverCount() int；TexelScale(lightID string) (float64, error)；SlopeFactor(lightID, receiverID string) (float64, error)；PlanReceiver(receiverID string) (BiasEntry, error)；PlanAll() ([]BiasEntry, error)；Entry(receiverID string) (BiasEntry, bool)；Stats() ShadowBiasStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Reset() error。

需要落地的行为：
1. 配置的 MaxSlopeFactor 必须为正且有限，否则登记光源返回 ErrInvalidConfig；光源标识去除首尾空白后非空，分辨率与覆盖范围为正，方向为有限非零向量，总偏移上限为正，深度偏移上限、法线纹素系数与深度纹素系数不得为负，否则返回 ErrInvalidLight；重复标识返回 ErrLightExists。
2. 接收面标识去除首尾空白后非空，所属光源必须已登记否则返回 ErrLightNotFound；法线必须是有限非零向量、位置必须有限，否则返回 ErrInvalidReceiver；重复标识返回 ErrReceiverExists。
3. 纹素世界尺度等于覆盖范围除以分辨率，分辨率越低尺度越大；未知光源返回 ErrLightNotFound。
4. 斜率因子取接收面法线与光源方向点积绝对值的倒数，并受 MaxSlopeFactor 截断；点积为零时直接取上限，不做除法；未知光源返回 ErrLightNotFound，未知接收面或接收面不属于该光源返回 ErrReceiverNotFound。
5. 法线偏移等于纹素尺度、斜率因子与 NormalTexels 的乘积；深度偏移目标值等于纹素尺度乘 DepthTexels。
6. 深度偏移取目标值、总偏移剩余额度与 MaxDepthOffset 三者的较小值；总偏移剩余额度等于 MaxTotalOffset 减去法线偏移，结果小于零时取零。
7. 总偏移等于法线偏移加深度偏移；法线偏移不参与压缩，即使它单独超过总上限也保持不变，此时深度偏移为零，总偏移可以高于上限。
8. 法线偏移把采样点移出阴影贴图覆盖范围时仍保留该偏移，不因越界改判为无阴影；偏移为零的接收面仍登记在偏移表中并占用计划名额。
9. PlanReceiver 对同一光源代号下已计算的接收面直接返回缓存条目，不重复计算；光源更新后该光源名下条目的代号落后，必须重新计算。
10. UpdateLight 先确认标识已登记，再校验新参数，随后把该光源代号加一并整体丢弃该光源的偏移条目，其他光源条目保持不变；未知光源返回 ErrLightNotFound，参数非法返回 ErrInvalidLight 且代号不变。
11. 快照包含光源表与各自代号、接收面表、已计算条目与计数器；恢复后 Entry 与再次 PlanAll 的结果必须与快照前一致，下一次 UpdateLight 必须从恢复的代号继续递增；Stats 返回光源数、接收面数、已计算次数、失效次数与恢复次数；空载荷或无法识别的载荷返回 ErrBadSnapshot 且状态不变。

硬约束：同一光源参数、同一接收面法线与同一上限必须产生逐接收面相同的法线偏移与深度偏移，不依赖接收面的计算顺序；总偏移与深度偏移各有硬上限，总偏移超限时只压缩深度偏移，不削减已经确定并缓存的法线偏移；光源代号与偏移表必须随快照往返，恢复后不得重复计算已计算且代号未变的接收面。

请交回同一接收面在低分辨率与高分辨率下的纹素尺度与法线偏移，总偏移超限时法线偏移与深度偏移各自的值，以及一次光源更新前后偏移条目的代号变化。

## 运行方式

```bash
go test ./...
```
