# batch65-go-safety-sys-03

模块路径：`gsb/batch65-go-safety-sys-03`
包名：`task`
实现文件：`lazy_unmount_warden.go`
用例目录：`tests/`

## 题面

挂载点在分离后仍能被查到，重新挂到同一路径的新挂载复用了旧对象标识，已打开的文件在分离后读写失败，重复请求又生成了第二条分离记录。范围是模块 `gsb/batch65-go-safety-sys-03` 的文件 `lazy_unmount_warden.go`，包名 `task`，核心类型 `LazyUnmountWarden`，负责挂载视图分离、底层对象引用保留与命名空间隔离下的遮盖视图。

公开接口：NewLazyUnmountWarden(cfg LazyConfig) *LazyUnmountWarden；Config() LazyConfig；Mount(path, deviceID string) (MountInfo, error)；MountAt(path string) (MountInfo, bool)；SetParentWritable(path string, writable bool) error；Lock(path string) error；Unlock(path string) error；LazyUnmount(path string) (UnmountRecord, error)；Open(path, handleID string) (ObjectInfo, error)；Write(handleID string, bytes int) (int, error)；Close(handleID string) error；EnterDir(path, processID string) error；LeaveDir(processID string) error；ObjectInfo(objectID string) (ObjectInfo, bool)；Records() []UnmountRecord；Sweep() int；Stats() LazyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Mount 要求路径与设备标识非空，同一路径已有可见挂载返回 ErrMountExists；每次挂载得到独立对象标识与按路径递增的代际。
2. SetParentWritable 登记父目录写权限，路径为空返回 ErrInvalidRequest；未登记写权限的路径视为不可写。
3. Lock 与 Unlock 只作用于当前可见挂载，未知路径返回 ErrMountNotFound；锁定不改变对象引用，也不改写分离记录。
4. LazyUnmount 先核对父目录写权限与锁定标记：不可写返回 ErrParentDenied，锁定返回 ErrMountLocked，两种情况视图与记录都不变。
5. 核对通过后在同一临界区把挂载点从可见视图移除并写入分离记录，RecordID 从 1 递增；对象引用与已打开句柄都不因分离改变。
6. 分离记录数达到 MaxDetachRecords 后新的分离返回 ErrRecordBudget，视图保持可见；非正上限表示不限制。
7. 同一路径重复延迟卸载返回首次记录，RecordID 与对象标识不变，记录数不增加；从未挂载的路径返回 ErrMountNotFound。
8. Open 只为当前可见挂载创建句柄，未知路径返回 ErrMountNotFound，重复句柄返回 ErrHandleExists，路径或句柄为空返回 ErrInvalidRequest；每个对象的活动引用数达到 MaxRefsPerObject 后返回 ErrRefBudget。
9. 已打开句柄与工作目录继续引用分离前的对象，Write 与 ObjectInfo 在分离后仍然成功；Write 返回累计字节数并体现在 ObjectInfo.Size，句柄与工作目录各占一个引用。
10. 引用归零且对象已分离时进入待释放态，Sweep 回收全部待释放对象并返回数量；回收后的对象保留标识但不再接受写请求。
11. EnterDir 要求路径可见且进程标识非空，进程标识为空返回 ErrInvalidRequest，同一进程重复进入返回 ErrWorkdirExists；LeaveDir 对未知进程返回 ErrWorkdirNotFound。
12. 快照保留可见挂载、代际、对象引用、句柄、工作目录、分离记录与回收标记；恢复后引用计数和记录编号继续有效，Stats 的 Mounts、Detached、Pending、Reclaimed、Records、Handles、Workdirs 表示当前占用且与恢复前一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

需要给出确定结论的边界：分离后在同一路径挂载同一设备时，新挂载使用新对象标识，旧对象标识只属于仍被引用的旧对象；锁定标记在权限核对通过之后才置上时，以分离提交时刻的标记为准；引用归零时仍有未落盘数据，由最后一个引用方在关闭前负责。

硬约束：视图分离与分离记录写入必须在同一临界区完成，观察者要么看到旧挂载要么看到已分离（原子性）；同一挂载点的重复延迟卸载返回首次结果且不重复分离、不重复计数（幂等）；每个命名空间的分离记录数与单对象引用数都按配置封顶，达到上限必须失败关闭（上限/预算）。

交回分离前后同一路径的可见挂载、旧对象引用变化，以及重复请求的记录编号。

## 运行方式

```bash
go test ./...
```
