# batch65-go-safety-auth-01

模块路径：`gsb/batch65-go-safety-auth-01`
包名：`task`
实现文件：`saml_reference_index.go`
用例目录：`tests/`

## 题面

断言文档在换发时出现了矛盾结果：同一标识出现了两次，认证侧只取第一次出现的元素就放行；签名覆盖的是外层报文，下游却把报文里的断言当成已签内容；有些签名引用写成相对形式或干脆为空，解析器直接回退到文档根，未被签的断言也被采信。需要在模块 gsb/batch65-go-safety-auth-01 的文件 saml_reference_index.go 中实现包名 task、核心类型 SamlReferenceIndex 的签名引用索引：把文档解析成按标识索引的候选表，从签名引用反查唯一被签元素，只允许采信待处理断言。

公开接口：NewSamlReferenceIndex(cfg SamlReferenceConfig) *SamlReferenceIndex；Config() SamlReferenceConfig；StartDocument(docID string) error；AddElement(elem Element) error；SealDocument() (RefStats, error)；ElementByID(id string) (Element, bool)；ResolveReference(ref string) (Element, error)；ValidateConsumable(assertionID, ref, digest string) (Element, error)；Consume(assertionID, ref, digest string) (Consumption, error)；IsConsumed(assertionID string) bool；Stats() RefStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. StartDocument 要求文档标识非空，空值返回 ErrInvalidRequest；已有打开的文档时再次开启返回 ErrDocumentOpen；密封后可以开启下一份文档，新文档不继承上一份的元素、核销记录与重复计数。
2. AddElement 只在存在打开的文档时可用，否则返回 ErrNoDocument；元素标识、路径与角色都必须非空，角色只能是 response、assertion 或 extension，否则返回 ErrInvalidRequest；元素数量超过 MaxElements 时返回 ErrElementLimit。
3. SealDocument 要求存在打开的文档；没有任何元素时返回 ErrInvalidRequest 并丢弃该文档；密封成功返回当前文档数与元素数，文档数只按密封成功的文档累计。
4. 同一标识在文档内只能出现一次；密封阶段发现重复时必须整份拒绝并返回 ErrDuplicateID，不能保留其中任何一个作为可解析元素。
5. ElementByID 只返回标识唯一的元素；标识不存在或曾重复出现时都返回不存在，不能把第一次出现的元素交出去。
6. ResolveReference 接受 "#id" 与裸 "id" 两种写法；空串、"#"、纯空白以及相对写法都属于无效引用，返回 ErrInvalidReference；解析不到时返回 ErrUnknownReference，两种失败不得混用。
7. 签名引用指向的元素必须带被签标记；未标记为被签的目标返回 ErrReferenceNotSigned，不能因为同一路径上另有已签元素就放行。
8. 被引用的元素必须就是本次要采信的断言；引用落到外层报文、包装元素或另一条断言时返回 ErrReferenceNotAssertion 或 ErrAssertionMismatch，并且不得产生核销记录。
9. ValidateConsumable 在确认引用、被签标记与断言标识后，按索引中的路径重新取出元素并核对调用方给出的摘要；摘要为空或与索引记录不一致时返回 ErrDigestMismatch，不得使用临时副本。
10. Consume 在通过全部校验后才写入一条核销记录，序号从 1 开始递增；同一条断言第二次提交返回 ErrAlreadyConsumed，且不新增或改写记录。
11. 任何被拒绝的校验都不得留下核销记录；失败解析与失败校验都计入拒绝次数，Stats 分别报告密封文档数、当前元素数、重复标识数、成功解析次数、核销条数与拒绝次数。
12. Snapshot 必须保留当前文档、元素顺序与路径、重复计数、核销记录与全部累计计数；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，失败时现有索引与记录保持不变。

硬约束：同一断言被并发提交时只能产生一条核销记录，其余调用必须得到同一拒绝结果（并发/原子）；元素顺序、重复计数、核销记录与计数必须随快照往返，恢复后已采信的断言不得重新可采信（快照/恢复）；同一引用、同一路径与同一摘要只能得到同一个判定，调用顺序不影响结论（确定性）；单份文档的元素数受 MaxElements 约束，超出即失败关闭（上限/预算）。

请交回同一标识重复出现时的密封结论、签名覆盖外层报文时的核销条数，以及恢复前后同一断言的采信结果。

## 运行方式

```bash
go test ./...
```
