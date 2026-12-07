# batch65-go-game-dev-08

模块路径：`gsb/batch65-go-game-dev-08`
包名：`task`
实现文件：`enchant_transfer_lathe.go`
用例目录：`tests/`

## 题面

跨装备转移附魔时出现了几类不一致：目标槽里已经有互斥附魔，转移先把来源清掉再报错；来源装备在写入失败后仍然少了那条附魔，强度也回不到抽取前；同一请求重复提交会连续扣两次强度。需要把抽取、校验、写入与取消做成一个可回退的流程。范围是 gsb/batch65-go-game-dev-08 的 enchant_transfer_lathe.go，包名 task，核心类型 EnchantTransferLathe，负责装备登记、附魔落槽、两段式转移、冲突回滚与请求快照。每次开始转移都会把来源装备锁住，直到提交或取消；目标装备在等待提交期间仍可被其他操作占用，因此提交时必须重新校验。

公开接口：NewEnchantTransferLathe(cfg TransferConfig) *EnchantTransferLathe；Config() TransferConfig；RegisterEquipment(itemID, ownerID string) error；Equip(itemID, slot string, enchant Enchantment) error；Inspect(itemID string) (Equipment, bool)；BeginTransfer(requestSeq int64, playerID, sourceItemID, sourceSlot, targetItemID, targetSlot string) (TransferPreview, error)；CommitTransfer(requestSeq int64) (TransferResult, error)；CancelTransfer(requestSeq int64) error；Pending(requestSeq int64) (TransferPreview, bool)；Stats() LatheStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 装备标识与归属玩家标识都必须非空；重复装备返回 ErrEquipmentExists；未知装备返回 ErrEquipmentNotFound。
2. 附魔槽以装备上的槽位名标识，同一装备的槽位数受 SlotBudget 限制，新槽位超限返回 ErrSlotBudget；槽位已有附魔时 Equip 返回 ErrSlotOccupied。
3. 附魔标识非空，附魔阶在 1 到 MaxRank 之间，强度为正，抽取次数不得为负，否则返回 ErrInvalidRequest。
4. 转移请求号必须为正；请求玩家不是来源或目标的归属者返回 ErrBindingMismatch；来源槽没有附魔返回 ErrNoEnchant。
5. 附魔的累计转移次数达到 MaxTransferChain 时拒绝抽取，返回 ErrTransferLimit，来源附魔保持不变。
6. 开始转移时按附魔阶与累计转移次数折算保留强度，折算结果不得低于 MinStrength；来源装备立即失去该附魔并被锁定。
7. 同一请求号只结算一次；重复提交完全相同的参数返回同一份预览，参数不同则返回 ErrDuplicateRequest。
8. 开始转移前若目标槽已有不同附魔标识的附魔，整次拒绝并返回 ErrSlotConflict，来源附魔仍留在原槽。
9. 目标槽已有同标识附魔时允许写入，旧附魔在新附魔落位前被剥离，并在结果中返回。
10. 提交时再次校验目标槽；出现新的互斥附魔则整次回滚：来源附魔复原、目标保持提交前内容、请求作废，返回 ErrSlotConflict。
11. 取消只能作用于尚未提交的请求；取消后来源附魔的强度与累计转移次数复原，来源解锁。
12. 快照保留装备、附魔、锁定状态与未提交请求；恢复后未提交请求仍可提交或取消，已提交请求不得复活；空载荷或无法识别的载荷返回 ErrBadSnapshot。

硬约束：来源清除与目标写入必须同生共死，提交失败或取消都要把来源附魔完整回滚（并发/原子）；同一请求号只结算一次，同槽写入按请求顺序互斥（幂等/顺序）；附魔槽数、折算下限与累计转移次数都按配置封顶（上限/预算）；保留强度只由附魔阶、累计转移次数与配置参数决定（确定性）。

请交回一次成功转移的强度折算、一次目标冲突后的来源附魔清单，以及取消与提交失败两条回滚路径的状态对照。

## 运行方式

```bash
go test ./...
```
