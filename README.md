# batch65-go-safety-auth-20

模块路径：`gsb/batch65-go-safety-auth-20`
包名：`task`
实现文件：`device_key_rotation.go`
用例目录：`tests/`

## 题面

设备轮换密钥之后仍然能用旧密钥签发新凭据，旧代际的记录被新的登记覆盖，确认新密钥的同一时刻查询可签发密钥会同时看到两把。需要把设备绑定的密钥按代际管理：新公钥先带旧密钥签名登记为待确认，重叠期内旧密钥只验不签，确认之后旧密钥立即退役。在模块 gsb/batch65-go-safety-auth-20 的文件 device_key_rotation.go 中实现包名 task、核心类型 DeviceKeyRotation 的设备密钥轮换：设备绑定、轮换登记、确认、签名与验证、代际查询与重装重绑。

公开接口：NewDeviceKeyRotation(cfg DeviceKeyConfig) *DeviceKeyRotation；Config() DeviceKeyConfig；SetStep(step int) error；BindDevice(deviceID, publicKey string) (KeyGeneration, error)；RotationProof(deviceID, newPublicKey string) (string, error)；BeginRotation(deviceID, newPublicKey, proof string) (KeyGeneration, error)；ConfirmationProof(deviceID, challenge string) (string, error)；ConfirmGeneration(deviceID, challenge, proof string) (KeyGeneration, error)；SignWithActiveKey(deviceID, message string) (string, error)；VerifySignature(deviceID string, generation int, message, signature string) (bool, error)；ActiveKey(deviceID string) (KeyGeneration, error)；LookupGeneration(deviceID string, generation int) (KeyGeneration, bool)；Generations(deviceID string) ([]KeyGeneration, error)；ResetDevice(deviceID string) error；Stats() DeviceKeyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 设备标识与公钥都必须非空，空值返回 ErrInvalidRequest；已绑定设备重复绑定返回 ErrDeviceExists；未知设备返回 ErrDeviceUnknown。
2. 绑定成功建立第一代密钥，代际号为 1，该代际可签发且指纹非空；指纹只由公钥决定。
3. RotationProof 只对已绑定且当前存在可签发密钥的设备生成登记签名；进入重叠期后旧密钥只验不签，不得再生成新的登记签名。
4. BeginRotation 要求登记签名由当前可签发密钥产生，签名不符或缺失返回 ErrProofInvalid 且状态不变；新公钥与当前公钥相同返回 ErrKeyUnchanged。
5. 已有待确认代际时再次发起轮换返回 ErrRotationPending；代际总数受 MaxGenerationsPerDevice 限制，非正表示不限制，超出返回 ErrGenerationBudget 且不写入新代际。
6. 轮换登记成功后新代际为待确认、不可签发；旧代际转为只验不签，两个状态必须在同一次状态变更里完成。
7. 确认只能针对待确认代际，缺失返回 ErrNoPendingRotation；确认签名由待确认密钥产生，不符返回 ErrProofInvalid 且待确认状态保留。
8. 确认成功后新代际可签发，旧代际立即退役且不可再签发；同一设备同一时刻恰好有一个可签发代际，不得同时存在两个可签发代际，也不得出现没有任何可验证代际的空档。
9. SignWithActiveKey 只使用当前可签发代际，处于只验不签的代际返回 ErrKeyVerifyOnly，重叠期内旧密钥签发的新凭据必须拒绝，而不是按旧密钥仍有效处理；VerifySignature 按代际取公钥重算并比较，退役代际仍可验证既有签名，未知代际返回 ErrGenerationUnknown，消息或签名不符返回 false。
10. ActiveKey 只返回可签发代际，处于重叠期且尚未确认时返回 ErrNoActiveKey；Generations 按代际号升序返回全部代际及其待确认、只验不签、退役标记。
11. 设备重装后重新登记必须换代：ResetDevice 把全部代际转为退役只读，保留记录与指纹；重新绑定使用新代际号，旧代际记录保留为只读且不可复用。
12. 快照必须保留设备、代际、待确认与退役标记、指纹、重叠截止、代际计数与当前步；恢复后待确认代际仍可确认，已退役代际不得恢复为可签发。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一设备被并发发起轮换时只能有一个调用成功建立新代际，其余必须看到已有待确认代际（并发/原子）；新密钥确认与旧密钥退役必须原子完成，不能出现两个可签发密钥或没有任何可验证密钥（原子）；代际、标记与当前步必须随快照往返，退役代际不得恢复（快照/恢复）；代际号只增不减，任何调用顺序下同一消息的签名结果一致（顺序/确定性）。

请交回重叠期内旧密钥签发新凭据的结论、确认后查询可签发密钥的结果，以及重装重绑后新旧代际的只读状态。

## 运行方式

```bash
go test ./...
```
