# batch65-go-safety-sys-12

模块路径：`gsb/batch65-go-safety-sys-12`
包名：`task`
实现文件：`setns_admission_guard.go`
用例目录：`tests/`

## 题面

销毁回收后旧句柄仍被用于加入，新进程看到已回收的视图；声明类型与实际类型不一致时照样切换成功；多线程进程加入后各线程视图不同。范围是模块 `gsb/batch65-go-safety-sys-12` 的文件 `setns_admission_guard.go`，包名 `task`，核心类型 `SetnsAdmissionGuard`，负责命名空间登记、句柄签发、代际核对、管理权限裁决、单线程隔离视图切换与销毁回收。

公开接口：NewSetnsAdmissionGuard(cfg SetnsConfig) *SetnsAdmissionGuard；Config() SetnsConfig；CreateNamespace(nsID, kind, owner string) (NamespaceInfo, error)；Namespace(nsID string) (NamespaceInfo, bool)；OpenHandle(nsID string) (NamespaceHandle, error)；Handle(handleID string) (NamespaceHandle, bool)；SetCaller(callerID string)；AddManager(userNSID, callerID string) error；SetThreads(n int) error；Join(handleID, claimKind string) (AdmissionResult, error)；Release(handleID string) error；DestroyNamespace(nsID string) error；Collect(nsID string) error；View() ViewState；Stats() SetnsStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造后即存在初始用户命名空间 root，属主为空、代际为 1，视图为 root 第 1 代，调用方为空，线程数按 1 计；销毁 root 返回 ErrInvalidRequest。
2. 标识与类型必须合法，类型只接受 user、mount、net、pid、ipc、uts；标识为空或类型未知返回 ErrInvalidRequest，标识重复返回 ErrNamespaceExists。
3. 除 root 外必须声明一个存在、活动且类型为 user 的属主，缺失返回 ErrOwnerRequired，不存在或非用户命名空间返回 ErrOwnerUnknown；属主链从 root 起算，深度超过 MaxOwnerDepth 返回 ErrDepthBudget 且不登记。
4. OpenHandle 只对活动命名空间签发句柄，标识按 handle-1 递增，代际取当前代际；未知返回 ErrNamespaceUnknown，已销毁返回 ErrNamespaceDestroyed，未失效句柄数达到 MaxHandles 返回 ErrHandleBudget。
5. Join 裁决顺序固定：调用方为空返回 ErrInvalidRequest；句柄未知返回 ErrHandleUnknown；句柄失效返回 ErrHandleStale；线程数不为 1 返回 ErrMultiThreaded；声明类型不同返回 ErrKindMismatch；代际不同返回 ErrStaleGeneration；无管理授权返回 ErrNoGrant；目标在授权点及其后代之外返回 ErrOwnerBranch；引用数达到 MaxRefsPerNamespace 返回 ErrRefBudget。
6. 授权点：目标是用户命名空间时取它自己，否则取它的属主用户命名空间；调用方只有在授权点等于获权命名空间或在其后代时方可加入，祖先与旁支一律返回 ErrOwnerBranch。
7. 加入成功时，代际核对、授权裁决、引用增加与视图切换在同一临界区完成；视图整体替换为目标命名空间的标识、类型与代际，句柄转为已加入并保留首次结果，加入与切换计数各加一。
8. 同一句柄重复加入返回首次结果且 First 为 false，不再切换、不再增加引用与成功计数；即使进程已变为多线程也照常返回首次结果。
9. 多线程判定只在准入时执行；线程数不为 1 时任何句柄都不能加入，任何线程视图都不变；线程数小于 1 返回 ErrInvalidRequest，调回 1 后可加入。
10. Release 关闭有效或已加入的句柄，已加入的同时减少引用数，视图不变；重复释放返回 ErrHandleStale，未知句柄返回 ErrHandleUnknown。
11. DestroyNamespace 要求活动、不是 root、引用数为 0 且无活动子命名空间，否则返回 ErrNamespaceBusy；成功后状态转销毁、代际加一、全部句柄失效；Collect 只接受销毁态，否则返回 ErrNamespaceNotDestroyed 或 ErrNamespaceUnknown；销毁后同一标识可重建，代际从 1 重新计数，旧句柄仍失效，不得因代际相同复活。
12. Stats 返回命名空间数、未失效句柄数、加入数、拒绝数、切换数与授权条目数；Snapshot 保留命名空间、句柄、授权、视图与全部计数；Restore 对空载荷、无法识别或版本不符的载荷返回 ErrBadSnapshot 且状态不变；恢复后再次加入仍返回首次结果，销毁态与失效句柄不得复活。

硬约束：代际核对、授权裁决、引用计数与视图切换必须原子完成，同一句柄的并发加入只产生一次切换并返回同一首次结果（原子/幂等）；销毁、回收与重建之间保持单向失效，旧句柄不得因代际回绕复活（顺序）；属主链深度、每命名空间引用数与未失效句柄数按上限失败关闭（上限）；任一拒绝都计入拒绝数且不改变视图。

请交回句柄代际核对与授权裁决的拒绝明细、并发加入的首次结果计数，以及快照恢复后的视图与失效句柄清单。

## 运行方式

```bash
go test ./...
```
