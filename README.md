# batch65-go-safety-sys-11

模块路径：`gsb/batch65-go-safety-sys-11`
包名：`task`
实现文件：`entropy_readiness_gate.go`
用例目录：`tests/`

## 题面

系统启动后随机源只上报了一次事件，读取却在信用不足时返回了数据；额度耗尽后再次读取仍然成功；从持久化状态恢复后，之前已经就绪的随机源直接继续供数，没有重新收集；随机源信用没有按来源隔离，额度扣减也没有审计记录。需要在模块 `gsb/batch65-go-safety-sys-11` 的文件 `entropy_readiness_gate.go` 中实现包名 `task`、核心类型 `EntropyReadinessGate` 的随机源就绪门限，负责来源去重、信用累计、额度播种、读取扣减、启动标识检测与恢复重置，所有拒绝都以导出错误值表达。

公开接口：NewEntropyReadinessGate(cfg EntropyConfig) *EntropyReadinessGate；Config() EntropyConfig；Contribute(sourceID string, credit int) (EntropyStatus, error)；ReadBlocking(n int) (EntropyReadResult, error)；ReadNonBlocking(n int) (EntropyReadResult, error)；ObserveBoot(bootID string) (bool, error)；Status() EntropyStatus；Ready() bool；Quota() int；Stats() EntropyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 来源标识必须非空，单次贡献信用必须为正，否则返回 ErrInvalidRequest；单个来源每轮计入的信用受 MaxSourceCredit 封顶。
2. 同一收集轮内同一来源只计一次，重复贡献视为成功但不增加信用与来源计数；就绪后、进入下一轮之前的贡献不改变当前信用与额度。
3. 信用只增不减，累计到 ReadyThreshold 之前状态为收集中，Ready 为假；此时读取不得返回任何字节。
4. 信用达到门限时建立就绪标志并播种额度，额度取累计信用与 MaxSeededBytes 的较小值；随后累计信用清零、来源集合清空并记录一次播种，以便下一轮重新收集。
5. 就绪后读取按请求长度扣减额度并返回对应长度字节；单次请求长度受 MaxReadLen 封顶，超过返回 ErrReadTooLarge 且不扣减。
6. 请求长度超过剩余额度时只授予剩余额度，额度归零并转入额度耗尽；已耗尽时再读返回 ErrQuotaExhausted，不返回字节。
7. 额度耗尽后新一轮贡献重新累计信用，达到门限后再次播种并恢复读取；在此期间就绪标志保持为真，只有恢复事件能清除。
8. 就绪标志一旦建立，只允许由启动标识变化或快照恢复清除；其他任何动作都不得把 Ready 置回假。
9. ObserveBoot 收到与当前不同的启动标识时立即清除就绪标志、作废额度并清空本轮信用，返回变化标记；标识相同则返回未变化且不重置。
10. 快照恢复一律按恢复事件处理：即使启动标识未变化、甚至快照内容与当前状态相同，只要执行恢复就必须清除就绪标志与额度；恢复后未重新播种的读取返回未就绪。
11. 快照保存启动标识、累计信用、播种次数与读取字节数；恢复后这些累计值保留，但就绪标志、额度与收集轮次一律重置；Restore 拒绝坏载荷返回 ErrBadSnapshot 且现有状态不变。
12. Config 返回构造时的门限、单源上限、额度上限与读取长度上限。

硬约束：信用在就绪前只增不减且来源每轮只计一次；恢复事件必须清除就绪标志并作废额度；单源信用、播种额度与单次读取长度都必须封顶；并发读取必须原子扣减同一份额度，总额度不得被多扣或透支。

请交回就绪前非阻塞读取的返回与信用变化、额度耗尽后的读取结论，以及快照恢复后未重新播种时的就绪状态。

## 运行方式

```bash
go test ./...
```
