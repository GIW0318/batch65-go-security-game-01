# batch65-go-game-dev-09

模块路径：`gsb/batch65-go-game-dev-09`
包名：`task`
实现文件：`unidentified_item_appraiser.go`
用例目录：`tests/`

## 题面

未鉴定物品在换人鉴定后出现了两份结论：第一名鉴定者给出的属性阶在第二次鉴定后被改写，赝品换一个人鉴定又变回可交易；鉴定台品阶不足时鉴定次数却被扣掉，真正够品阶时反而提示次数用尽。需要把属性揭示、结论写入、鉴定者绑定与真伪标记固定下来。范围是 gsb/batch65-go-game-dev-09 的 unidentified_item_appraiser.go，包名 task，核心类型 UnidentifiedItemAppraiser，负责物品登记、鉴定台登记、首次鉴定、换人复鉴与结论快照。换人复鉴只增加次数，不改写首次结论；结论一旦落盘，任何鉴定者都只能读到同一份。结论与次数一起封存，不能只恢复其中一项。

公开接口：NewUnidentifiedItemAppraiser(cfg AppraisalConfig) *UnidentifiedItemAppraiser；Config() AppraisalConfig；AddBench(benchID string, grade int) error；RegisterItem(itemID, category, appearance string, seed int64, gradeRequired int) error；Inspect(itemID string) (Item, bool)；Appraise(requestSeq int64, appraiserID, itemID, benchID string) (AppraisalResult, error)；Conclusion(itemID string) (AppraisalResult, bool)；Attempts(itemID string) (int, bool)；Tradable(itemID string) (bool, error)；Stats() AppraiserStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 物品标识、类别与外观标识都必须非空，品阶要求在 1 到 MaxGrade 之间，种子不得为负；重复物品返回 ErrItemExists。
2. 鉴定台标识非空，品阶在 1 到 MaxGrade 之间；重复鉴定台返回 ErrBenchExists。
3. 未鉴定物品只暴露类别与外观；Inspect 在鉴定前不得返回属性阶、真伪、鉴定者或可交易标记，Tradable 返回 ErrNotAppraised。
4. 鉴定请求号必须为正，鉴定者标识非空；未知物品返回 ErrItemNotFound，未知鉴定台返回 ErrBenchNotFound。
5. 鉴定台品阶低于物品要求时返回 ErrBenchGradeTooLow，物品保持未鉴定，且不推进该物品的鉴定次数。
6. 首次鉴定按物品种子与鉴定台品阶确定属性阶与真伪；真品写入后可交易，赝品写入后标记为不可交易。
7. 结论写入与首次鉴定次数递增在同一步完成；结论写入后物品不再接受新的结论。
8. 同一鉴定者对同一已鉴定物品重复鉴定返回既有结论，不新增鉴定次数；换用另一鉴定者重复鉴定会消耗一次鉴定次数，但结论与绑定者保持不变。
9. 每件物品的鉴定次数上限为 MaxAttempts，按物品累计，不因更换鉴定者而清零；次数用尽后再换人鉴定返回 ErrAttemptsExhausted，既有结论不变。
10. 同一请求号只生效一次；重复提交相同参数返回同一结论，参数不同返回 ErrDuplicateRequest。
11. 快照保留物品、鉴定台、结论、鉴定次数、绑定鉴定者与请求号记录；恢复后结论、次数与绑定不得重置。
12. Restore 收到空载荷或无法识别的载荷返回 ErrBadSnapshot，现有内容不变；Stats 返回物品数、已鉴定数、真品数、赝品数、鉴定台数与累计鉴定次数。

硬约束：结论写入与鉴定次数递增必须在同一步完成（并发/原子）；同一物品只产生一份结论，换人复鉴不得改写结论或绑定者，赝品结论写入后不能被翻案（幂等/顺序）；鉴定次数、鉴定台品阶要求与赝品占比都按配置生效（上限/预算）；鉴定者离线后结论仍绑定原鉴定者（恢复/持久）。

请交回首次鉴定与换人复鉴的结论对照、低品阶鉴定台被拒绝后的物品状态，以及快照恢复后的绑定结果。

## 运行方式

```bash
go test ./...
```
