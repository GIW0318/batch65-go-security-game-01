# batch65-go-safety-net-04

模块路径：`gsb/batch65-go-safety-net-04`
包名：`task`
实现文件：`dns_message_auth_chain.go`
用例目录：`tests/`

## 题面

一次域名查询的应答被拆成多段返回后，校验侧只验了首段就把整次交换标记为通过；后续某段被抽掉，剩余段仍能各自通过，签名时间比前一段更早也没有被拦住。另一个问题是签名记录被放在附加记录中间时仍然被接受。这类缺段与时间回退是消息认证链上的典型攻击面，必须在链接阶段拦住。需要在模块 `gsb/batch65-go-safety-net-04` 的文件 `dns_message_auth_chain.go` 中实现包名 `task`、核心类型 `DnsMessageAuthChain` 的消息认证链：请求与多段应答按顺序链接，每条消息的摘要以上一条摘要为输入，签名时间落在允许偏差内且不得回退，签名记录必须是消息的最后一条附加记录。

公开接口：NewDnsMessageAuthChain(cfg ChainConfig) *DnsMessageAuthChain；Config() ChainConfig；SetNow(step int64) error；Now() int64；BeginRequest(keyID, algorithm, headerDigest, questionDigest string, signedAt int64) error；AppendSegment(seq int, seg SegmentSpec) error；Complete() error；State() ChainState；DigestAt(seq int) (string, bool)；Stats() ChainStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 密钥标识、算法、消息头摘要与问题段摘要都必须非空，否则 BeginRequest 返回 ErrInvalidChain；请求只能开始一次，重复开始返回 ErrChainStarted。
2. 请求签名时间必须落在当前逻辑步加减允许偏差之内，越界返回 ErrTimeOutOfWindow；偏差在构造时归一，非正值按 300 处理。
3. 未开始请求就追加应答段返回 ErrChainNotStarted；已完成的链再追加返回 ErrChainComplete。
4. 应答段的密钥标识、算法、消息头摘要与问题段摘要都必须非空，任一为空返回 ErrInvalidChain 且链不前进。
5. 应答段序号必须紧接当前已验段数；跳号、重复号或倒序都返回 ErrSegmentOutOfOrder，抽掉中间一段后不得继续验证后续段。
6. 应答段算法必须与请求算法一致，不同返回 ErrAlgorithmMismatch；密钥标识不一致返回 ErrKeyMismatch。
7. 应答段签名时间必须落在允许偏差内，否则返回 ErrTimeOutOfWindow；早于上一条已验消息的签名时间返回 ErrTimeRegressed。
8. 签名记录必须是附加记录列表的最后一条；签名位置越界返回 ErrSignatureMissing，签名位置不在末尾返回 ErrSignatureNotLast。
9. 每条应答段的摘要必须以上一条摘要为输入，并覆盖密钥标识、算法、消息头摘要、问题段摘要、签名时间与附加记录；DigestAt(0) 是请求摘要，DigestAt(n) 是第 n 段摘要。
10. 追加成功后已验段数加一，State 的 PreviousDigest 等于该段摘要；追加失败不得改变摘要、段数与上一条签名时间。
11. 没有任何应答段时 Complete 返回 ErrIncompleteExchange；至少一段后 Complete 置为完成，重复调用视为成功。
12. 快照必须保留密钥标识、算法、上一条摘要、已验段数、各段摘要、签名时间、完成标记与统计；恢复后继续追加必须接在原摘要之后。Restore 拒绝空载荷或无法识别的载荷并保持现有内容；SetNow 拒绝负值。

硬约束：多段应答必须按序号连续链接，缺段或乱序不得被当成新链起点（顺序/幂等）；每条摘要都必须挂在上一条摘要上，不能改成各自独立校验（确定性/链式）；签名时间、摘要序列与完成标记必须随快照往返（快照/恢复）。

请交回抽段后整次交换的结论、签名时间回退的处理结果，以及恢复后追加下一段的摘要衔接。

## 运行方式

```bash
go test ./...
```
