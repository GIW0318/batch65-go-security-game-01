# batch65-go-game-dev-03

模块路径：`gsb/batch65-go-game-dev-03`
包名：`task`
实现文件：`mounted_ride_warden.go`
用例目录：`tests/`

## 题面

坐骑在一次战斗里连续出错：骑乘建立后移动仍然由骑手驱动，坐骑只是跟着走；骑手累计受击已经越过阈值却没有落骑，下一次受击才掉下来；落骑后坐骑没有回到跟随，冷却也没有按落骑那一帧开始；坐骑被击败后骑手仍保持骑乘状态并继续操控。需要在模块 `gsb/batch65-go-game-dev-03` 的文件 `mounted_ride_warden.go` 中，以包名 `task`、核心类型 `MountedRideWarden` 重建召唤、骑乘绑定与落骑处理。

公开接口：NewMountedRideWarden(cfg RideConfig) *MountedRideWarden；Config() RideConfig；Frame() int；SetFrame(frame int) error；Summon(riderID, mountID string) (Mount, error)；Ride(riderID, mountID string) (RideState, error)；ApplyHit(riderID string, damage int) (RideState, error)；DefeatMount(mountID string) (RideState, error)；Current(riderID string) (RideState, bool)；Stats() RideStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 召唤要求骑手标识与坐骑标识都非空，否则返回 ErrInvalidID；坐骑标识已经存在返回 ErrMountExists；单骑手同时存活的坐骑数达到 MaxMountsPerRider 返回 ErrRiderBudget，非正上限表示不限制。
2. 召唤成功的坐骑进入跟随态并记录召唤帧，归属该骑手；跟随态坐骑计入骑手的坐骑数；召唤后 Current 能查到该骑手的坐骑状态。
3. 骑乘要求坐骑处于跟随态，否则返回 ErrNotFollowing；坐骑已被其他骑手骑乘返回 ErrMountBusy；坐骑已溃散返回 ErrMountRouted。
4. 骑手已经骑乘另一只坐骑时请求换乘返回 ErrAlreadyRiding；对同一只坐骑重复请求骑乘返回首次结果，不重复计数、不重置受击累计。
5. 骑乘绑定与移动控制权转移必须同步完成：绑定成功后 Current 必须返回骑乘中的坐骑与骑手，坐骑状态为 ridden；骑手同时只能绑定一只坐骑。
6. 骑乘中受到的伤害按帧累加；累计值低于 DismountThreshold 时保持骑乘；达到或超过阈值时当帧落骑，坐骑回到跟随，骑手进入持续 FallStunFrames 帧的摔落硬直。
7. 落骑当帧开始再骑乘冷却，持续 RemountCooldown 帧；摔落硬直未结束时请求骑乘返回 ErrStunned；硬直已结束但冷却未结束时请求骑乘返回 ErrCooldown；两个判定都只比较当前帧与记录的结束帧。
8. 落骑后受击累计清零；再次成功骑乘同一只坐骑从零重新累计。
9. 坐骑在骑乘中被击败时强制骑手落骑、坐骑转为 routed 并计入已溃散；已有的受击累计与骑乘绑定一并清除。
10. 坐骑在跟随中被击败时只转为 routed，不触发摔落硬直；此后对它请求骑乘返回 ErrMountRouted。
11. Advance 与 SetFrame 都只允许向前推进帧号，向后返回 ErrFrameBackwards；推进帧号本身不会提前解除硬直或冷却。
12. 快照必须保留坐骑状态、骑手绑定、受击累计、硬直结束帧与冷却结束帧；恢复后仍按原结束帧判断，不得把硬直或冷却清零。

硬约束：骑乘绑定与移动控制权转移原子完成；同一骑手同一坐骑的重复骑乘幂等、同一骑手只绑定一只坐骑；坐骑数、落骑阈值、硬直帧与冷却帧都按配置上限失败关闭；快照恢复后硬直与冷却不得被提前解除。统计按召唤、骑乘、落骑与溃散分别累加。

盲区提醒：骑乘中坐骑被击败与骑手受击同帧时先结算坐骑溃散；摔落硬直期间再次请求骑乘被拒绝且不消耗冷却；跟随态坐骑被地形卡住不自动传送。

请交回受击累计低于阈值与达到阈值时的骑乘状态、坐骑被击败后的骑手状态，以及冷却未结束时再次骑乘的返回值。

## 运行方式

```bash
go test ./...
```
