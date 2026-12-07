# batch65-go-safety-sys-08

模块路径：`gsb/batch65-go-safety-sys-08`
包名：`task`
实现文件：`swap_area_admission.go`
用例目录：`tests/`

## 题面

两个交换区登记了同一个后备文件，系统仍把两者都标记为已启用；一次与既有优先级冲突的启用请求把原有交换区的优先级改掉；另一个交换区在页迁移尚未完成时就被停用并释放了后备设备，页没有落点；停用请求也没有经过权限复核。需要在模块 `gsb/batch65-go-safety-sys-08` 的文件 `swap_area_admission.go` 中实现包名 `task`、核心类型 `SwapAreaAdmission` 的交换区准入登记，负责加密裁决、优先级独占、页数预算、停用迁移与代际判定，所有拒绝都以导出错误值表达。

公开接口：NewSwapAreaAdmission(cfg SwapConfig) *SwapAreaAdmission；Config() SwapConfig；SetPolicy(allowUnencrypted bool) error；Enable(areaID, backingID string, priority, pages int, encrypted bool) (SwapArea, error)；BeginDisable(areaID string, generation int) (DisablePlan, error)；MigratePages(areaID string, generation int, targetAreaID string, pages int) (int, error)；FinishDisable(areaID string, generation int) error；Reclaim(areaID string) error；State(areaID string) (SwapArea, bool)；LookupBacking(backingID string) (SwapArea, bool)；LookupPriority(priority int) (SwapArea, bool)；Stats() SwapStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 区标识与后备标识必须非空，页数与优先级必须为正，否则返回 ErrInvalidRequest。
2. 同一区标识在回收前不得重复启用，返回 ErrAreaExists；同一后备标识在回收前只能登记一次，返回 ErrBackingExists；后备标识按设备或文件身份判定，与页数无关，文件扩展后再次启用仍视为重复。
3. 未加密交换区只有在全局策略允许时才能启用；策略禁止时返回 ErrUnencryptedDenied 且不留下登记；策略调整只影响后续启用与迁移目标裁决，已启用区不受影响。
4. 已启用集合内优先级必须独占；冲突返回 ErrPriorityConflict，整笔拒绝且不覆盖既有区的优先级。
5. 启用总数、单区页数与全部已启用区页数分别受 MaxAreas、MaxAreaPages、MaxTotalPages 封顶，超限返回 ErrBudgetExceeded 且不登记。
6. 每次成功启用把该区代际加一；回收后再次启用同一区标识，代际必须继续递增，不得回到一。
7. BeginDisable 只接受已启用区，代际不匹配返回 ErrStaleGeneration；进入迁移中时把当前页数记为待迁移页数。
8. MigratePages 只接受迁移中且代际匹配的区；目标为空表示迁往内存，目标非空时必须是已启用区；页数超过待迁移页数返回 ErrInvalidRequest，目标页数超限返回 ErrBudgetExceeded。
9. 迁移目标为未加密交换区且全局策略禁止未加密时返回 ErrUnencryptedDenied，迁往内存不受该策略限制。
10. FinishDisable 要求待迁移页数为零，否则返回 ErrMigrationIncomplete 并保持迁移中；完成后进入已停用并释放优先级，页数清零。
11. 只有已停用区可以回收；回收释放后备标识与登记位，但保留该区标识的代际记录；对已启用或迁移中区回收返回 ErrInvalidState。
12. 快照必须保存登记项、状态、待迁移页数、优先级占用与每区代际；恢复后携带旧代际的迁移与停用请求仍返回 ErrStaleGeneration，不得改变新代际状态；Restore 拒绝坏载荷返回 ErrBadSnapshot 且现有内容不变，Config 返回构造时的上限与策略初值。

硬约束：加密裁决、优先级占用与登记必须在同一临界区完成，不得出现部分登记；同一后备标识与同一优先级各只能有一个启用者；启用总数、单区页数与总页数都必须封顶；同一区的迁移与停用按代际与临界区顺序生效，停用先完成时后续迁移返回 ErrInvalidState，迁移先完成时停用看到最新待迁移页数。

请交回优先级冲突请求被整笔拒绝后的既有区状态、停用前页迁移的剩余页数，以及回收后再次启用的代际值。

## 运行方式

```bash
go test ./...
```
