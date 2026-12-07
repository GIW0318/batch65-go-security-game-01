# batch65-go-safety-auth-06

模块路径：`gsb/batch65-go-safety-auth-06`
包名：`task`
实现文件：`offline_auth_grace.go`
用例目录：`tests/`

## 题面

离线认证的宽限水位已经失准。有设备断网后连续多天仍能通过本地校验，直到重新联网才被拒绝；也有设备在两地同时发起在线验证，后完成的一次把较旧的凭据材料写回，覆盖了较新的记录，下一次离线判定就用了错误的水位；还有设备更换了凭据材料，离线校验仍按旧材料放行。缓存可用期没有绑定最近一次在线验证，也没有绑定设备与写入代际。范围是模块 gsb/batch65-go-safety-auth-06 的文件 offline_auth_grace.go，包名 task，核心类型 OfflineAuthGrace，负责写入设备缓存、判定离线可用性、撤销设备、计数与快照恢复。

公开接口：NewOfflineAuthGrace(cfg OfflineAuthConfig) *OfflineAuthGrace；Config() OfflineAuthConfig；SetStep(step int64) error；CurrentStep() int64；OnlineVerify(accountID, deviceID, material string, generation int) (CacheRecord, error)；OfflineVerify(accountID, deviceID, material string) (OfflineDecision, error)；Cached(deviceID string) (CacheRecord, bool)；RevokeDevice(deviceID string) error；Stats() OfflineStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置项 GraceSteps 是离线可用宽限步数，DeviceBudget 是同时保留缓存的设备数上限；非正预算表示不限制，非正宽限表示离线只在最近在线验证的当步可用。
2. OnlineVerify 要求账号标识、设备标识与凭据材料都非空，否则返回 ErrInvalidRequest；携带的代际必须等于当前缓存代际，否则返回 ErrStaleGeneration，两种情况都不得改动缓存、不得推进代际。
3. 在线验证成功后当前代际加一，缓存记录账号标识、设备标识、材料摘要、最近在线验证步、宽限步数与写入代际，Cached 能读回同一条记录。
4. 同一设备已经绑定一个账号后再用另一个账号在线验证，返回 ErrDeviceBound 且原缓存保持不变；设备没有缓存且设备数已达预算时返回 ErrDeviceBudget。
5. OfflineVerify 只按缓存判定：缓存不存在返回 ErrCacheMissing，账号不符返回 ErrAccountMismatch，材料摘要与缓存不符返回 ErrMaterialMismatch，步差超过宽限步数返回 ErrGraceExhausted。
6. 剩余步数等于宽限步数减去当前步与最近在线验证步之差，剩余为零仍放行，超出一步即拒绝；被拒绝的判定不得改变缓存内容。
7. 离线使用不得推进最近在线验证步，也不得推进缓存代际；反复离线直到宽限耗尽，仍然必须重新在线验证。
8. RevokeDevice 删除该设备缓存并累计撤销次数，之后离线判定返回 ErrCacheMissing，重复撤销返回同一错误。
9. SetStep 只接受不小于当前步的输入，回退时返回 ErrStepRegression 且当前步不变；所有宽限只按当前步计算，不使用系统时钟。
10. Stats 返回设备数、缓存数、当前步、当前代际、在线写入次数、离线放行次数、离线拒绝次数与撤销次数；被拒绝的离线判定只增加拒绝次数，不得改动缓存、代际与其余计数。
11. 快照必须保留当前步、当前代际、全部缓存与计数；恢复后新的在线验证必须携带恢复后的代际，离线宽限仍从原来的最近在线验证步起算，不得因为恢复而重新获得宽限。
12. Restore 拒绝空载荷或无法识别的载荷，返回 ErrSnapshotInvalid 且现有状态不变；Config 返回构造时的配置。

硬约束：同一设备的并发在线验证只有一次能完成换代，后到者必须读到新代际并被拒绝；缓存、代际、当前步与计数必须随快照往返，恢复后不得回到旧代际；设备数受预算限制，达到预算时失败关闭而不是挤掉已有缓存；材料摘要只由写入时的材料决定，同一材料在任何调用顺序下都必须得到同一摘要。并发离线判定只能读到同一份水位，且不写回缓存。

请交回超过宽限后的拒绝结论、代际推进前后的缓存对照，以及撤销设备后的离线判定结果。

## 运行方式

```bash
go test ./...
```
