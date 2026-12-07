# batch65-go-game-dev-10

模块路径：`gsb/batch65-go-game-dev-10`
包名：`task`
实现文件：`potion_composition_arbiter.go`
用例目录：`tests/`

## 题面

药剂调制结果与坩埚记录不一致：一对冲突成分只有一侧超过阈值时被判成废液；强度超过封顶后剩余部分被折成负面效果；废液倒掉后已经投入的材料又回到可用状态。需要把成分累加、冲突判定、强度封顶与清空规则固定下来。范围是 gsb/batch65-go-game-dev-10 的 potion_composition_arbiter.go，包名 task，核心类型 PotionCompositionArbiter，负责成分权重登记、材料表、冲突对、坩埚向量与成品结算。坩埚只记录本轮投料，成功与判废都不能把材料退回材料表；冲突判定发生在调制请求进入时，而不是投料时；材料的成分表必须整表合法，不能只写入其中一部分。投料请求被拒绝时坩埚与消耗标记都保持原样。

公开接口：NewPotionCompositionArbiter(cfg PotionConfig) *PotionCompositionArbiter；Config() PotionConfig；RegisterComponent(componentID string, weight int) error；RegisterMaterial(materialID string, amounts map[string]int) error；RegisterConflictPair(componentA, componentB string) error；AddMaterial(requestSeq int64, materialID string) error；Brew(requestSeq int64) (BrewResult, error)；Cauldron() []ComponentAmount；Spent(materialID string) (bool, error)；Stats() PotionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 成分标识必须非空，权重为正；重复成分返回 ErrComponentExists。
2. 材料标识非空，成分表至少一项，每项数量为正且成分已登记；重复材料返回 ErrMaterialExists，未知成分返回 ErrComponentNotFound。
3. 冲突对的两侧必须不同且都已登记；同一对以任意顺序重复登记返回 ErrConflictExists。
4. 投料请求号必须为正；未知材料返回 ErrMaterialNotFound；同一请求号只累加一次，重复相同参数返回成功，参数不同返回 ErrDuplicateRequest。
5. 坩埚中的材料份数受 MaxMaterials 限制；超限投料整次拒绝并返回 ErrCauldronFull，坩埚向量不变。
6. 每份材料按其成分向量累加到坩埚，Cauldron 按成分标识升序返回当前总量，累加与投料顺序无关。
7. 同一材料只能投入一次，投入后即被消耗；再次投入返回 ErrMaterialSpent。
8. 空坩埚调制返回 ErrEmptyCauldron；调制请求号同样只生效一次，重复提交返回同一份结果。
9. 冲突对两侧都达到或超过 ConflictThreshold 时判为废液，废液结果不产生强度，坩埚在判定后清空。
10. 未判废时强度取各成分总量乘登记权重之和，超过 StrengthCap 时按封顶截断，超出的部分不转为其他效果。
11. 调制成功或判废都会清空坩埚并保留材料已消耗的记录；快照要保留成分权重、材料表、冲突对、坩埚向量、消耗标记与调制结果记录。
12. Restore 收到空载荷或无法识别的载荷返回 ErrBadSnapshot，现有内容不变；Stats 返回成分数、材料数、冲突对数、坩埚成分种类数、调制次数与废液次数。

硬约束：投料累加与冲突判定必须在同一步完成，不能留下部分材料已加、冲突未判的中间态（并发/原子）；同一投料请求号只累加一次，向量累加与投料顺序无关（幂等/顺序）；坩埚材料份数、单侧阈值与成品强度封顶都按配置生效（上限/预算）；同一材料表与投料集合在任意调用顺序下得到相同向量与强度（确定性）。

请交回一次单侧越阈与一次双侧越阈的对照结果、封顶截断后的强度值，以及废液后的材料消耗清单。

## 运行方式

```bash
go test ./...
```
