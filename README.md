# batch65-go-safety-net-09

模块路径：`gsb/batch65-go-safety-net-09`
包名：`task`
实现文件：`split_dns_route.go`
用例目录：`tests/`

## 题面

隧道内的名称解析在启用分流后出现了两类泄漏：命中绕过的查询仍然带着隧道内标识发给了隧道内解析器；精确名规则与后缀规则同时命中时，结果取决于规则登记顺序，同一域名在不同进程里得到不同去向。另一些查询在归一化前后被当成两个名字，绕过后缀规则落到了默认路径；默认去向没有显式配置时，系统又把它当成绕过处理。分流的去向、具体度与隧道标识没有留下可核对的判定记录。需要在模块 `gsb/batch65-go-safety-net-09` 的文件 `split_dns_route.go` 中实现包名 `task`、核心类型 `SplitDnsRoute` 的解析分流：登记精确名与后缀规则、按具体度匹配、校验绕过查询不得携带隧道内标识。

公开接口：NewSplitDnsRoute(cfg RouteConfig) *SplitDnsRoute；Config() RouteConfig；SetDefaultDestination(dest string) error；AddRule(rule RouteRule) error；RemoveRule(ruleID string) error；Rule(ruleID string) (RouteRule, bool)；Rules() []RouteRule；Match(name string) (MatchResult, error)；Resolve(query Query) (Decision, error)；Stats() RouteStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 规则标识与域名都必须非空，去向只能是隧道或绕过，后缀规则的域名不得以点开头；不合法返回 ErrInvalidRule 且不写入规则。
2. 同一规则标识重复登记返回 ErrRuleExists；规则数量受 MaxRules 限制，超限返回 ErrRuleBudget；移除未知规则返回 ErrRuleNotFound；非正上限表示不限制。
3. 规则上的优先级只用于展示排序，不参与命中判定；Rules 返回的列表按规则标识升序排列，内容为副本。
4. 匹配顺序是先精确名、后最长后缀：先在所有精确名规则中找相同域名，没有精确命中时再找段数最多的后缀规则。
5. 精确名命中时直接采用，后缀规则段更多也不得覆盖；后缀规则命中该后缀本身及其以点分隔的子域。
6. 两条规则同时命中且具体度相同时必须拒绝匹配并返回 ErrAmbiguousMatch，不得按登记顺序或优先级任选一条；精确名与后缀规则同时命中不算冲突。
7. 查询标识与查询名都必须非空，否则返回 ErrInvalidQuery；匹配结果必须回填归一化名与具体度，未命中时具体度为零。
8. 未命中规则时按默认去向前往；构造时默认去向为空按隧道处理，SetDefaultDestination 只接受隧道或绕过，其他值返回 ErrInvalidConfig。
9. 命中隧道规则的查询只能使用隧道内解析器地址；命中绕过规则的查询不得携带隧道内标识，也不得使用隧道内解析器地址，违反时返回 ErrTunnelLeak 并且不产生判定。
10. 成功判定必须记录查询标识、归一化名、去向、命中规则与解析器地址；被拒绝的泄漏不计入成功查询数。
11. 查询名大小写不同但归一后相同必须命中同一规则；后缀规则不得匹配到同名但非子域的域名；默认去向缺失时必须按走隧道处理，不得默认绕过。
12. 快照必须保留全部规则、默认去向与统计；恢复后的匹配结果必须与原状态一致，已删除的规则不得复活；空载荷或无法识别的快照返回 ErrBadSnapshot 且现有规则不变。

硬约束：匹配必须先精确名后最长后缀，具体度相同只能拒绝，不得依赖登记顺序或优先级（确定性/顺序）；绕过查询与隧道内标识、隧道内解析器地址必须互斥，发现即失败关闭（失败关闭）；并发查询必须共享同一份规则集并各自得到一致判定（并发/原子）；规则、默认去向与统计必须随快照往返（快照/恢复）。

请交回精确名与后缀规则同时命中时的选中规则、绕过查询携带隧道内标识时的拒绝结论，以及并发查询下同一域名的判定一致性。

## 运行方式

```bash
go test ./...
```
