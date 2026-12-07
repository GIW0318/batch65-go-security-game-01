# batch65-go-game-av-03

模块路径：`gsb/batch65-go-game-av-03`
包名：`task`
实现文件：`block_motion_searcher.go`
用例目录：`tests/`

## 题面

启用块匹配运动估计后，画面里横向移动一像素的小物体被算成了零运动，整帧向量场还有一半宏块与上一帧一样；另一次当前帧与参考帧完全相同，搜索仍把单帧候选预算全部用完，后半帧的宏块被标成未搜索。范围是 gsb/batch65-go-game-av-03 的文件 block_motion_searcher.go，包名 task，核心类型 BlockMotionSearcher，负责参考帧管理、宏块预测、菱形搜索、早退判定与整帧向量场封存。

公开接口：NewBlockMotionSearcher(cfg SearchConfig) *BlockMotionSearcher；Config() SearchConfig；SetReference(frame Frame) error；Reference() (Frame, bool)；Estimate(current Frame) (FrameField, error)；Field() FrameField；VectorAt(col, row int) (MotionVector, bool)；Generation() int；Stats() SearchStats；Reset() error；SetEarlyExit(threshold int) error；RemainingBudget() int；Snapshot() ([]byte, error)；Restore(data []byte) error。

1. 帧宽高必须为正且都能被宏块边长整除，像素个数等于宽乘高，每个像素取非负整数；不满足返回 ErrInvalidFrame，参考帧与向量场不变。
2. Estimate 之前必须先设置参考帧，否则返回 ErrNoReference；当前帧尺寸与参考帧不一致返回 ErrFrameMismatch，已提交的向量场与参考帧保持原样。
3. 每个宏块先比较零向量与上一帧同位置向量两个预测的绝对差和，取较小者作为搜索起点；两者相等时选零向量，不选帧间预测。
4. 从起点开始按菱形搜索：每轮评估当前中心以及上下左右四个方向、距离为当前半径的候选，把中心移到该轮最优候选，然后半径减半，直到半径为零再评估一次中心。
5. 候选向量指向参考帧外时按边界复制取值，既不算无效候选，也不提前终止该宏块的搜索。
6. 某一轮的最优代价低于早退阈值时立即结束该宏块；早退阈值等于零时不早退，必须把半径收缩到零。
7. 代价相等时先比候选向量到预测向量的距离，再按候选评估的固定扫描顺序稳定取舍；同一参考帧、同一当前帧、同一参数必须得到逐宏块相同的向量。
8. 整帧所有宏块先在临时表累积，全部完成再一次性写入参考向量场并推进代次；中途失败不得留下部分宏块来自新帧、部分来自旧帧的向量场。
9. 单帧候选评估次数受 MaxCandidatesPerFrame 硬上限约束；预算在某个宏块中途耗尽时，该宏块用已评估的最优向量封存并标记已搜索，后续宏块全部沿用预测向量并标记未搜索。
10. 宏块按行优先覆盖整帧，VectorAt 只接受已提交向量场内的列号与行号，越界返回 false；Field 返回的向量场是整帧快照，后续估计不得改动已返回的快照。
11. 快照必须保留参考帧、已提交向量场、代次与计数；恢复后下一次 Estimate 在旧代次上加一，不得把参考帧回退到更早的帧。Reset 清除参考帧、已提交向量场与计数，代次回到零。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，参考帧、向量场与代次保持不变。Stats 汇总帧数、宏块数、已搜索与沿用预测数以及候选评估数。

硬约束：整帧向量场要么整帧提交、要么保持上一帧，不出现部分宏块混用；单帧候选评估次数是硬预算，耗尽后剩余宏块必须标记未搜索；同一输入必须逐宏块得到相同向量，同代价取舍不依赖遍历顺序。

请交回一像素偏移宏块的向量与是否搜索、相同帧下每帧候选评估次数，以及预算耗尽后未搜索宏块的数量。

## 运行方式

```bash
go test ./...
```
