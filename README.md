# batch65-go-game-dev-02

模块路径：`gsb/batch65-go-game-dev-02`
包名：`task`
实现文件：`melee_hitbox_segmenter.go`
用例目录：`tests/`

## 题面

近战挥击上线后连续出现命中异常：一次挥击的两个激活段都对同一名目标结算了伤害；两段之间的间隙里明明没有判定，却仍然扣血；收招阶段的强制打断会把已经结算的伤害回滚；挥击结束后立刻再次出手被拒绝，但状态里看不出当前处在哪个阶段。需要在模块 `gsb/batch65-go-game-dev-02` 的文件 `melee_hitbox_segmenter.go` 中，以包名 `task`、核心类型 `MeleeHitboxSegmenter` 重做挥击的段判定、命中去重与收招控制。

公开接口：NewMeleeHitboxSegmenter(cfg MeleeConfig) *MeleeHitboxSegmenter；Config() MeleeConfig；Frame() int；SetFrame(frame int) error；StartSwing(segments []Segment) (int, error)；Query(frame int, targets []Target, radius, damage int) ([]HitEvent, error)；Interrupt() (SwingState, error)；State() SwingState；Stats() MeleeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 一次挥击由若干激活段组成，段以相对挥击起始帧的偏移给出；段必须非空、结束大于开始、按开始升序且前后不重叠（前一段结束不得晚于后一段开始），否则返回 ErrInvalidSegments。
2. 激活段数量超过 MaxSegments 返回 ErrTooManySegments；单段长度超过 MaxSegmentFrames 返回 ErrSegmentTooLong；非正上限表示不限制，段间允许留出间隙。
3. 同一段内对判定框内目标各命中一次；已命中的目标在同一段内重复查询不再产生命中，也不重复累加伤害。
4. 段间间隙提交查询不产生命中，且不清除已经记录的命中结果；进入下一段后，尚未在本段命中的目标可以再次被命中。
5. 每次命中结算伤害与写入本段命中记录必须同时完成；命中的目标按距离升序、距离相同按标识升序结算，保证同一帧结果确定。
6. 单次挥击同时命中的目标总数受 MaxTargetsPerSwing 限制，超出上限的目标按上述顺序跳过且不报错；非正上限表示不限制。
7. 最后一段结束后进入收招，收招持续 RecoveryFrames 帧；收招结束前再次请求挥击返回 ErrSwingBusy 且不改变当前挥击。
8. State 必须给出阶段：第一段开始前为 pending，段内为 active 并给出段序号，段间为 gap，最后一段结束到收招结束为 recovery，收招结束后为 idle 且不再处于激活状态。
9. 收招结束的那一帧允许开始新的挥击，新挥击的段与命中记录从零开始，编号递增。
10. 强制打断可以从任意激活段或间隙发起，整次挥击立即终止且不进入后续段；已结算的命中与伤害不回滚。
11. 没有活动挥击时查询或发起打断都返回 ErrNoSwing；打断后再次查询同样返回 ErrNoSwing；Query 帧号只能前进，落后于当前帧返回 ErrFrameBackwards。
12. 快照必须保留挥击编号、起始帧、段的相对区间、当前帧、每段已命中目标集合与收招结束帧；恢复后同一目标在同一段内仍不得二次命中。

硬约束：命中结算与命中集合写入原子完成；同段同目标幂等、同帧多目标按距离与标识全序；段数、单段帧长与同时受击目标数按上限失败关闭；挥击编号与段相位在快照往返后必须延续。统计按挥击、命中、伤害与打断分别累加。

盲区提醒：段间间隙内进入判定框的目标在下一段可以命中；收招被强制打断时已结算命中不回滚；同一段内目标离开又进入不产生第二次命中。

请交回同一目标在两个激活段的命中次数、间隙帧的查询结果，以及收招未结束时再次出手的返回值。

## 运行方式

```bash
go test ./...
```
