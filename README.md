# batch65-go-game-dev-20

模块路径：`gsb/batch65-go-game-dev-20`
包名：`task`
实现文件：`clock_drift_warden.go`
用例目录：`tests/`

## 题面

对局回放的帧号与对端时间戳对不上：偏移估计被单个尖峰拉偏，窗口内明明多数样本一致，估计值却向异常样本靠拢；偏移突然越过漂移阈值后没有重新估计，帧号直接回退导致同一帧被重放；单次校正需要的跳变超过预算仍被强行应用，之后全部帧号整体偏移。需要在模块 gsb/batch65-go-game-dev-20 的文件 clock_drift_warden.go 中，以包名 task 实现核心类型 ClockDriftWarden，管理时钟样本、偏移估计与单调帧号游标。

公开接口：NewClockDriftWarden(cfg ClockConfig) *ClockDriftWarden；Config() ClockConfig；Sample(localFrame int64, peerMillis int64) (ClockEstimate, error)；Advance(frames int64) (int64, error)；Frame() int64；Offset() (int64, bool)；Reestimate() (ReestimateResult, error)；State() ClockState；PeerToLocal(peerMillis int64) (int64, error)；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 采样窗口长度、最少样本数、单次跳变上限、重估次数与每帧毫秒数都必须为正，且最少样本数不能超过窗口长度，否则采样返回 ErrInvalidConfig；本地帧号与对端时间戳不能为负，否则返回 ErrInvalidRequest。
2. 样本按本地帧号减去对端时间戳折算出的帧数计算差值，窗口只保留最近的固定数量样本，超出窗口的旧样本被丢弃。
3. 样本数达到最少样本数后才能给出就绪估计；未就绪时 Offset 返回零值与 false，PeerToLocal 返回 ErrNotSynced。
4. 偏移估计在窗口内取中位数，不取均值，样本数为偶数时取中间两个值的平均；单个异常样本不得把估计值拉向极端值。
5. 已锁定的偏移与窗口估计之差超过漂移阈值时，只标记需要重估，不立即改写偏移，也不改变帧号。
6. 重估需要足够的样本，样本不足返回 ErrInsufficientSamples；重估预算按已经执行的重估次数计，超过预算返回 ErrReestimateBudget；失败的重估保持上次偏移与已提交帧号不变，并留下受限标记。
7. 重估得到的偏移如果比上次偏移大，校正通过向前跳变补齐帧号，跳变帧数等于偏移差；偏移变小只更新偏移，帧号不回退。
8. 单次校正需要的跳变超过单次跳变上限时拒绝校正，偏移与帧号都不变，并累计拒绝次数。
9. 帧号只允许单调递增；Advance 只接受正帧数，零或负数返回 ErrInvalidFrames，任何采样或重估都不能让帧号减少。
10. PeerToLocal 用对端时间戳除以每帧毫秒数再加上当前偏移换算成本地帧号，结果必须是确定的整数，不做取整以外的修正。
11. 快照必须保存帧号、偏移、同步与漂移标记、受限标记、样本窗口、校正次数、重估次数与拒绝次数；恢复后 PeerToLocal 与后续重估都从原状态继续，样本窗口不得被清空。
12. Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有帧号、偏移与样本保持不变。

硬约束：偏移更新与帧号游标推进必须在同一步完成，成功校正后偏移、帧号与计数必须一致（原子性）；帧号只增不减，校正只能通过向前跳变补齐，绝不回退（单调性）；采样窗口长度、单次跳变上限与重估次数都必须有界，越界时失败关闭（上限/预算）；同一组样本在任何调用顺序下得到相同的中位数估计与相同帧号（确定性）。

请交回一组样本的偏移估计、一次越阈重估的跳变帧数与拒绝结论，以及快照恢复后的帧号。

## 运行方式

```bash
go test ./...
```
