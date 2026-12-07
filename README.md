# batch65-go-safety-auth-18

模块路径：`gsb/batch65-go-safety-auth-18`
包名：`task`
实现文件：`password_preprocess_contract.go`
用例目录：`tests/`

## 题面

口令在登记与校验两侧的处理不一致：同一枚口令带前后空白时一侧被裁掉一侧没有，全角字母与半角字母被当成两个口令，超长输入被悄悄截断后照样通过，契约调整之后旧口令全部失效。需要把进入摘要之前的处理固定成单一契约，并让契约版本随摘要一起保存。在模块 gsb/batch65-go-safety-auth-18 的文件 password_preprocess_contract.go 中实现包名 task、核心类型 PasswordPreprocessContract 的口令预处理契约：主体登记、口令登记、口令校验、契约版本推进、口令更换与撤销。

公开接口：NewPasswordPreprocessContract(cfg PasswordContractConfig) *PasswordPreprocessContract；Config() PasswordContractConfig；SetContractVersion(version int) error；RegisterPrincipal(principalID string) error；RegisterPassword(principalID, raw string) (PasswordRecord, error)；VerifyPassword(principalID, raw string) (VerifyResult, error)；Normalize(raw string) (NormalizedPassword, error)；ChangePassword(principalID, oldRaw, newRaw string) (PasswordRecord, error)；RevokePassword(principalID string) error；Stats() PasswordStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 主体标识非空，空值返回 ErrInvalidRequest，重复登记返回 ErrPrincipalExists；未登记主体登记口令返回 ErrPrincipalUnknown。
2. 规范化形式全局唯一：先把全角字符折成半角，再把字母折成小写，最后去掉首尾空白；等价但不同码点的输入在规范化后必须得到同一字节序列；登记与校验共用同一形式，契约版本不得改变这一形式。
3. 规范化后为空返回 ErrInvalidRequest；规范化后的字节数超过 MaxBytes 返回 ErrPasswordTooLong，MaxBytes 非正表示不限制。
4. 包含控制字符的口令必须按契约拒绝，而不是静默剥离，返回 ErrControlCharacter；任何路径都不得先剥离控制字符再继续处理。
5. 超长输入必须整条拒绝，任何路径都不得截断后继续计算摘要；恰好等于上限的输入必须接受。
6. 登记成功返回的口令记录携带主体标识、摘要、契约版本与登记序号；同一主体已有口令时再次登记返回 ErrPasswordExists，必须走更换。
7. 校验先按主体取出口令记录，没有记录返回 ErrPasswordMissing；规范化失败按对应错误返回，不得改写为不匹配。
8. 校验按记录里保存的契约版本重放摘要计算，摘要一致返回接受；不一致返回 ErrPasswordMismatch，并且不改变记录、不增加任何计数。
9. 契约版本变更后旧摘要必须仍可按旧版本校验，成功后再按新版本重写；重写不得改变登记序号之外的可见状态。
10. 更换口令要求旧口令校验通过，旧口令不符返回 ErrPasswordMismatch 且不写入新口令；成功后新口令生效、旧口令立即失效，登记序号加一。
11. 撤销口令只删除口令记录，主体保留；撤销后校验返回 ErrPasswordMissing，重复撤销同样返回 ErrPasswordMissing；Stats 返回主体数、口令记录数、拒绝次数、重写次数与当前契约版本。
12. 快照必须保留主体、口令摘要、每条记录各自的契约版本、登记序号、计数器与当前契约版本；恢复后按各自版本校验。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一主体被并发登记口令时只能有一个调用成功，其余必须返回已有口令而不是覆盖（并发/原子）；摘要、每条记录的契约版本与计数器必须随快照往返，恢复后旧版本记录仍按旧版本校验（快照/恢复）；同一原始输入在同一契约下重复处理必须得到同一规范化字节序列，任何调用顺序下都相同（确定性/幂等）；字节上限按规范化后的结果计数并失败关闭（上限/预算）。

请交回超过字节上限时的拒绝结果、两种规范等价写法的摘要结论，以及版本推进后旧记录校验与重写的前后版本。

## 运行方式

```bash
go test ./...
```
