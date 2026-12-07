# batch65-go-safety-auth-10

模块路径：`gsb/batch65-go-safety-auth-10`
包名：`task`
实现文件：`issuer_key_first_use.go`
用例目录：`tests/`

## 题面

签发方密钥的首次使用固定被绕过了。新签发方第一次出现时带来了多个指纹，系统只记住了请求里的最后一个，之后其余指纹被当成未知密钥；轮换公告还没落地，另一个入口已经按旧集合拒绝了刚公告的新密钥；更严重的是，重叠期结束后旧密钥仍能验签，重新公告一次就恢复可用。范围是模块 gsb/batch65-go-safety-auth-10 的文件 issuer_key_first_use.go，包名 task，核心类型 IssuerKeyFirstUse，负责首次固定、轮换公告、重叠期验签、活跃集合查询、计数与快照恢复。

公开接口：NewIssuerKeyFirstUse(cfg IssuerConfig) *IssuerKeyFirstUse；Config() IssuerConfig；SetStep(step int64) error；CurrentStep() int64；FirstUse(issuerID, endpoint string, fingerprints []string) (PinRecord, error)；AnnounceRotation(issuerID, endpoint, signedWith string, newFingerprints []string, overlapUntilStep int64) (RotationRecord, error)；Verify(issuerID, endpoint, fingerprint string) (VerifyDecision, error)；ActiveFingerprints(issuerID string) ([]string, error)；PinInfo(issuerID string) (PinRecord, bool)；Rotations(issuerID string) ([]RotationRecord, error)；Stats() IssuerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 签发方标识与来源端点都必须非空；第一次出现的签发方把请求里的全部指纹去重后固定下来，固定只发生一次。固定集按签发方标识归属，来源端点只用于记录来源，不参与区分。
2. 已固定的签发方再次出现时，请求里的每个指纹都必须落在已固定集合内，否则返回 ErrKeyNotPinned 且固定集、代际与固定步都不变。
3. 新的签发方受 MaxIssuers 限制，单个签发方的密钥数受 MaxKeysPerIssuer 限制，超限分别返回 ErrIssuerBudget 与 ErrKeyBudget，且不落库；非正上限表示不限制。
4. 未固定的签发方或指纹一律不能验签：签发方未知返回 ErrIssuerUnknown，指纹不在固定集合内返回 ErrKeyNotPinned，验签失败只增加拒绝计数。
5. 轮换必须由已固定签发方发起，签名指纹必须是当前活跃的已固定密钥，否则返回 ErrSignatureNotPinned；已退役的签名指纹返回 ErrKeyRetired。
6. 公告必须给出非空且互不重复的新指纹集合与大于当前步的重叠截止步；新指纹已经在固定集合内返回 ErrKeyAlreadyPinned；已进入退役的指纹不得被后续公告推迟失效，后续公告只能取更早的失效步。
7. 公告成功后签发方代际加一并产生一条轮换记录；新指纹从公告当步起立即可用，旧指纹的失效步为重叠截止步加一。
8. 重叠期内新旧指纹都能验签；重叠期结束后旧指纹立即不可验签，返回 ErrKeyRetired；退役不可逆，重新公告同一指纹仍然返回 ErrKeyAlreadyPinned，不能恢复可用。
9. ActiveFingerprints 只返回当前步仍可验签的指纹并按字典序排序；PinInfo 返回全部已固定指纹、已退役指纹、代际与固定步，未知签发方返回 false。
10. Rotations 按公告顺序返回轮换记录，包含新指纹、签名指纹、重叠截止步与公告步；签发方未知时返回 ErrIssuerUnknown。
11. Stats 返回签发方数、已固定密钥数、已退役密钥数、轮换次数、验签成功次数、验签拒绝次数与当前步；被拒绝的调用只增加拒绝计数。
12. 快照必须保留当前步、每个签发方的固定集、每个指纹的失效步、代际、轮换记录与计数；恢复后失效判断仍按恢复后的当前步计算，代际与公告顺序继续递增；空载荷或无法识别的载荷返回 ErrSnapshotInvalid 且现有状态不变。

硬约束：同一签发方的并发首次固定只能固定一次，所有并发调用必须看到同一份固定集与同一代际，公告与验签并发时验签方必须看到公告后的集合，不能按旧集合拒绝新指纹；固定集、失效步、代际与轮换顺序必须随快照往返；退役不可逆，失效步只能提前不能推迟；活跃集合与轮换记录按字典序和公告顺序稳定返回。

请交回首次固定后的指纹集合、重叠期前后的验签结论，以及退役后再公告的拒绝结果。

## 运行方式

```bash
go test ./...
```
