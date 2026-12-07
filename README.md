# batch65-go-safety-auth-04

模块路径：`gsb/batch65-go-safety-auth-04`
包名：`task`
实现文件：`sd_disclosure_set.go`
用例目录：`tests/`

## 题面

凭据出示后，核验侧只确认了披露项的摘要出现在摘要数组里，于是两份披露命中同一位置仍然被接受；把盐值换掉后摘要刚好命中另一项的位置，也照样通过；签名之后又追加一项披露，持有者签名仍然被判有效。根因是把摘要数组当成集合做包含判断，没有把每个披露绑定到唯一位置，也没有让持有者签名覆盖完整的出示字节。需要在模块 gsb/batch65-go-safety-auth-04 的文件 sd_disclosure_set.go 中实现包名 task、核心类型 SdDisclosureSet 的选择性披露核验：签发带盐摘要、按选择组出示、逐项定位摘要位置、核对必要声明与持有者签名。

公开接口：NewSdDisclosureSet(cfg SdConfig) *SdDisclosureSet；Config() SdConfig；IssueCredential(claims []Claim) (Credential, error)；Present(selected []string) (Presentation, error)；VerifyPresentation(p Presentation) (VerifyResult, error)；DigestCount() int；DigestAt(position int) (string, bool)；FindPosition(digest string) int；RequiredClaims() []string；Stats() SdStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. IssueCredential 要求至少一条声明，每条声明的名称、值与盐都非空，否则返回 ErrInvalidRequest；配置中的必要声明必须全部出现在签发集合里，缺少时返回 ErrMissingClaim。
2. 每条声明的摘要由盐、名称与值按固定顺序算出，结果为 64 位小写十六进制；摘要数组位置等于声明在签发时的顺序，DigestAt 返回 0 到数量减一之间的摘要，越界返回不存在。
3. FindPosition 返回摘要唯一命中的位置；摘要不存在或命中多个位置时返回 -1，不能任选一个位置。
4. 摘要数组允许出现重复摘要；签发不做去重，但任何披露在核验时命中多个位置都必须整份拒绝。
5. Present 要求选择列表非空、名称不重复且都存在于签发集合；未知名称返回 ErrUnknownClaim，重复选择返回 ErrDuplicateSelection；漏掉必要声明返回 ErrMissingClaim。
6. 出示结果携带完整摘要数组、只包含被选中声明的披露、必要声明清单与持有者签名；未选中的声明不得出现在披露里。
7. VerifyPresentation 的核验顺序固定为摘要数组、逐项定位、必要声明、持有者签名；先核对出示中的摘要数组与签发时的数组完全一致，长度或任一项不同都返回 ErrDigestArrayMismatch。
8. 每条披露重算摘要后必须恰好命中一个尚未被占用的位置；没有命中返回 ErrDigestUnmatched，命中多个或位置已被占用返回 ErrPositionConflict。
9. 未披露的摘要项属于正常的诱饵与未选声明，核验不得要求披露数量与摘要数量相等，也不得因为摘要数组中有未被披露的项而拒绝。
10. 必要声明没有全部出现在披露中时返回 ErrMissingClaim，不得按缺省值补齐；随后才核对持有者签名。
11. 持有者签名必须覆盖出示后的完整披露序列；签名后追加、删除或改写任一披露都返回 ErrBadHolderSignature，追加一项未选声明也同样失败。
12. Stats 报告签发、出示、接受与拒绝次数；接受时同时返回命中披露数、命中位置与被覆盖的必要声明数；Snapshot 保留声明顺序、摘要数组、必要声明、持有者密钥与计数，Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，失败时现有凭据与计数保持不变。

硬约束：同一位置只能被一条披露占用，两条披露命中同一位置必须整份拒绝（并发/原子）；声明顺序、摘要数组、必要声明与计数必须随快照往返，恢复后同一出示必须得到同一结论（快照/恢复）；摘要只由盐、名称与值决定，披露顺序与签名覆盖的字节序列必须一一对应，签名后任何追加或删除都使签名失效（幂等/顺序）。

请交回同一位置被两条披露命中的拒绝结果、未披露诱饵下的核验结论，以及签名后追加一项披露的签名判定。

## 运行方式

```bash
go test ./...
```
