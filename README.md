# batch65-go-safety-auth-03

模块路径：`gsb/batch65-go-safety-auth-03`
包名：`task`
实现文件：`key_transparency_tree.go`
用例目录：`tests/`

## 题面

身份认证目录发布的根在两次快照之间出现了回退：一次是树尺寸从五片叶子降回三片，服务端仍然采用了较新的那个根；另一次是同一尺寸发布了两个不同的根，审计方只比对了根摘要，就把第二份当成替换后的新根。包含证明与一致性证明也没有被真正重算，路径短的证明被缺失节点补零后照样通过。需要在模块 gsb/batch65-go-safety-auth-03 的文件 key_transparency_tree.go 中实现包名 task、核心类型 KeyTransparencyTree 的透明目录：只追加叶节点、发布根、核验包含证明与一致性证明，并在发现分叉时冻结信任。

公开接口：NewKeyTransparencyTree(cfg TransparencyConfig) *KeyTransparencyTree；Config() TransparencyConfig；AppendBinding(b Binding) (int, error)；Size() int；RootAt(size int) (string, error)；Publish() (PublishedRoot, error)；InclusionProof(index int) (InclusionProof, error)；VerifyBinding(b Binding, proof InclusionProof, published PublishedRoot) error；ConsistencyProof(oldSize, newSize int) (ConsistencyProof, error)；TrustRoot(next PublishedRoot, proof ConsistencyProof) error；FindBinding(identity string) (Binding, bool)；Frozen() bool；ResetTrust() error；Stats() TreeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. AppendBinding 要求身份标识、密钥标识与公钥都非空，否则返回 ErrInvalidRequest；同一身份只能绑定一次，重复返回 ErrBindingExists；叶节点数量超过 MaxLeaves 返回 ErrLeafLimit。
2. 每次追加分配从 0 开始的叶索引，树尺寸随追加单调加一；追加失败不得改变尺寸或已发布内容。
3. RootAt 只接受 0 到当前尺寸之间的值，越界返回 ErrBadSize；尺寸为 0 时返回空根；根只由有序叶节点决定，相同顺序得到相同根，交换叶节点顺序必须改变根。
4. Publish 返回当前尺寸与根；发布的根与 RootAt(Size()) 必须一致。
5. InclusionProof 要求索引落在 [0, Size()) 内，越界返回 ErrOutOfRange；证明携带索引、尺寸与路径，路径长度必须与尺寸和索引匹配。
6. VerifyBinding 按叶内容重算叶摘要，沿证明路径重算到发布根；索引、尺寸或路径与发布根不一致时返回 ErrBadProof；绑定内容被替换后同一证明必须失败。
7. ConsistencyProof 要求 0 <= oldSize <= newSize <= Size()，否则返回 ErrBadSize；oldSize 等于 newSize 时返回空路径。
8. TrustRoot 首次调用直接建立信任根；之后只接受尺寸不小于已信任尺寸的根，尺寸回退返回 ErrSizeRollback 并进入分叉冻结。
9. 同一尺寸发布相同根视为重复确认，返回成功且不改变已信任尺寸与发布计数；同一尺寸发布不同根属于分叉，必须冻结。
10. 冻结后 AppendBinding、VerifyBinding、TrustRoot 与 InclusionProof 全部返回 ErrFrozen，直到 ResetTrust 显式清除已信任根与冻结标记。
11. FindBinding 按身份返回已追加的绑定与叶索引；Stats 报告叶节点数、发布次数、已信任尺寸、核验次数、拒绝次数与分叉次数。
12. Snapshot 必须保留叶节点顺序、已信任根与尺寸、冻结标记与计数；恢复后同一批叶节点得到相同根，Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，失败时现有树与信任状态保持不变。

硬约束：树尺寸只能增加，任何回退都按分叉处理并冻结，不能用旧根覆盖新根（并发/原子）；叶节点顺序、已信任根与尺寸、冻结标记必须随快照往返，恢复后同一批叶节点必须得到相同根（快照/恢复）；根与证明只由有序叶节点决定，任何调用顺序下同一输入都得到同一结果（确定性）；叶节点数量受 MaxLeaves 约束，证明路径不完整时失败关闭，不能补零（上限/预算）。

请交回同尺寸异根的冻结结论、叶索引越界时的证明判定，以及重置信任前后同一绑定核验结果。

## 运行方式

```bash
go test ./...
```
