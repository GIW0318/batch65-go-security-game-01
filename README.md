# batch65-go-safety-net-05

模块路径：`gsb/batch65-go-safety-net-05`
包名：`task`
实现文件：`fragment_id_space.go`
用例目录：`tests/`

## 题面

出站分片在同一个源目地址与协议组合里回绕后，仍然把尚未到期的标识再次分配出去，导致接收端把新旧分片拼在一起；四个组合共用一张全局标识表，又让本来可以并行发送的两个流互相误拒；标识空间耗尽时实现直接把游标绕回零并覆盖旧项。这类标识复用会形成分片重叠攻击面，需要在分配阶段做防护。需要在模块 `gsb/batch65-go-safety-net-05` 的文件 `fragment_id_space.go` 中实现包名 `task`、核心类型 `FragmentIdSpace` 的分片标识空间：每个四元组独立维护游标与未到期标识表，分配时跳过已占用标识，登记到期步，耗尽时拒绝分片而不是回绕覆盖。

公开接口：NewFragmentIdSpace(cfg FragmentConfig) *FragmentIdSpace；Config() FragmentConfig；Advance(steps int) error；Step() int；Allocate(key FragmentKey) (FragmentLease, error)；Lookup(key FragmentKey, id uint32) (FragmentLease, bool)；Occupied(key FragmentKey) int；KeyStats(key FragmentKey) (KeyStats, bool)；Keys() []FragmentKey；Stats() FragmentStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 源地址与目标地址都必须非空，否则 Allocate 返回 ErrInvalidFragmentKey；失败不得建立四元组状态或占用标识。
2. 标识空间大小与保留步数在构造时归一：非正空间按 65536、非正保留步数按 30 处理，Config 返回生效值。
3. 每个四元组从零号标识开始，依次向后取第一个未占用标识；取到后游标移到下一个候选，跨过空间末尾时回到零并记录一次回绕。
4. 租约记录四元组、标识、分配步与到期步；到期步等于分配步加保留步数，同一标识在到期步之前不得再次分配。
5. 未到期标识占满整个空间时 Allocate 返回 ErrIdSpaceExhausted；失败不得移动游标、不得覆盖任何未到期租约、不得改变其到期步。
6. 只有逻辑步达到或超过到期步才释放标识；Advance 推进逻辑步并按到期步清理，游标推进本身不得提前释放。
7. Lookup 对不存在或已到期的标识返回 false；Occupied 返回该四元组当前未到期租约数。
8. 不同四元组各自使用独立空间，同一个标识可以同时出现在两个四元组中，不得因为另一四元组已占用而误拒。
9. 回绕计数用无符号方式递增，回绕到零后继续按到期步判断占用，不得把计数归零当作全部租约过期。
10. 同一四元组并发分配同一个候选标识只能有一次成功，另一次必须顺延到下一个候选，不得两枚租约拿到同一标识。
11. 空间重新可用后，下一次分配从当前游标继续取第一个未占用标识，已经到期的租约不得被 Lookup 看到。
12. 快照必须保留逻辑步、每个四元组的游标、回绕计数、未到期租约与统计；恢复后下一次分配必须从原游标继续，到期步按原值判定。Restore 拒绝空载荷或无法识别的载荷并保持现有内容；Stats 返回四元组数、当前占用数、累计分配数、到期释放数与耗尽拒绝数；Advance 拒绝负步数。

硬约束：同一四元组内一个标识在到期前只能有一份租约，重复分配必须顺延或拒绝（幂等/原子）；空间耗尽必须失败关闭，不得回绕覆盖未到期标识（上限/预算）；游标、回绕计数与到期步必须随快照往返，恢复后不得提前释放或错判过期（快照/恢复）。

请交回空间耗尽前后的租约集合、到期步前后的 Lookup 结论，以及恢复后第一次分配的标识。

## 运行方式

```bash
go test ./...
```
