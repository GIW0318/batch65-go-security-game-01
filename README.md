# batch65-go-safety-other-03

模块路径：`gsb/batch65-go-safety-other-03`
包名：`task`
实现文件：`row_policy_evaluator.go`
用例目录：`tests/`

## 题面

行级可见集合在两次查询之间发生了不该有的变化：调用方的权限只命中受限策略时返回了全量行；谓词引用了已被删除的列，查询却跳过该策略继续返回部分结果；策略代际切换的同一瞬间，一次查询混用了新旧两代策略。结果是越权可见与漏判同时存在。范围是 gsb/batch65-go-safety-other-03 的 row_policy_evaluator.go，包名 task，核心类型 RowPolicyEvaluator，负责登记表结构、编译行级策略、按角色收集策略、求值宽松与受限谓词并按代际快照发布。

公开接口：NewRowPolicyEvaluator(cfg PolicyConfig) *RowPolicyEvaluator；Config() PolicyConfig；CreateTable(table string, columns []ColumnDef) error；ReplaceTable(table string, columns []ColumnDef) error；AddPolicy(policy RowPolicy) error；RemovePolicy(policyID string) error；Commit() (int, error)；Evaluate(table string, roles []string, rows []Row) (EvalResult, error)；Policies(table string) []RowPolicy；Stats() PolicyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 表名与列名必须非空，列类型只接受 int 与 string，列名不得重复，表名重复返回 ErrTableExists；非法输入返回 ErrInvalidRequest。
2. 策略必须引用已登记的表，表不存在返回 ErrTableNotFound；策略标识重复返回 ErrPolicyExists；策略标识为空返回 ErrInvalidRequest。
3. 每条策略标记为宽松或受限，标记集合必须恰好一个元素；没有标记或出现未知标记返回 ErrPolicyMode；同一策略同时标记为宽松与受限按注册失败处理。
4. 每表策略数受 MaxPoliciesPerTable 限制，超出返回 ErrPolicyBudget；每策略角色数受 MaxRolesPerPolicy 限制，超出返回 ErrRoleBudget；谓词深度受 MaxPredicateDepth 限制，超出返回 ErrPredicateDepth。
5. 谓词深度按叶子为 1 计算，All 与 Any 子句的深度等于一加子谓词最大深度；叶子必须给出列名、算子与比较值。
6. 登记与删除只改写草稿，Commit 生成新代际并整体替换策略集；未提交前查询看不到草稿，未提交过任何代际时查询返回 ErrNotCommitted。
7. 求值先收集调用方角色命中的全部策略；一条策略都没命中即按默认拒绝返回空集、Denied 为真且不返回错误。
8. 宽松策略的谓词取并集，受限策略的谓词取交集，可见行集合等于宽松并集再与受限交集求交；只有受限策略命中、没有宽松策略命中时返回空集而不是全量；受限策略交集为空时可见行集合为空集。
9. 谓词按列类型求值：int 列只接受整数比较，string 列只接受等值、不等与集合成员；算子未知返回 ErrPredicateOp，类型不匹配返回 ErrPredicateType。
10. 谓词引用不存在的列或类型不匹配时整条策略求值失败，整次查询返回 ErrPredicateColumn 或 ErrPredicateType，不得跳过该策略继续返回部分结果。
11. 单次查询只使用一个已提交代际，求值期间发生的 Commit 只影响之后的查询；可见行按行标识排序，同一角色集合与同一代际必须得到相同结果。
12. 谓词引用的列在代际替换后被删除时，本次查询按列不存在求值失败，不得回退到旧代际的列定义；快照保留表结构、策略、代际与求值计数，恢复后代际必须从原值继续，恢复失败返回 ErrBadSnapshot，现有内容不变。

硬约束：同一角色集合与同一策略代际必须得到相同的可见行集合与顺序（确定性）；策略代际切换与单次查询求值绑定同一快照，不得混用两代策略（原子性）；每表策略数、谓词深度与角色匹配数都必须封顶，达到上限即失败关闭（上限）。

请交回受限策略单独命中时的可见集、缺失列导致的拒绝结果，以及同一代际下重复求值的可见行顺序。

## 运行方式

```bash
go test ./...
```
