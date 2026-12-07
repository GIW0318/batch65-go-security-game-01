# batch65-go-game-dev-14

模块路径：`gsb/batch65-go-game-dev-14`
包名：`task`
实现文件：`newgame_plus_carryover.go`
用例目录：`tests/`

## 题面

通关结算后的新周目继承出现了三类错账：一件标为可继承的物品数量超过上限，超出部分被折算成货币后又写进了新周目；一件标为不可继承的装备被直接丢弃，结算报告里找不到任何剥离记录；同一次继承被重复提交后，新周目的物品数量翻倍。继承清单、旧周目背包与结算报告没有在同一次写入里完成，任何一步失败都会留下半份新周目。需要在模块 gsb/batch65-go-game-dev-14 的文件 newgame_plus_carryover.go 中实现包名 task、核心类型 NewGamePlusCarryover 的新周目继承：规则登记、存档载入、逐项筛选、数量截断、剥离记录与一次性结算。

公开接口：NewNewGamePlusCarryover(cfg CarryoverConfig) *NewGamePlusCarryover；Config() CarryoverConfig；RegisterItem(spec ItemSpec) error；Item(id string) (ItemSpec, bool)；Items() []ItemSpec；LoadSave(saveID string, cycle int, stacks []ItemStack) error；SaveStacks(saveID string) ([]ItemStack, bool)；Settle(saveID string) (CarryoverReport, error)；Report(saveID string) (CarryoverReport, bool)；Stripped(saveID string) ([]StripRecord, bool)；Stats() CarryoverStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 规则登记要求物品标识非空、类别为物品或货币、可继承物品的数量上限非负、不可继承物品必须给出剥离原因、货币折算率至少为 1，否则分别返回 ErrInvalidRequest 或 ErrInvalidItem；重复登记返回 ErrItemExists。
2. 规则按登记顺序保存，Items 按登记顺序返回副本；Item 查询未知标识返回 false；可继承物品的上限为 0 表示不写入新周目。
3. 载入存档要求存档标识非空、周目号至少为 1、至少一项物品、每项数量为正、物品都已登记、同一物品不重复出现，否则分别返回 ErrInvalidRequest、ErrInvalidSave 或 ErrItemUnknown；重复存档标识返回 ErrSaveExists。
4. SaveStacks 返回载入时的背包副本，调用方改写返回值不得影响内部状态；未知存档返回 false。
5. 结算前校验配置：新周目货币上限不得为负、剥离记录上限不得为负，否则返回 ErrInvalidConfig 且不产生报告。
6. 结算按规则登记顺序逐项处理，与存档内的物品排列顺序无关；可继承物品只写入不超过数量上限的部分，剩余部分直接丢弃，不折算为其他物品。
7. 不可继承物品整项剥离，并在结算报告中留下剥离记录，记录包含物品标识、数量与登记时给出的原因。
8. 货币按登记折算率换算，换算结果向下取整；全部货币的换算总和受新周目货币上限约束，超出部分直接截断，不额外记录，也不改写已换算的条数。
9. 同一存档只结算一次；重复提交返回首次报告，不重复写入新周目，也不增加剥离记录。
10. 全部继承项与剥离记录必须同时生成：任一规则或配置校验失败时，该存档不产生报告，已载入的背包保持原样，结算计数不增加。
11. 报告必须保留存档标识、周目号、继承项、剥离项与货币结果；Report 与 Stripped 只对已结算存档返回 true，未结算或未知存档返回 false。
12. Stats 返回规则数、存档数、结算次数、继承项条数、剥离记录条数、货币换算次数与拒绝次数；Snapshot 与 Restore 必须保留规则顺序、存档背包、结算报告与全部计数。

硬约束：全部继承项写入与剥离记录要么同时生成要么都不生成，失败不改变已载入背包（原子性）；同一存档只结算一次，逐项按登记顺序处理，重复提交返回首次结果（幂等/顺序）；单项数量上限、剥离记录条数、货币上限与折算率都受约束，超出即失败关闭（上限/预算）；同一存档在任何调用顺序下的继承项、剥离项与货币结果必须一致（确定性）。

请交回超上限物品的写入数量与多余部分去向、重复结算前后的继承条数，以及不可继承物品在报告中的剥离条数。

## 运行方式

```bash
go test ./...
```
