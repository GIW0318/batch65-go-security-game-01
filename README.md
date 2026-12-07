# batch65-go-safety-auth-08

模块路径：`gsb/batch65-go-safety-auth-08`
包名：`task`
实现文件：`attribute_predicate_dag.go`
用例目录：`tests/`

## 题面

属性谓词的最小披露没有做到。一个只需要证明结论成立的请求，被签发的材料里却带着全部属性承诺；同一个谓词有两条推导路径时，系统固定走先登记的那条，哪怕要用更多属性；推导图里出现互相推导的环，签发流程也没有拒绝，而是随手挑了一条简单路径。范围是模块 gsb/batch65-go-safety-auth-08 的文件 attribute_predicate_dag.go，包名 task，核心类型 AttributePredicateDag，负责登记属性与谓词、登记推导规则、检测环、求最小覆盖集、签发证明以及快照恢复。

公开接口：NewAttributePredicateDag(cfg PredicateConfig) *AttributePredicateDag；Config() PredicateConfig；AddAttribute(name, value string) error；AddPredicate(name string) error；AddRule(predicate string, sources []string) error；Validate() error；Coverage(predicates []string) (PredicateCoverage, error)；Issue(predicates []string) (PredicateProof, error)；GraphGeneration() int；Stats() PredicateStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 属性与谓词共用命名空间；名称或属性值非空，否则返回 ErrInvalidRequest；名字重复或跨类登记返回 ErrNodeExists。
2. 属性数受 MaxAttributes 限制，谓词数受 MaxPredicates 限制，超限分别返回 ErrAttributeBudget 与 ErrPredicateBudget，且不落库；非正上限表示不限制。
3. AddRule 的目标必须是已登记谓词，来源列表不得为空，每个来源必须是已登记属性或已登记谓词；目标缺失返回 ErrPredicateNotFound，来源缺失返回 ErrNodeNotFound。
4. 同一谓词重复登记同一来源集合按成功处理，不重复计数、不推进图代际；新的来源集合推进图代际，来源顺序不影响两条规则是否相同。
5. Validate 对推导图做环检测，存在环返回 ErrDerivationCycle；环可以由谓词之间的相互推导形成。
6. Issue 与 Coverage 要求请求列表非空，请求中的谓词必须已登记，否则返回 ErrPredicateNotFound；整次请求不签发部分证明。
7. 已登记但没有任何规则的谓词返回 ErrNoDerivation；推导图中存在环时整次请求返回 ErrDerivationCycle，不得改选一条简单路径。
8. 每个被请求的谓词在它的多条规则中选属性数最少的一条；属性数相同时按规则登记顺序取最早的一条。
9. 谓词已经能由更少的属性直接推出时，不得把更长规则上的属性一并放进覆盖集。
10. 覆盖集是所有被请求谓词所选规则的属性并集，按属性名排序；承诺逐项给出属性名与值的摘要，原始值不得出现在证明的任何字段里。
11. 请求里出现重复谓词时只计一次，覆盖集与承诺不得因此扩大；证明记录按请求首次出现的顺序排列。
12. 快照必须保留属性名与原始值、谓词、规则及其登记顺序、图代际与计数；恢复后规则顺序不变，最小覆盖与环检测结论不变，新登记从恢复后的代际继续递增；空载荷或无法识别的载荷返回 ErrSnapshotInvalid 且现有状态不变。

硬约束：同一请求的并发签发必须得到同一覆盖集与同一承诺顺序，成功计数恰好等于并发调用次数，失败的请求不得留下部分证明或改动图；属性、谓词、规则及其登记顺序必须随快照往返，恢复后不得重排；最小覆盖与承诺顺序只由登记顺序和属性名决定，同一图状态在任何调用顺序下结论一致。

请交回最小覆盖集与承诺清单、缺属性与带环时的拒绝结果，以及恢复前后的覆盖对照。

## 运行方式

```bash
go test ./...
```
