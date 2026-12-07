# batch65-go-safety-net-03

模块路径：`gsb/batch65-go-safety-net-03`
包名：`task`
实现文件：`address_validation_token.go`
用例目录：`tests/`

## 题面

地址认证环节出现两类放行：同一份地址验证凭据被连续换取两次，两次都建立了已验证状态；地址在中间经过一次网络转换后，旧凭据仍然被接受，服务端没有回到未验证。还有一处更隐蔽，凭据被截断后仍按前缀匹配通过。需要在模块 `gsb/batch65-go-safety-net-03` 的文件 `address_validation_token.go` 中实现包名 `task`、核心类型 `AddressValidationToken` 的地址验证凭据：签发时绑定发起方地址、原始连接标识、签发代际与到期步，换取时逐项核对并把成功凭据记入已用集合，任何失败都回到未验证。

公开接口：NewAddressValidationToken(cfg ValidationConfig) *AddressValidationToken；Config() ValidationConfig；Advance(steps int) error；Step() int；Issue(address, connectionID string) (AddressToken, error)；Redeem(blob, address, connectionID string) (ValidationGrant, error)；Current(address string) (AddressToken, bool)；Verified(address string) bool；Generation(address string) int；Stats() ValidationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 签发要求地址与原始连接标识非空，空地址返回 ErrInvalidAddress，空连接标识返回 ErrInvalidConnection；失败不得产生凭据或推进代际。
2. 每次签发都把该地址的代际加一，凭据记录地址、连接标识、代际、签发步与到期步；到期步等于签发步加上生效期，非正生效期按 5 步处理，Config 返回生效值。
3. 凭据的 blob 以 avt1 开头，后续内容是不可直接解析的编码；Current 返回该地址最近一次签发的凭据。
4. 换取前先校验地址与连接标识非空；blob 前缀、编码或内容无法识别时返回 ErrTokenMalformed，并让该地址回到未验证。
5. 凭据内的地址必须等于本次发起方地址，否则返回 ErrAddressMismatch 并回到未验证；发起方地址因网络转换而变化时不得沿用旧凭据，必须重新签发。
6. 凭据内的原始连接标识必须等于本次连接标识，否则返回 ErrConnectionMismatch 并回到未验证。
7. 凭据代际必须等于该地址当前代际，否则返回 ErrGenerationMismatch 并回到未验证；旧代际凭据不得因为地址相同而被接受。
8. 当前逻辑步达到或超过到期步时返回 ErrTokenExpired 并回到未验证；到期后必须重新签发，不得仅凭连接标识放行。
9. 同一凭据只能成功换取一次；已用集合命中时返回 ErrTokenReused，并让该地址回到未验证，不得重复建立已验证状态。
10. 换取成功后返回包含地址、连接标识、代际与验证步的凭据授予，Verified 对该地址为真；再次签发同一地址会产生新代际并清除已验证状态；同一地址并发两次换取只能有一次成功，另一次必须回到未验证。
11. 凭据被截断或长度不符时必须整体拒绝，不得按前缀匹配或截断后解码；任何拒绝都必须让该地址回到未验证，不得残留授予。
12. 快照必须保留代际、当前凭据、已用集合、已验证状态、逻辑步与统计；恢复后已用凭据仍必须被拒绝，下一次签发必须从原代际继续。Restore 拒绝空载荷或无法识别的载荷并保持现有内容；Stats 返回签发数、成功换取数、被拒数、到期拒绝数、重复使用拒绝数与当前已验证地址数；Advance 只接受非负步数。

硬约束：同一凭据成功换取只有一次，重复换取必须失败关闭（幂等/顺序）；凭据必须同时绑定地址与原始连接标识，任一不符不得留下已验证状态（原子/失败关闭）；代际、已用集合与到期步必须随快照往返，恢复后不得重新接受旧凭据（快照/恢复）。

请交回同一凭据两次换取的授予差异、旧代际在签发新凭据后的处理结论，以及到期前后 Verified 的变化。

## 运行方式

```bash
go test ./...
```
