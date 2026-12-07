# batch65-go-game-dev-19

模块路径：`gsb/batch65-go-game-dev-19`
包名：`task`
实现文件：`hitstop_dilation_warden.go`
用例目录：`tests/`

## 题面

连击命中后角色动作出现跳帧：同一帧内两次不同阶位的命中把冻结时间叠加，低阶命中反而缩短了已经生效的高阶冻结；冻结结束后缩放系数直接跳回一，恢复期间再次受击时冻结帧被累加而不是按阶位重设；实体在冻结中的帧号与逻辑推进对不上，回放无法复现。需要在模块 gsb/batch65-go-game-dev-19 的文件 hitstop_dilation_warden.go 中，以包名 task 实现核心类型 HitstopDilationWarden，管理顿帧申请、冻结帧计数与时间缩放恢复。

公开接口：NewHitstopDilationWarden(cfg HitstopConfig) *HitstopDilationWarden；Config() HitstopConfig；RegisterEntity(entityID string) error；ApplyHit(entityID, hitID string, band int) (HitVerdict, error)；Step(frames int) ([]TickEvent, error)；Frame() int64；State(entityID string) (EntityState, bool)；Scale(entityID string) float64；Frozen(entityID string) bool；Stats() HitstopStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 实体标识为空返回 ErrInvalidRequest，重复登记返回 ErrEntityExists；阶位对应的冻结帧表不能为空，单次冻结上限、缩放下限与每帧恢复增量必须为正，否则登记返回 ErrInvalidConfig；阶位从 1 开始，依次对应冻结帧表的第 1 项。
2. 命中必须带非空编号与合法阶位，编号为空返回 ErrInvalidRequest，阶位越界返回 ErrInvalidHitBand，未知实体返回 ErrEntityNotFound。
3. 同一实体的同一命中编号只处理一次，重复提交返回 ErrDuplicateHit，且不改变冻结帧、缩放与命中计数。
4. 每次有效命中把实体置为冻结，冻结帧数取该阶位对应值并与单次冻结上限取较小值，缩放系数同时降到下限，这两项必须在同一步写入。
5. 冻结期间实体逻辑不推进，但全局帧号继续按步进增加；冻结帧逐帧递减，减到零时实体解除冻结并进入恢复。
6. 恢复期间缩放系数每帧增加配置的恢复增量，直到回到一；到达一后不再增加，恢复标记清除。
7. 同一帧内再次命中时只保留阶位更高的一次：阶位更高则按新阶位重设冻结帧，阶位不高于已生效阶位则忽略，不缩短也不延长当前冻结。
8. 在恢复期间再次命中会重新进入冻结，冻结帧按新阶位设定，缩放系数重新降到下限；判定需要报告是否替换了原冻结。
9. 有效命中计数、忽略次数与冻结次数必须可查询；未知实体的 Scale 与 Frozen 返回零值，不得改变统计。
10. 冻结帧耗尽与缩放恢复必须按确定的帧序推进，同一命中序列在任何运行中得到相同的帧号、冻结剩余量与缩放系数。
11. 快照必须保存全局帧号、配置、每个实体的冻结剩余量、缩放系数、恢复标记、命中计数与已处理命中编号；恢复后重复命中编号仍必须被判重，冻结与恢复从原帧继续。
12. Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有状态保持不变；Step 的帧数必须为正，否则返回 ErrInvalidFrames。

硬约束：冻结帧计数与缩放系数的写入必须在同一步完成，解除冻结与恢复标记也必须原子切换（原子性）；同一命中编号只申请一次，同帧多命中按阶位与编号确定处理顺序，快照恢复后已处理编号不得重复生效（幂等/顺序）；单次冻结帧上限、缩放下限与每帧恢复增量都必须有界，越界时失败关闭（上限/预算）；冻结与恢复按帧序推进，任何运行都必须得到相同的帧号与缩放曲线（确定性/帧序）。

请交回一次同帧多命中的冻结结果、恢复阶段的逐帧缩放系数，以及重复命中编号的判重结论。

## 运行方式

```bash
go test ./...
```
