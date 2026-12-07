# batch65-go-game-dev-07

模块路径：`gsb/batch65-go-game-dev-07`
包名：`task`
实现文件：`recipe_experiment_bench.go`
用例目录：`tests/`

## 题面

实验台给出的结果与台面记录出现偏离：两份成分完全相同的材料，只因为投料先后不同，一份命中配方、另一份被判为失败；已经登记过的配方再次摆上台面时，台面被额外扣掉一份材料；投料数量超过台面槽位时，台面被改成了半截状态。需要把投料累积、组合比对、失败残留与配方登记收拢到一处裁决。范围是 gsb/batch65-go-game-dev-07 的 recipe_experiment_bench.go，包名 task，核心类型 RecipeExperimentBench，负责材料登记、按请求号投料、按成分多重集比对配方、结算残留并维护已发现配方。残留结算只作用于台面，不改变已发现配方与配方表。

公开接口：NewRecipeExperimentBench(cfg BenchConfig) *RecipeExperimentBench；Config() BenchConfig；RegisterIngredient(ingredientID string, residuePercent int) error；RegisterRecipe(recipeID string, ingredients map[string]int) error；AddIngredient(requestSeq int64, ingredientID string, qty int) error；Attempt() (ExperimentResult, error)；Contents() []IngredientStack；Discovered() []string；IsDiscovered(recipeID string) bool；Discard() error；Stats() BenchStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 材料标识必须非空，残留比例在 0 到 100 之间且包含端点；重复登记返回 ErrIngredientExists。
2. 配方标识非空，成分表至少一项，每个成分数量为正且已登记；重复标识返回 ErrRecipeExists，成分多重集与已有配方相同返回 ErrRecipeConflict。
3. 投料请求号必须为正；未登记材料返回 ErrIngredientNotFound；单次数量必须在 1 到 MaxBatchQty 之间，否则返回 ErrInvalidQuantity。
4. 同一请求号只累加一次；重复提交相同材料与数量返回成功且台面不变，换用不同材料或数量复用请求号返回 ErrDuplicateRequest。
5. 台面按不同材料种类计算槽位，超过 MaxSlots 时整次投料被拒绝并返回 ErrBenchFull，台面保持投料前的内容。
6. 投料按材料累加数量；Contents 按材料标识升序返回；同一材料多次投入的数量相加。
7. 空台面尝试合成返回 ErrEmptyBench，且不发生任何登记或残留结算。
8. 配方比对使用成分多重集，命中后登记该配方、清空台面并返回已发现结果；登记与清台在同一步完成。
9. 已登记配方再次被同一组合命中时，按已知配方直接结算并清空台面，返回已知结果，不重复登记，也不额外扣减台面之外的材料。
10. 未命中时按每种材料登记的残留比例保留数量并向下取整，保留量为零的材料从台面移除，其余材料继续留在台面。
11. 快照保留已登记材料与比例、配方表、已发现配方的登记顺序、台面内容与请求号记录；恢复后继续投料与合成必须从原状态接续，不能用空台面覆盖。
12. Restore 收到空载荷或无法识别的载荷返回 ErrBadSnapshot，现有内容不变；Stats 返回材料种类数、配方数、已发现数、台面种类数与尝试次数。

硬约束：命中时的配方登记与台面清空必须在同一步完成（并发/原子）；同一配方只登记一次，成分比对与投料顺序无关，同一请求号只累加一次（幂等/顺序）；台面槽位数、单次投料量与残留比例都按配置封顶，超限一律失败关闭（上限/预算）。

请交回同一组合不同投料顺序的比对结论、未命中后的残留清单，以及槽位超限被拒绝时的台面快照。

## 运行方式

```bash
go test ./...
```
