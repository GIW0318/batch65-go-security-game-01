# batch65-go-safety-sys-13

模块路径：`gsb/batch65-go-safety-sys-13`
包名：`task`
实现文件：`audit_arg_filter_compiler.go`
用例目录：`tests/`

## 题面

一次系统调用事件同时满足一条从不审计规则和一条总是审计规则时，结果却随规则登记顺序变化；审计记录里缺失的参数被当成零值参与比较，导致本应命中的规则没有命中；规则集替换到一半时，正在进行的匹配读到了新旧混合的规则。范围是模块 `gsb/batch65-go-safety-sys-13` 的文件 `audit_arg_filter_compiler.go`，包名 `task`，核心类型 `AuditArgFilterCompiler`，负责审计策略的规则编译、规则集代际替换、字段比较与动作裁决。

公开接口：NewAuditArgFilterCompiler(cfg AuditConfig) *AuditArgFilterCompiler；Config() AuditConfig；LoadRule(rule AuditRule) error；ReplaceRules(rules []AuditRule) (int, error)；RemoveRule(ruleID string) error；Clear() error；Match(event AuditEvent) (MatchResult, error)；Generation() int；RuleSet() RuleSetInfo；Rules() []AuditRule；Explain(ruleID string) (AuditRule, bool)；Stats() AuditStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 规则标识、动作、体系结构与系统调用号必须合法：动作只接受 never、always、conditional，体系结构只接受 x86_64 与 arm64，系统调用号不得为负，任一不合格返回 ErrInvalidRule。
2. 每条规则的字段比较数不得超过 MaxFieldsPerRule，字段名不得为空，算子只接受 eq、mask、ne；同一规则内同名字段重复返回 ErrInvalidRule。
3. 规则标识重复返回 ErrRuleExists；已加载规则数达到 MaxRules 返回 ErrRuleBudget；被拒绝的加载不改变代际与现有规则。
4. 每次成功加载、删除或清空都发布一个新代际，代际从 0 开始每次加一；Rules 按标识升序返回副本，Explain 只在规则存在时返回。
5. ReplaceRules 先整体编译再一步替换：任一规则不合格时返回对应错误，代际与现有规则集完全不变；全部合格时整组替换并只增加一个代际，返回新代际。
6. 事件体系结构只接受 x86_64 与 arm64，系统调用号不得为负，否则返回 ErrInvalidEvent；事件参数个数超过 MaxFieldsPerMatch 返回 ErrFieldBudget。
7. 匹配只考虑体系结构与系统调用号都相同的规则；规则要求的字段在事件参数中不存在时，该规则不命中，缺失字段记入结果并按升序去重。
8. 字段比较按算子执行：eq 要求相等，mask 要求按位包含，ne 要求不等；只有全部字段比较都成立，规则才命中。
9. 多条规则命中时按动作优先级裁决：从不审计高于总是审计，总是审计高于按条件审计；同一优先级取规则标识字典序最小者，结果与登记顺序无关。
10. 没有任何规则命中时 Matched 为 false，动作与规则标识为空，缺失字段为空；每次匹配都报告所使用的规则集代际，成功与未命中分别计数。
11. 一次匹配只使用一个规则集快照，规则集替换与快照绑定一步完成；匹配期间发生的替换不得让同一次匹配看到新旧混合的内容。
12. Snapshot 保留规则、代际与全部计数；Restore 拒绝空载荷、无法识别或版本不符的载荷并保持现有状态，恢复后下一次发布从保留的代际继续加一。

硬约束：规则集替换、代际递增与匹配快照绑定必须原子完成，并发匹配只能看到替换前或替换后的完整规则集（原子）；同一事件在相同规则集下的裁决只由动作优先级与规则标识决定，与登记顺序无关（确定性）；规则数、每规则字段数与单次匹配字段数都按上限失败关闭（上限）。拒绝不得留下半个规则集或跳号代际。

请交回规则集代际切换前后的命中结论、缺失字段汇总，以及并发匹配观察到的代际分布。

## 运行方式

```bash
go test ./...
```
