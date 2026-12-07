# batch65-go-safety-sys-10

模块路径：`gsb/batch65-go-safety-sys-10`
包名：`task`
实现文件：`inode_recycle_fence.go`
用例目录：`tests/`

## 题面

索引节点链接数归零后，节点号立刻被分配给新文件，仍持有旧句柄的读取方读到了另一个文件的内容；回收后的节点内容被清零，已打开句柄读到空内容；节点号重复分配时代际没有变化，旧句柄仍能写入新节点；待回收节点重新建立链接时，链接数与状态没有回退，节点再也回不到活动态；旧句柄越过隔离边界写入新节点，回收记录也没有留下审计信息。需要在模块 `gsb/batch65-go-safety-sys-10` 的文件 `inode_recycle_fence.go` 中实现包名 `task`、核心类型 `InodeRecycleFence` 的索引节点回收围栏，负责链接计数、打开引用钉住、代际推进、空闲节点号集合与内容保全，所有拒绝都以导出错误值表达。

公开接口：NewInodeRecycleFence(cfg InodeConfig) *InodeRecycleFence；Config() InodeConfig；Allocate(content string) (InodeHandle, error)；Open(handle InodeHandle) (Inode, error)；Close(handle InodeHandle) error；Read(handle InodeHandle) (string, error)；Write(handle InodeHandle, content string) error；Link(handle InodeHandle) (int, error)；Unlink(handle InodeHandle) (int, error)；Reclaim(number int) (bool, error)；Lookup(number int) (Inode, bool)；FreeNumbers() []int；Stats() InodeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 节点内容必须非空；Allocate 分配最小可用节点号，首次分配代际为一、链接数为一、状态活动；节点总数受 MaxInodes 封顶，超限返回 ErrNumberExhausted。
2. 句柄由节点号与代际组成；代际与当前节点不一致一律返回 ErrStaleHandle，不得读写、打开或链接。
3. Open 增加打开引用数并受 MaxOpenRefs 封顶，超限返回 ErrOpenRefLimit；Close 减少引用数，引用数为零时再关闭返回 ErrInvalidHandle。
4. Unlink 每次把链接数减一，减到零时节点转为待回收；打开引用非零时节点号不得复用，后续分配必须跳过该号。
5. 待回收节点仍可由有效句柄读写，内容不得清零；回收后再访问原句柄返回 ErrInodeRecycled。
6. Reclaim 只接受待回收且打开引用为零的节点；活动节点返回 ErrInvalidState，仍有打开引用返回 ErrInodeInUse；回收成功的节点号进入空闲集合，代际保留。
7. 再次分配同一节点号时，代际必须加一，不得复用旧代际；分配后旧句柄仍然存在，但访问一律拒绝。
8. 待回收节点在回收前通过有效句柄重新链接时，链接数从零回到一，状态回到活动，代际保持不变；回收后重新链接返回 ErrInodeRecycled。
9. 空闲集合规模受 MaxFreeNumbers 封顶；回收时集合已满，节点仍转为已回收，但号码不进入空闲集合并计入保留数。
10. 每个节点号的代际只增不减并受 MaxGeneration 封顶；达到上限后该号不再分配，也不回绕到一。
11. 快照必须保存节点记录、状态、链接数、打开引用数、空闲集合、代际记录与保留数；恢复后再次回收并分配同一号时，代际从快照值继续递增。
12. Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有节点保持不变；Config 返回构造时的上限。

硬约束：同一节点号的代际只增不减且不回绕；链接数归零、打开引用判定与进入待回收必须在同一临界区生效；空闲集合规模、单节点打开引用数与节点总数都必须封顶；快照往返后已经回收的号码不得以旧代际重新出现。

请交回链接数归零但仍有打开引用时的节点状态与空闲集合内容、旧代际句柄被拒绝的判定结果，以及回收再分配后的代际值。

## 运行方式

```bash
go test ./...
```
