# batch65-go-safety-auth-09

模块路径：`gsb/batch65-go-safety-auth-09`
包名：`task`
实现文件：`redirect_address_registry.go`
用例目录：`tests/`

## 题面

回调地址的逐字登记没有落实。调用方登记的地址是某个主机的具体路径，授权请求却用一个子域通过了校验；同一个授权码在换取时被另一个地址使用了一次，系统只拒绝了这一次，却没有让码失效，之后换一个地址又拿到了凭证；调用方整体替换地址后，旧代际签发的码仍然可以换取。范围是模块 gsb/batch65-go-safety-auth-09 的文件 redirect_address_registry.go，包名 task，核心类型 RedirectAddressRegistry，负责调用方与地址登记、地址规范化、授权码签发与绑定、换取核对、计数与快照恢复。

公开接口：NewRedirectAddressRegistry(cfg RedirectConfig) *RedirectAddressRegistry；Config() RedirectConfig；SetStep(step int64) error；CurrentStep() int64；RegisterClient(clientID string) error；RegisterAddress(clientID, rawURL string) (AddressRecord, error)；ReplaceAddresses(clientID string, rawURLs []string) (int, error)；Addresses(clientID string) ([]AddressRecord, error)；ClientGeneration(clientID string) (int, bool)；Authorize(clientID, redirectURL string) (AuthorizationCode, error)；Redeem(clientID, code, redirectURL string) (Grant, error)；Inspect(code string) (CodeRecord, bool)；Stats() RedirectStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 调用方标识非空，重复登记返回 ErrClientExists；未登记调用方的地址登记、整体替换、授权与换取都返回 ErrClientNotFound。
2. 地址必须是 http 或 https 的绝对地址，主机非空且不带用户信息；解析失败、方案不支持或为空返回 ErrInvalidRequest。
3. 规范化只做三件事：方案转小写、主机小写、去掉默认端口；路径、查询串与片段保持登记原文，不做前缀、后缀、通配或尾斜杠放宽。
4. 比对逐字相等：授权请求的地址规范化后必须与某条登记记录一致，否则返回 ErrAddressNotRegistered；子域、上级域与相似前缀都不匹配。
5. 登记回环地址时端口不参与比对，该例外只对回环主机生效；非回环地址的端口必须一致。
6. 每次新增地址让该调用方的地址代际加一；同一地址重复登记按成功处理且不换代；ReplaceAddresses 用一次整体替换换代并返回新地址数，空列表表示清空但仍换代。
7. 每个调用方的登记地址数受 MaxAddressesPerClient 限制，超限返回 ErrAddressBudget；非正上限表示不限制。
8. 地址含查询串时必须按登记原文比较，不能忽略查询部分，也不能重排参数顺序。
9. Authorize 匹配成功后签发授权码，码序号只增不减，记录调用方、登记地址摘要、签发时的地址代际与签发步；成功后可用 Inspect 读回同一条记录。
10. Redeem 必须携带签发时的同一调用方与同一地址：码不存在返回 ErrCodeNotFound；调用方不符返回 ErrClientMismatch 且不消耗该码；已使用返回 ErrCodeConsumed。
11. 换取时地址摘要与码记录不符返回 ErrAddressMismatch 并把该码标记为已使用；同一码被两个不同地址换取的第二次必须拒绝，且该码不可再用。调用方地址代际与码记录不一致返回 ErrStaleGeneration 并作废该码。
12. 码的签发步超过 CodeTTLSteps 时返回 ErrCodeExpired 并作废，非正存活步数表示不过期；快照必须保留调用方、地址与代际、全部码记录、码序号与当前步，恢复后新码接着原序号，旧代际的码不得在新代际下换取；空载荷或无法识别的载荷返回 ErrSnapshotInvalid 且现有状态不变。

硬约束：同一授权码的并发换取只能成功一次，其余调用必须看到已使用状态并返回 ErrCodeConsumed；地址代际、码记录、码序号与当前步必须随快照往返，恢复后不得回到旧代际或重发旧序号；地址数与码存活步数都按上限失败关闭；同一地址集合下，规范化结果与签发序号只由登记顺序决定，任何调用顺序都得到同一结果。

请交回逐字匹配与拒绝的对照、授权码在替换地址前后的换取结论，以及并发换取的成功计数。

## 运行方式

```bash
go test ./...
```
