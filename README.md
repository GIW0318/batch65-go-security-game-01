# batch65-go-game-dev-04

模块路径：`gsb/batch65-go-game-dev-04`
包名：`task`
实现文件：`dialogue_interrupt_arbiter.go`
用例目录：`tests/`

## 题面

剧情对话在插入事件时表现不稳定：打断发生在可打断的行中间，恢复后整行从头重播；同一帧里有两次打断，低优先级的那次反而先生效；不可打断的行收到挂起请求后，事件一直滞留在待处理序列里，下一行才突然生效；挂起次数用尽后对话状态卡在 suspended 无法结束。需要在模块 `gsb/batch65-go-game-dev-04` 的文件 `dialogue_interrupt_arbiter.go` 中，以包名 `task`、核心类型 `DialogueInterruptArbiter` 重做行推进、打断裁决与挂起续读。

公开接口：NewDialogueInterruptArbiter(cfg DialogueConfig) *DialogueInterruptArbiter；Config() DialogueConfig；Frame() int；SetFrame(frame int) error；Begin(lines []Line) error；Post(id string, priority int) error；Step() (StepResult, error)；Resume() error；Status() DialogueStatus；Stats() DialogueStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 开始对话要求没有任何进行中的会话，否则返回 ErrSessionActive；行列表为空或某一行文本为空返回 ErrInvalidLine。
2. 每帧推进一个行内游标单位；游标读完当前行后在本步内切换到下一行并把游标归零；最后一行读完即对话结束。
3. 打断事件只有两个级别：PrioritySuspend 与 PriorityEnd；编号为空或级别不在两者之内返回 ErrInvalidInterrupt。
4. 同一打断编号只生效一次，重复提交返回 ErrDuplicateInterrupt，且不影响当前会话。
5. 每步先推进游标，再裁决本帧到达的打断；同帧多个打断按级别从高到低、同级别按提交先后全序处理。
6. PrioritySuspend 只在当前行可打断时挂起：保存行号与行内游标，记录挂起结束帧为当前帧加 SuspendRetention，会话进入 suspended。
7. 当前行不可打断时，PrioritySuspend 直接丢弃，不挂起、不滞留到下一行，计入丢弃次数。
8. 挂起次数受 MaxSuspensions 限制；挂起次数已经用尽时再次命中挂起请求，会话按放弃结束并计入放弃次数。
9. PriorityEnd 无论当前行是否可打断都直接结束对话，正常结束计数加一；结束与放弃是两种不同的终态。
10. Resume 只在 suspended 状态可用，其他状态返回 ErrNotSuspended；恢复后从保存的行号与游标继续，下一步只前进一个单位，不重播已读部分，恢复动作本身不自动推进游标。
11. 挂起保存的游标必须与行号一起写入，二者要么同时生效要么都不生效；恢复成功后挂起记录清空，再次挂起重新保存。
12. 快照必须保留当前状态、行号、行内游标、挂起保存位置、已用挂起次数与已见过的打断编号；恢复后重复提交同一编号仍按重复处理，已经结束或放弃的会话不得被恢复成进行中。

硬约束：挂起写入与打断事件消费原子完成；同一打断编号幂等、同帧多打断按级别与提交序全序；挂起次数与挂起保留帧数按上限失败关闭；快照恢复后已读位置与已见编号必须延续。统计按开始、推进、结束、挂起、恢复、放弃与丢弃分别累加。

盲区提醒：同一帧到达的对话推进与打断事件先推进后裁决；挂起保留帧数耗尽后恢复按放弃处理；不可打断行内的高优先级事件只结束不挂起。

请交回可打断点挂起前后的游标、恢复后第一步的游标变化，以及不可打断行收到挂起请求后的会话状态。

## 运行方式

```bash
go test ./...
```
