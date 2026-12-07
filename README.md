# batch65-go-safety-auth-13

模块路径：`gsb/batch65-go-safety-auth-13`
包名：`task`
实现文件：`jose_critical_policy.go`
用例目录：`tests/`

## 题面

某些受保护头把本端并不理解的扩展列进关键列表，验签仍然通过；同一参数名重复出现时后值覆盖了前值；调用方在确认阶段少报一个关键项，整份头还是被放行。这类问题让关键声明失去约束力。这些头一旦进入下游处理，关键项是否真正生效无从追溯。需要在 `gsb/batch65-go-safety-auth-13` 的 `jose_critical_policy.go` 中实现包名 `task`、核心类型 `JoseCriticalPolicy` 的受保护头策略。模块只处理受保护头的结构与扩展约束，不实现密码算法，也不做真实签名验证。每次拒绝都留下可审计的判定结果。

公开接口：NewJoseCriticalPolicy(cfg JoseConfig) *JoseCriticalPolicy；Config() JoseConfig；SetImplemented(exts []string) error；Implemented() []string；ParseHeader(raw []byte) (ProtectedHeader, error)；Evaluate(h ProtectedHeader) (PolicyDecision, error)；ConfirmApplied(h ProtectedHeader, applied []string) error；Validate(raw []byte, applied []string) (PolicyDecision, error)；Stats() PolicyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 受保护头必须是单个 JSON 对象；空载荷、非对象、尾部多余内容或超过长度上限都整份拒绝，分别返回 ErrBadHeader 或 ErrHeaderBudget。
2. 同一头参数名出现两次即拒绝，返回 ErrDuplicateParam，不得按后值覆盖前值。
3. 关键列表必须是字符串数组，元素非空且互不重复，否则返回 ErrBadCritical；缺少关键参数或关键列表为空数组都表示没有关键项。
4. 本端用 SetImplemented 声明已实现扩展；空白项或重复项返回 ErrInvalidRequest；Implemented 按名称升序返回；空列表表示清空已实现集合。
5. 解析成功后保留全部参数、关键列表与原始字节，关键参数本身不进入忽略列表，解析计数递增。
6. 评估时关键列表中的每一项都必须已实现且对应头里存在的参数，缺一返回 ErrCriticalUnsupported。
7. 非关键且本端不认识的参数按忽略处理，按名称升序写入判定结果；不得因为存在未知非关键参数而拒绝。
8. 编码标志为假时必须列入关键列表，否则整份拒绝；编码标志为真不受此限。
9. 评估通过的头部进入待确认状态；确认时必须逐个列出真正参与处理的扩展，任一关键项不在列表内返回 ErrCriticalUnused；待确认标记按头部内容区分，不同头部之间互不影响。
10. 确认失败会作废本次待确认状态；未先评估直接确认一律返回 ErrCriticalUnused，不得凭参数表放行。
11. 完整校验把解析、评估与确认串成一次调用，任一步失败都整份拒绝；解析成功计一次解析，完全接受计一次接受，每次拒绝计一次拒绝，关键项未参与处理另计一次未使用，待确认数量反映当前标记。
12. 快照保留已实现集合、配置与计数；恢复拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，且现有内容不变；未确认的判定不随快照恢复。

硬约束：同一头部在并发解析、评估与确认之间必须保持各自的待确认标记，不得互相串用；关键列表、已实现集合与忽略结果必须确定有序；头部长度上限必须失败关闭。

请交回重复参数与非法关键列表的拒绝结论、关键项未参与处理时的确认结果，以及快照恢复后已实现集合是否一致。

## 运行方式

```bash
go test ./...
```
