# batch65-go-game-dev-18

模块路径：`gsb/batch65-go-game-dev-18`
包名：`task`
实现文件：`haul_worker_loop.go`
用例目录：`tests/`

## 题面

采集队伍在往返途中出现资源错账：单位在资源点采满后仍继续采集，返程携带量超过编队上限；交付点被占用时单位直接把携带物丢弃，或者绕回去重复采集；单位被击倒后掉落的部分被记到交付归属方，凭空多出一份资源。需要在模块 gsb/batch65-go-game-dev-18 的文件 haul_worker_loop.go 中，以包名 task 实现核心类型 HaulWorkerLoop，管理采集单位、携带清单与交付点。

公开接口：NewHaulWorkerLoop(cfg HaulConfig) *HaulWorkerLoop；Config() HaulConfig；AddUnit(unitID string) error；AddDeposit(depositID string, amount int) error；AddDeliveryPoint(pointID, ownerID string, slots int) error；Assign(unitID, depositID, pointID string) error；Step() ([]HaulEvent, error)；Unit(unitID string) (UnitState, bool)；Deposit(depositID string) (DepositState, bool)；DeliveryPoint(pointID string) (DeliveryPointState, bool)；Delivered(ownerID string) int；KnockDown(unitID string) (DropRecord, error)；Respawn(unitID string) error；Stats() HaulStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 单位、资源点与交付点的标识为空，或资源量、交付位非正时返回 ErrInvalidRequest；配置中的往返帧数、每帧采集量与携带上限非正时返回 ErrInvalidConfig。
2. 重复登记同一单位、资源点或交付点分别返回 ErrUnitExists、ErrDepositExists 与 ErrDeliveryPointExists；交付点必须记录归属方。
3. 只有待命单位可以接受派遣，未知单位返回 ErrUnitNotFound，未知资源点返回 ErrDepositNotFound，未知交付点返回 ErrDeliveryPointNotFound；已在派遣中的单位再次指派返回 ErrUnitBusy。
4. 派遣后单位进入前往阶段，按配置的往返帧数逐帧推进；抵达资源点后若仍有剩余量则进入采集，否则回到待命；阶段取值为 idle、outbound、harvesting、inbound、waiting、downed。
5. 采集每帧最多取配置的每帧采集量与携带上限剩余空间中的较小值，资源点剩余量同步扣减；携带量达到上限立即转入返程。
6. 返程同样按配置帧数推进，抵达交付点后把携带量按交付点归属方入账并清空携带，这两件事必须在同一帧完成，不允许先入账后清空或重复入账。
7. 每个交付点每帧只有固定数量的活跃交付位；同帧抵达的多个单位按单位标识全序占用，超出的单位按顺序进入等待位，等待位满则留在原地等待下一帧，不清空携带。
8. 等待中的单位在下一帧优先于新抵达单位占用交付位，交付后释放等待位；等待期间不重新采集，也不改变采集目标。
9. 资源点在中途枯竭时，单位按已经采集到的数量立即返程，不把剩余量补足，也不空手返程。
10. 单位被击倒时按配置比例掉落携带量，掉落部分不写入任何归属方；单位进入被击倒阶段，返程中断；只有被击倒的单位可以重生，重生后回到待命且携带为零，重复重生返回 ErrUnitNotDowned。
11. 一帧内的全部迁移必须按单位标识与到达帧确定顺序，同一输入序列在任何运行中得到相同的事件序列与相同的归属方总量。
12. 快照必须保存帧号、配置、单位阶段与携带、采集目标、资源点剩余量、交付点等待位与各归属方累计量；恢复后从原帧继续推进，等待位与携带不得重置。Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有状态保持不变。

硬约束：交付入账与携带清空必须在同一步完成，击倒掉落与阶段切换也必须在同一步完成（原子性）；同一次采集记录只交付一次，多个单位同帧交付按单位标识全序处理（幂等/顺序）；携带上限、每帧采集量、往返帧数与等待位数量都必须有界，越界时失败关闭（上限/预算）；同一帧序下的阶段迁移与归属方累计必须确定（确定性/帧序）。

请交回一次完整往返的事件序列、交付点等待位的占用结论，以及被击倒时的掉落记录。

## 运行方式

```bash
go test ./...
```
