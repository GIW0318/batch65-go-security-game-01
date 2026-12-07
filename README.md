# batch65-go-safety-sys-07

模块路径：`gsb/batch65-go-safety-sys-07`
包名：`task`
实现文件：`fs_error_degrade_guard.go`
用例目录：`tests/`

## 题面

一次元数据写入故障之后，挂载点的错误计数停在阈值之下，写入却继续成功，脏页被部分写出，下游读到了半页数据；另一个挂载点在错误停止后自行恢复了写入，没有任何显式动作。需要在模块 `gsb/batch65-go-safety-sys-07` 的文件 `fs_error_degrade_guard.go` 中实现包名 `task`、核心类型 `FsErrorDegradeGuard` 的挂载点错误只读守卫，负责挂载点登记、按类别累计错误、只读切换、脏页提交边界、写入令牌与显式恢复，所有拒绝都以导出错误值表达。

公开接口：NewFsErrorDegradeGuard(cfg FsErrorConfig) *FsErrorDegradeGuard；Config() FsErrorConfig；Mount(mountID string) error；AdvanceTick(mountID string) (int, error)；RecordError(mountID, category string) (ErrorCounters, error)；OpenWrite(mountID string) (WriteToken, error)；Write(token WriteToken, length int) error；ChangeMetadata(mountID, kind string) error；StageDirty(mountID, pageID string) (int, error)；Commit(mountID string) (int, error)；RequestRecovery(mountID string, cred RecoveryCredential) error；State(mountID string) (MountStatus, bool)；Counters(mountID string) (ErrorCounters, bool)；Stats() FsErrorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 挂载点标识必须非空；重复登记返回 ErrMountExists，未登记返回 ErrMountNotFound；登记数量受 MaxMounts 封顶，超限返回 ErrMountLimit，非正表示不限。
2. 错误按类别分别计数，同一类别在同一个窗口内累计，不同类别不得相加；类别为空返回 ErrInvalidRequest。
3. AdvanceTick 每推进一格返回当前窗口内的位置；达到 WindowTicks 时开启新窗口并把各类别窗口计数清零，累计总数只增不减。
4. 单类别单窗口计数受 MaxErrorsPerWindow 封顶，超过上限的错误只计入丢弃数，不得把该类别推过阈值。
5. 任一类别窗口计数达到 ErrorThreshold 时，整个挂载点在同一临界区内切为只读并把代际加一；此后 Write 与 ChangeMetadata 返回 ErrReadOnly，不再累计错误。
6. 切换只读时，已登记但未提交的脏页全部丢弃，不得写出任何部分页；已提交页数与丢弃页数分别累计，提交一次只把当时已登记的整页计入已提交。
7. 脏页登记受 MaxDirtyPages 封顶，超限返回 ErrDirtyBudget；只读期间登记脏页返回 ErrReadOnly。
8. 只读态单向：推进窗口、继续累计错误或提交都不会自动回到活动态，只有 RequestRecovery 能解除。
9. 恢复请求必须携带非空签发者与代际并通过权限校验，代际不低于当前挂载点代际才接受；低于当前或缺少凭据返回 ErrRecoveryDenied 并保持只读；恢复成功后代际再加一、错误计数清零、写入恢复。
10. 活动态调用恢复请求返回 ErrNotReadOnly，且不改变代际与计数；只读切换时此前已打开的写入令牌立即失效，恢复后不会自动复活，必须重新获取。
11. 快照必须保存每个挂载点的只读标志、代际、窗口位置、分类计数、待提交与已提交页数；恢复后只读挂载点仍拒绝写入，代际不得回退，之后的恢复请求必须使用不低于恢复后代际的凭据。
12. Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有挂载点内容保持不变；Config 返回构造时的上限。

硬约束：错误累计、只读切换与写入拒绝必须在同一临界区生效，并发写入不得绕过只读判定；只读标志、代际与计数必须随快照往返且代际不得回退；挂载点个数、窗口长度、每窗口计数与脏页数量都必须封顶。

请交回只读切换前后的错误计数与代际、未提交脏页的截断结果，以及恢复请求被接受或拒绝时挂载点所处的状态。

## 运行方式

```bash
go test ./...
```
