# batch65-go-game-av-04

模块路径：`gsb/batch65-go-game-av-04`
包名：`task`
实现文件：`frame_pacing_governor.go`
用例目录：`tests/`

## 题面

带有相位推进的呈现器在低帧率片段里连续落后：渲染完成时刻只晚了一点点，画面却整槽整槽地往后跳，连续几帧之后再也追不上，下一次准时完成也回不到原来的节奏。范围是 gsb/batch65-go-game-av-04 的文件 frame_pacing_governor.go，包名 task，核心类型 FramePacingGovernor，负责理想呈现相位、呈现槽分配、迟到与跳槽判定以及连续跳槽后的相位复位。

公开接口：NewFramePacingGovernor(cfg PacingConfig) *FramePacingGovernor；Config() PacingConfig；Present(frameID string, completedTicks int64) (Presentation, error)；CurrentSlot() int64；SlotBoundary(slot int64) (int64, error)；PresentationOf(frameID string) (Presentation, bool)；Presented(slot int64) (Presentation, bool)；SkipStreak() int；ResetPhase(atTicks int64) error；Stats() PacingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

1. 帧间隔用有理数表示，分子与分母都必须为正，连续跳槽上限必须非负；不满足返回 ErrInvalidConfig；帧编号为空返回 ErrInvalidRequest。
2. 每个槽的边界是相位基准加上槽号乘以帧间隔；边界比较用整数交叉相乘完成，不使用浮点，保证同一组完成时刻得到同一槽号。
3. 第一帧完成时刻为零时落在零号槽；完成早于目标槽时保留到该槽呈现，不提前，也不算迟到。
4. 完成晚于目标槽但未超过一个完整间隔时，仍在目标槽呈现并标记迟到；超过一个完整间隔时跳过已过期槽，落到第一个未过期的槽，并记录跳过的槽数。
5. 完成时刻恰好等于槽边界时归入该槽，不提前到上一槽，也不跳过该槽。
6. 每个槽最多呈现一帧；同一完成刻度上的第二帧被推迟到下一个空槽，不覆盖已呈现帧；槽号只增不减。
7. 每帧记录帧编号、槽号、边界刻度、完成刻度、迟到标记、跳过槽数与是否触发相位复位；同一帧编号只允许呈现一次，重复请求返回 ErrInvalidRequest；PresentationOf 与 Presented 对未知帧或空槽返回 false。
8. 出现整槽跳过时连续跳槽计数加一；按期呈现时立即清零，不按滑动窗口累计；迟到但仍留在原槽时计数保持不变。
9. 连续跳槽计数达到上限时把相位基准重置到当前完成刻度并清零计数；复位只改变基准，不回退已呈现槽号，也不重排已有呈现记录。Stats 汇总已呈现数、迟到数、累计跳过槽数与复位次数。
10. ResetPhase 显式重置相位基准，传入刻度必须非负且不得早于最近一次已呈现的完成刻度；重置不改变当前槽号，重置后已呈现槽表仍可查询。
11. 快照必须保留相位基准、当前槽号、连续跳槽计数、已呈现槽表与帧表；恢复后不得重复使用已呈现槽，下一次呈现从快照的相位继续。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，相位、槽号、跳槽计数与已呈现槽表保持不变。

硬约束：同一组完成时刻、同一帧间隔与同一跳槽上限必须产生逐帧相同的槽号；每个呈现槽最多一帧，第二个请求只能顺延；相位基准、槽号与连续跳槽计数必须随快照往返，恢复后不得回退槽号。

请交回提前完成帧的实际槽号与迟到标记、连续跳槽触发复位后的基准与下一帧槽号，以及同一完成刻度连续多帧时各帧的槽号序列。

## 运行方式

```bash
go test ./...
```
