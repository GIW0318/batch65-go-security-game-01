# batch65-go-game-av-06

模块路径：`gsb/batch65-go-game-av-06`
包名：`task`
实现文件：`roi_crop_scaler.go`
用例目录：`tests/`

## 题面

某批竖屏直播的裁剪输出在播放器里出现彩色边缘抖动：同一帧在亮度上看起来正常，但色度边缘出现半块错位，画面右侧还留着一条来自画面外的色带。排查发现，裁剪矩形直接按原始坐标从帧里取像素，既没有把左上角对齐到色度块，也没有把宽高补成偶数，缩放时又把源坐标直接截断成整数，导致最后一列出现台阶。

范围是模块 gsb/batch65-go-game-av-06 的文件 roi_crop_scaler.go，包名 task，核心类型 RoiCropScaler，负责在亮度平面上钳制裁剪矩形、按 4:2:0 子采样对齐色度、按目标尺寸做水平与垂直分离的双线性缩放，并在行预算内逐行产出。

公开接口：NewRoiCropScaler(cfg RoiConfig) *RoiCropScaler；Config() RoiConfig；SetROI(rect RoiRect) error；ROI() RoiRect；AlignSource(width, height int) (RoiRect, bool)；SubmitFrame(frame FramePlanes) (RoiOutput, error)；ContinueFrame() (RoiOutput, error)；Output() RoiOutput；Pending() bool；RowsDone() int；Stats() RoiStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置要求目标宽高与单次产出行数为正，否则返回 ErrInvalidConfig；帧登记要求宽高为正，亮度平面长度等于宽乘高，两个色度平面长度等于宽高各加一后折半的乘积，不符合返回 ErrInvalidFrame。
2. 未设置矩形时按整帧处理；SetROI 要求宽高为正，负的左上角坐标允许，重复设置覆盖旧值并计入矩形更新次数，宽高非正返回 ErrInvalidRect。
3. AlignSource 先在亮度平面把矩形与帧求交；左上角向下取偶，右下边界若为奇数且仍小于帧宽或帧高则加一取偶，扩展部分取帧内真实像素。
4. 若右边界已经贴在帧的右边界且宽度为奇数，则改为把左边界右移一格收缩，而不是复制边界像素充数。
5. 求交结果为空或矩形完全落在帧外时，AlignSource 返回 false；该帧直接产出一张全零输出、把无效标记置位并立即封存，不消耗行预算。
6. 输出第 i 列对应源列 i 乘源宽除以目标宽的整数商，余量为同一乘法对目标宽取余；第 j 行按同样规则对应源行，相邻样本越界时取边界样本。
7. 四个权重之和对目标宽乘目标高做整数除法，向下取整，全程不使用浮点，保证同一输入逐像素一致。
8. 目标宽高与对齐后的源宽高完全相等时余量为零，不做滤波，直接逐像素搬运。
9. 每次 SubmitFrame 与 ContinueFrame 最多产出 RowBudget 行；尚未产出的行沿用上一帧同序号行的内容，且不推进该行的相位余量。
10. 帧号必须严格大于上一帧帧号，否则返回 ErrFrameOrder；上一帧尚未封存时提交新帧返回 ErrFramePending。
11. 每产出一条亮度行，若行号为偶数，同时产出对应的一条色度行；色度按同一套相位规则从对齐后的色度区域缩放得到，目标色度宽高分别为目标宽高加一后折半。
12. 快照保存配置、当前矩形、源帧、输出缓冲、已产出行号、上一帧号与统计计数；恢复后从下一行继续，结果与不中断处理逐像素一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一矩形、同一目标尺寸与同一帧内容必须产出逐像素相同的输出，相位取整规则固定（确定性/帧序）；单次提交或续处理的产出行数受 RowBudget 限制，超出部分保留上一帧行内容（上限/预算）；矩形、相位余量、已产出行号与输出缓冲必须随快照往返，恢复后不得重做已完成的行（快照/恢复）。

请交回奇数坐标矩形对齐后的源区域、四比三缩放的最后一列取值，以及行预算截断后输出中仍属于上一帧的行号。

## 运行方式

```bash
go test ./...
```
