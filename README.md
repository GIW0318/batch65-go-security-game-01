# batch65-go-safety-auth-16

模块路径：`gsb/batch65-go-safety-auth-16`
包名：`task`
实现文件：`login_form_token.go`
用例目录：`tests/`

## 题面

登录页在刷新之后仍然能继续提交，问题不在页面本身，而是预会话、防伪令牌与表单去向三者之间的关系没有闭合：同一枚令牌换到另一个预会话里提交也被放行，同一枚令牌连续提交两次仍然返回成功，认证完成之后旧预会话标识还能继续承载已认证状态。需要在模块 gsb/batch65-go-safety-auth-16 的文件 login_form_token.go 中实现包名 task、核心类型 LoginFormToken 的登录表单令牌守卫：预会话建立、令牌签发、提交核对、认证轮换、撤销与快照恢复。

公开接口：NewLoginFormToken(cfg LoginTokenConfig) *LoginFormToken；Config() LoginTokenConfig；SetNow(now time.Time)；StartPreSession(preSessionID string) error；IssueToken(preSessionID, destination string) (FormToken, error)；SubmitToken(token FormToken) (SubmitResult, error)；Authenticate(preSessionID string) (SessionState, error)；Lookup(preSessionID string) (SessionState, bool)；RevokePreSession(preSessionID string) error；Stats() TokenStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 预会话标识非空，空值返回 ErrInvalidRequest；同一标识重复建立返回 ErrPreSessionExists；查询不存在的预会话返回 false。
2. 令牌只为存在且未撤销的预会话签发，未知标识返回 ErrPreSessionUnknown；去向标识为空返回 ErrInvalidRequest。
3. 令牌携带预会话标识、去向、代际、签发时刻与到期时刻；到期时刻等于签发时刻加 TokenTTL，TokenTTL 非正表示不设期限。
4. 同一预会话再次签发令牌时旧令牌立即作废；提交旧令牌返回 ErrTokenSuperseded，不能与新令牌并列有效。
5. 提交先核对预会话是否存在、代际是否为当前代际、去向是否与签发时记录一致，再核对令牌值；去向不符返回 ErrDestinationMismatch，代际或令牌值不符返回 ErrTokenInvalid；核对失败时不得消耗令牌，否则正常用户一次误提交就无法继续。
6. 每枚令牌只能成功提交一次；重复提交返回 ErrTokenUsed，不得返回成功，也不得顺带更新任何可用状态。
7. 提交时刻晚于到期时刻返回 ErrTokenExpired；提交所指向的预会话不存在返回 ErrPreSessionUnknown。
8. 认证要求当前代际至少有一枚令牌已成功提交，否则返回 ErrNoConsumedToken；已认证的预会话再次认证返回 ErrAlreadyAuthenticated。
9. 认证成功后预会话整体轮换：原标识立即失效，新标识的代际加一，新代际签发一枚未使用令牌并随返回结果给出；旧标识上的令牌一律按 ErrPreSessionUnknown 拒绝；登录成功后旧令牌在轮换前已被并发使用的情况必须按已失效拒绝。
10. 撤销只作用于当前有效的预会话，撤销后查询为 false、该预会话的令牌全部拒绝；撤销未知或已失效的预会话返回 ErrPreSessionUnknown。
11. Stats 返回当前有效预会话数、其中已认证数、累计签发令牌数、累计已用令牌数与轮换次数；Lookup 只返回当前有效的预会话。
12. 快照必须保留预会话、代际、令牌值、去向、使用标记、到期时刻、累计计数与模块时钟；恢复后已用令牌仍须拒绝，轮换次数与代际从原值继续。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一预会话并发两次提交只能有一次成功，另一次必须看到已使用（并发/原子）；令牌、代际与轮换计数必须随快照往返，恢复后不得重新放行已用令牌（快照/恢复）；同一令牌只由预会话、去向、代际与签发序号决定，任何调用顺序下结果都相同（确定性）。

请交回跨预会话提交的拒绝结论、同一令牌重复提交的第二次结果，以及认证轮换前后旧标识与旧令牌的判定。

## 运行方式

```bash
go test ./...
```
