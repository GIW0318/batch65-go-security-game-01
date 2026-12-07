# batch65-go-safety-sys-09

模块路径：`gsb/batch65-go-safety-sys-09`
包名：`task`
实现文件：`coredump_pipe_filter.go`
用例目录：`tests/`

## 题面

核心转储管道过滤器在 suid 程序上给出相反的准入结果：suid_dumpable 置零后元数据仍被写进管道，置一时写入型过滤器又绕过只读限制；RLIMIT_CORE 为零的进程照常占用预算。过滤器扩大位图被静默接受，同一进程的两个并发转储同时取得票据，超限拒绝还缺少稳定原因。

需要在模块 gsb/batch65-go-safety-sys-09 的文件 coredump_pipe_filter.go 中实现包名 task、核心类型 CoredumpPipeFilter 的核心转储准入与管道过滤：按 RLIMIT_CORE、dumpable、suid_dumpable 与 coredump_filter 位图判定，允许时分配转储票据并原子预留进程与全局预算。

公开接口：NewCoredumpPipeFilter(cfg DumpConfig) (*CoredumpPipeFilter, error)；Config() DumpConfig；SetSuidDumpable(mode int) error；SuidDumpable() int；RegisterProcess(pid int, opts ProcessOptions) error；SetProcessDumpable(pid int, dumpable bool) error；SetCoreLimit(pid int, bytes int64) error；SetFilterMask(pid int, mask uint64) error；FilterMask(pid int) (uint64, error)；ProcessState(pid int) (ProcessState, error)；Admit(req DumpRequest) (Admission, error)；BeginDump(req DumpRequest) (Ticket, error)；FinishDump(ticketID int, success bool) error；ActiveTicket(pid int) (Ticket, bool)；Stats() DumpStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置校验：SuidDumpable 只接受 0、1、2，MaxDumpBytes、ProcessBudget 与 GlobalBudget 必须为正，MaxProcesses 取 1 至 64；越界返回 ErrInvalidConfig，构造函数报错且不建立状态。
2. 进程登记：pid 为正、名称非空、CoreLimit 非负，否则返回 ErrInvalidRequest；重复 pid 返回 ErrProcessExists，达到 MaxProcesses 返回 ErrProcessLimit；新进程已用与预留预算均为零，位图取登记值，失败不改变既有进程。
3. 准入配置：SetSuidDumpable 只接受 0、1、2，非法值返回 ErrInvalidConfig 并保持原值；SetProcessDumpable、SetCoreLimit 与 SetFilterMask 对未知 pid 返回 ErrUnknownProcess，非法参数返回 ErrInvalidRequest，成功时只改目标进程，不影响预算、票据与统计。
4. suid 规则：可执行文件带 suid 位时，suid_dumpable 为 0 一律以 ErrSuidDumpForbidden 拒绝；为 1 只放行 Writable 为假的只读过滤，写入型请求返回 ErrSuidReadOnly；为 2 时按其余规则放行；非 suid 进程不受影响。
5. 判定次序：未知 pid 返回 ErrUnknownProcess，已有在途票据返回 ErrDumpInProgress，随后依次检查字节为正、可转储、suid 规则、RLIMIT_CORE 为零、位图扩张、有效位图为零、单次上限、进程与全局预算；同一状态得到同一错误与原因。
6. 核心上限：RLIMIT_CORE 为零直接返回 ErrCoreLimitZero，且优先于位图全零的 ErrFilterEmpty；上限为正时实际字节取请求字节与该上限的较小值，票据记录截断后的字节数。
7. 过滤器收缩：请求位图必须是进程位图的子集，新增任何位返回 ErrFilterExpansion，进程位图与预算不变；子集通过后有效位图等于请求位图，零位返回 ErrFilterEmpty；Admit 只做纯判定，不预留预算也不改统计。
8. 字节上限：截断后的实际字节超过 MaxDumpBytes 返回 ErrDumpTooLarge；请求字节为零或负返回 ErrInvalidSize；任何拒绝都不得扣减进程或全局预算，也不得生成票据。
9. 预算预留：BeginDump 判定通过后从进程与全局预算同时预留实际字节，任一侧不足分别返回 ErrProcessBudget 或 ErrGlobalBudget 且两侧都不扣；FinishDump 成功时转为已用并累加完成数，失败时全额退回并累加中止数。
10. 并发原子：同一进程同时只允许一张在途票据，第二个 BeginDump 直接返回 ErrDumpInProgress 而不排队；判定、余额检查、预留与在途标记在同一临界区完成，多协程同时申请恰好一个成功。
11. 快照恢复：存在在途票据时 Snapshot 返回 ErrDumpInProgress；快照按 pid 升序保存准入配置、suid 模式、进程位图与已用预算、全局已用、统计与下一票据号；Restore 对空载荷、损坏载荷或版本不符返回 ErrBadSnapshot 且状态不变，成功后逐项还原并递增票据号。

硬约束：（并发/原子）判定、预算预留与在途标记处于同一临界区，FinishDump 的提交与回退一次性完成；（快照/恢复）准入配置、suid 模式、进程过滤器、已用与预留预算、统计与票据号往返一致；（上限/预算）单次字节、进程预算与全局预算同时封顶，拒绝路径不消耗预算；（确定性/顺序）同一状态给出同一拒绝原因，快照按 pid 升序编码，不依赖 map 遍历顺序。

请交回 suid_dumpable 为零时被拒转储后的预算余额、过滤器扩张后的进程位图，以及并发两次申请只产生一张票据的结论。

## 运行方式

```bash
go test ./...
```
