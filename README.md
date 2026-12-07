# batch65-go-game-dev-12

模块路径：`gsb/batch65-go-game-dev-12`
包名：`task`
实现文件：`role_preference_broker.go`
用例目录：`tests/`

## 题面

开局位置裁决出现了三类错位：两名玩家同时把同一位置填成第一志愿，该位置只有一个名额，结果两人被塞进同一位置；一名第一志愿落空的玩家没有进入第二志愿，而是被直接拒在对局之外；还有一局在位置锁定后仍然接受了换位申请，导致加载时的位置表与裁决结果不一致。位置名额、志愿次序与锁定状态分散在多处判断里，任何一次失败都会留下半个位置表。需要在模块 gsb/batch65-go-game-dev-12 的文件 role_preference_broker.go 中实现包名 task、核心类型 RolePreferenceBroker 的位置裁决：位置登记、志愿申报、逐轮回填、补位池分配与开局锁定。

公开接口：NewRolePreferenceBroker(cfg BrokerConfig) *RolePreferenceBroker；Config() BrokerConfig；RegisterRole(roleID string, slots int) error；Role(roleID string) (Role, bool)；RegisterPlayer(p Player) error；Declare(playerID string, roles []string) error；Resolve() (Resolution, error)；Assignments() []Assignment；AssignmentOf(playerID string) (Assignment, bool)；OverflowPool() []string；RemainingSlots() map[string]int；ChangeRole(playerID, roleID string) error；Lock() error；Snapshot() ([]byte, error)；Restore(data []byte) error；Stats() BrokerStats。

需要落地的行为：
1. 位置标识非空、名额为正，否则返回 ErrInvalidRequest；重复登记返回 ErrRoleExists；查询未知位置返回 false。
2. 玩家标识非空、加入帧非负，否则返回 ErrInvalidRequest；重复登记返回 ErrPlayerExists。
3. 申报要求玩家已登记，否则返回 ErrPlayerNotFound；位置必须都已登记，否则返回 ErrRoleNotFound；同一玩家不得重复申报同一位置，志愿数不得超过 MaxPreferences（非正表示不限制），超出返回 ErrPreferenceLimit。
4. Resolve 在没有任何玩家时返回 ErrNoPlayers；存在未申报的玩家时返回 ErrNoDeclaration；已裁决过再次调用返回首次结果，不重复扣减名额。
5. 裁决按志愿轮次推进：每一轮按加入帧升序、加入帧相同按玩家标识升序处理，玩家在自己该轮志愿仍有名额时落位。
6. 同一位置名额满后，该玩家本轮落空并进入下一轮；第一志愿落空不影响其后续志愿，但后续志愿仍按加入帧排序，不按各人提交志愿的先后。
7. 全部志愿都落空的玩家进入补位池，补位池按加入帧与玩家标识排序；补位池最多容纳 OverflowCap 人（非正表示不限制），超出者直接记为未落位。
8. 补位池玩家按位置标识升序填充剩余名额；补位落位的玩家 Choice 为 -1、Overflow 为 true，且不占用其原志愿位置的名额。
9. 裁决结果的 Assignments 按加入帧与玩家标识升序返回；RemainingSlots 返回每个位置的剩余名额；OverflowPool 返回实际进入补位池的玩家。
10. ChangeRole 只能在裁决完成后、锁定之前调用；未知玩家返回 ErrPlayerNotFound，未落位玩家返回 ErrNotAssigned，目标位置不存在返回 ErrRoleNotFound，目标已满返回 ErrRoleFull，目标与当前相同视为成功。
11. 换位在同一临界区内同时释放旧位置名额并占用新位置名额，任一条件不满足则位置表保持原样；换位后 Choice 按目标位置是否在玩家志愿中取对应序号，否则取 -1。
12. Lock 要求已经完成裁决，否则返回 ErrNotResolved；锁定后再次锁定返回 ErrLocked，开局后任何换位请求都返回 ErrLocked；Stats 返回位置数、玩家数、已申报人数、裁决次数、锁定次数、补位人数、未落位人数与换位次数；Snapshot 与 Restore 必须保留位置占用、志愿、席位表、补位池与锁定状态。

硬约束：一次落位与名额扣减、一次换位的释放与占用都在同一临界区内完成，失败不改变位置表（并发/原子）；同一玩家同一位置只落位一次，重复裁决返回首次结果（幂等/顺序）；位置名额、志愿数上限与补位池上限都受约束，超出即失败关闭（上限/预算）；裁决只由加入帧、玩家标识与志愿轮次决定，同一输入在任何调用顺序下结果一致（确定性）。

请交回同志愿竞争一个名额时的落位与下一志愿结果、全部志愿落空后的补位去向，以及重复裁决前后的名额占用。

## 运行方式

```bash
go test ./...
```
