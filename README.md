# batch65-go-safety-sys-05

模块路径：`gsb/batch65-go-safety-sys-05`
包名：`task`
实现文件：`no_new_privs_warden.go`
用例目录：`tests/`

## 题面

标志置位后仍能被执行路径清掉，目标文件带置位标记时进程映像被替换，解释器执行后标志丢失，恢复快照后又能清除标志。范围是模块 `gsb/batch65-go-safety-sys-05` 的文件 `no_new_privs_warden.go`，包名 `task`，核心类型 `NoNewPrivsWarden`，负责不可逆标志继承、进程隔离与执行裁决。

公开接口：NewNoNewPrivsWarden(cfg WardenConfig) *NoNewPrivsWarden；Config() WardenConfig；CreateRoot(processID, image string) (ProcessState, error)；Spawn(parentID, childID string) (ProcessState, error)；Process(processID string) (ProcessState, bool)；SetNoNewPrivs(processID string) (ProcessState, error)；ClearNoNewPrivs(processID string) error；RegisterFile(profile FileProfile) error；File(path string) (FileProfile, bool)；Exec(req ExecRequest) (ExecDecision, error)；ExecScript(processID, interpreterPath, scriptPath string) (ExecDecision, error)；Stats() WardenStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateRoot 要求进程标识与初始映像非空，为空返回 ErrInvalidRequest，重复返回 ErrProcessExists，进程数超过 MaxProcesses 返回 ErrProcessBudget；新进程标志为未设置，代际从 1 开始，Process 对未知进程返回 false。
2. Spawn 要求父进程存在、子标识非空且未占用；父进程未知返回 ErrProcessNotFound，子标识重复返回 ErrProcessExists；子进程按快照继承父进程的标志与当前映像并记录父进程标识，父进程不受子进程后续操作影响。
3. SetNoNewPrivs 把标志由未设置置为已设置并返回新状态；重复置位视为成功且不改变状态；未知进程返回 ErrProcessNotFound。
4. ClearNoNewPrivs 在任何状态下都返回 ErrImmutableFlag 且标志保持不变；快照恢复后同样不可清除。
5. RegisterFile 要求路径非空、能力项为非空白字符串，不符合返回 ErrInvalidRequest，重复路径返回 ErrFileExists；File 对未知路径返回 false。
6. 在进程与文件均已登记的前提下，标志未设置时 Exec 一律允许，即使目标文件带置位标记、文件能力或安全模块转换；允许后进程映像替换为目标路径，标志保持未设置。
7. 标志已设置时 Exec 先核对目标文件；文件带置位标记、文件能力集合非空或安全模块转换会导致权限增益，任一项命中即返回 ErrExecDenied，进程映像保持原值，Decision 的 Image 为裁决后的映像，NoNewPrivs 为本次裁决时标志的取值。
8. 标志已设置且目标文件三项都不导致增益时允许执行，映像替换为目标路径，标志仍为已设置，Generation 递增。
9. Exec 要求进程存在（否则 ErrProcessNotFound），路径为空返回 ErrInvalidRequest，路径未登记返回 ErrFileNotRegistered；被拒绝或失败的执行不改变映像、不增加成功计数。
10. ExecScript 先按同一裁决核对解释器文件，再以解释器作为新映像；解释器与脚本都必须已登记，解释器允许后标志继续保持已设置，脚本文件只提供参数内容，不单独替换映像。
11. Stats 返回进程数、已置位进程数、执行次数、拒绝次数与已登记文件数；快照保留全部进程状态、文件画像、计数与代际。
12. 快照恢复后已置位标志、映像与计数都保持原值，后续派生与执行仍按已置位处理；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

需要给出确定结论的边界：解释器脚本自身带置位标记时只在解释器文件层裁决，脚本标记不单独构成拒绝；安全模块转换结果为无变化但文件能力非空时仍按权限增益拒绝；标志置位后以目录作为执行入口时因未登记文件而失败关闭。

硬约束：标志只允许从零到一，任何清除请求都失败，恢复后也不得回到未设置（不可逆）；裁决与进程映像替换在同一临界区完成，拒绝时不得留下部分替换（原子性）；标志随派生与执行继承，快照往返后继续保留，子进程置位不影响父进程（快照/恢复）。

交回标志置位前后同一文件的可执行结论、被拒执行的映像值，以及快照恢复后再次清除的结果。

## 运行方式

```bash
go test ./...
```
