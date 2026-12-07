# batch65-go-safety-vuln-10

模块路径：`gsb/batch65-go-safety-vuln-10`
包名：`task`
实现文件：`go_import_meta_guard.go`
用例目录：`tests/`

## 题面

模块路径取回后的校验连续放行了两类错误声明：一个声明的前缀比被请求路径多出半段，仍被当成同一模块；另一个声明的代码库根落在完全不同的主机上，取回环节却照常接受，给路径劫持攻击留下入口。还有声明把取回协议写成明文协议，缓存也没有按声明内容换代，旧结论一直复用到新声明上。范围是 gsb/batch65-go-safety-vuln-10 的 go_import_meta_guard.go，包名 task，核心类型 GoImportMetaGuard，负责登记元信息声明、校验前缀与代码库根、绑定主机、登记重定向并按声明摘要换代。

公开接口：NewGoImportMetaGuard(cfg MetaGuardConfig) *GoImportMetaGuard；Config() MetaGuardConfig；MetaDigest(meta ImportMeta) string；RedirectTag(path, redirect string) string；Register(requestPath string, meta ImportMeta) (MetaDecision, error)；Resolve(requestPath string) (MetaDecision, error)；Lookup(requestPath string) (MetaDecision, bool)；Remove(requestPath string) error；Paths() []string；Stats() MetaGuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 被请求路径必须以主机名开头、斜杠分段且没有空段，否则返回 ErrInvalidRequest；主机取第一段；带协议前缀、首尾斜杠或连续斜杠一律按无效请求拒绝。
2. 声明的模块路径前缀必须与被请求路径逐段匹配：相等，或前缀加一段斜杠后是被请求路径的开头；仅字符串前缀相同不算匹配，返回 ErrPrefixMismatch。
3. 取回协议只接受 https 与 ssh；声明为明文协议或其他未知协议返回 ErrUnsafeProtocol，且该路径此前的结论一并作废。
4. 声明必须给出至少一个代码库根，根为主机加路径；根的路径部分必须是模块路径去掉主机后各段的祖先或相等，否则返回 ErrRootNotAncestor；多条根按声明顺序取第一条满足者。
5. 所采用根的主机必须与请求主机一致；不一致时必须登记重定向，且标识必须等于按模块路径与重定向目标重算的值，否则返回 ErrHostMismatch。
6. 每次成功登记生成一条决定，包含采用的代码库根、协议、代际与重定向次数；同一路径重复登记相同声明返回同一决定与代际，不重复计数。
7. 声明内容摘要变化才算新代际，代际从 1 开始逐次加一；单路径代际数达到 MaxGenerations 后继续变更返回 ErrGenerationBudget。
8. 缓存路径数受 MaxPaths 限制，新增路径超过上限返回 ErrMetaBudget，已有路径不受影响；重定向路径总数受 MaxRedirects 限制，超出返回 ErrRedirectBudget，取值为 0 时不允许任何重定向。
9. 任一校验失败都拒绝该路径且不回退到其他来源，此前的缓存结论同时作废；之后的解析返回 ErrUnknownPath，不会返回旧声明。
10. 同一声明无论登记多少次，都必须得到同一个代码库根、协议与拒绝原因；决定中的摘要按声明全部字段计算。
11. 代际、决定与拒绝计数随快照往返；恢复后再次登记同一声明必须沿用原代际，不得从 1 重新开始；恢复失败返回 ErrBadSnapshot，现有内容保持不变。
12. 主机根路径作为被请求路径时，只有完全相等的声明前缀才算匹配；声明前缀更长或更短都按不匹配处理；声明多个代码库根时只有被采用的那条参与主机绑定判定；协议安全但证书主机与代码库根主机不一致时，按主机不符拒绝。

硬约束：同一声明在任何登记顺序下都得到同一个代码库根、协议与拒绝原因（确定性）；前缀校验、主机绑定与缓存写入在同一临界区提交，并发登记同一路径不得出现两条代际（原子性）；缓存路径数、重定向路径总数与单路径代际数都必须封顶，达到上限即失败关闭（上限）。

请交回前缀段边界与主机绑定的拒绝结论、重定向标识的校验结果，以及同一路径连续换声明时的代际序列。

## 运行方式

```bash
go test ./...
```
