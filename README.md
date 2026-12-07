# batch65-go-safety-net-01

模块路径：`gsb/batch65-go-safety-net-01`
包名：`task`
实现文件：`tls_hello_reselection.go`
用例目录：`tests/`

## 题面

一次跨机房联调里，发起方在收到服务端要求更换密钥共享组的二次问候之后仍然被放行，但转录摘要沿用了首次问候的那一份；随后同一会话又收到第二次二次问候，服务端没有终止，反而继续完成了握手。另一处更隐蔽的问题是，第二次问候删掉了原先承诺的一个协议名，服务端只比对了组，就当作没有变化。需要在模块 `gsb/batch65-go-safety-net-01` 的文件 `tls_hello_reselection.go` 中实现包名 `task`、核心类型 `TlsHelloReselection` 的问候重选核对：记录首次问候的全部承诺，只允许服务端指定的密钥共享组变化，按二次问候专用前缀重算转录摘要，并在任何承诺变化或重复要求时失败关闭。握手认证只依赖内存状态，不建立真实连接。

公开接口：NewTlsHelloReselection() *TlsHelloReselection；AcceptFirstHello(hello HelloCommitment) error；RequestSecondHello(group string) error；AcceptSecondHello(hello SecondHello) error；Commitment() (HelloCommitment, bool)；SelectedGroup() (string, bool)；Transcript() TranscriptState；Reselected() bool；Terminated() bool；Stats() ReselectionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 首次问候的服务器名、协议列表、密钥共享组、随机数与凭据都必须非空，协议列表不得含空项；不满足返回 ErrInvalidHello，且不得留下任何承诺。
2. 首次问候只接受一次；重复提交返回 ErrDuplicateHello，原承诺与转录保持不变。
3. 未接收首次问候就要求二次问候，返回 ErrNoFirstHello；要求更换的组为空或与首次问候相同，返回 ErrInvalidHello。
4. 每次握手最多发出一次二次问候；第二次要求返回 ErrSecondHelloNotAllowed，并把握手置为终止。
5. 未发出二次问候要求就收到第二次问候，返回 ErrSecondHelloNotAllowed 并终止；已成功核对后再次收到，也按终止处理。
6. 第二次问候的服务器名、协议列表与随机数必须与首次问候逐项相同；任一项缺少或不同，返回 ErrCommitmentChanged 并终止。
7. 第二次问候必须原样带回首次问候里的凭据；缺失或不一致返回 ErrCredentialMismatch 并终止。
8. 第二次问候选定的组必须等于服务端要求的组；不同返回 ErrCommitmentChanged 并终止。
9. 核对通过后 Transcript 的前缀必须切换为 TranscriptPrefixReselection，摘要以上一次摘要、第二次问候的承诺项与组为输入重新计算，消息数变为 2；首次问候阶段前缀为 TranscriptPrefixHello。
10. 终止后的任何问候与请求都返回 ErrHandshakeClosed，不得再推进转录或统计。
11. 快照必须保留首次问候承诺、选定组、转录前缀、摘要序列、终止标记与统计；恢复后再次收到第二次问候必须立即终止，下一次转录结果与恢复前一致。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回首次问候数、二次问候要求数、第二次问候成功数与终止数。

硬约束：二次问候在整次握手中最多一次，重复出现必须终止而不是覆盖（上限/预算）；承诺项核对必须在转录与统计推进之前完成，任一项失败都不得留下部分更新（原子/失败关闭）；转录摘要、终止标记与摘要序列必须随快照往返，恢复后不得重新接受第二次问候（快照/恢复）。

请交回协议列表被改动时的终止结论、两次二次问候的统计差异，以及恢复后第二次问候的处理结果。

## 运行方式

```bash
go test ./...
```
