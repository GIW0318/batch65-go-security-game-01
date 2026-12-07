# batch65-go-safety-net-13

模块路径：`gsb/batch65-go-safety-net-13`
包名：`task`
实现文件：`transparent_proxy_origin_guard.go`
核心类型：`TransparentProxyOriginGuard`
用例目录：`tests/`

## 题面

透明截获点上线后，应用层自报的目的开始被代理采信：调用方把地址改成任意的上游，代理就照着连了过去；指向代理自身监听地址的连接也被放行，形成了自己连自己的回路。连接关闭后，同一个四元组再进来，代理仍拿旧目的去连，新连接被带到了上一轮的上游。需要在 gsb/batch65-go-safety-net-13 的 transparent_proxy_origin_guard.go 中实现包名 task、核心类型 TransparentProxyOriginGuard 的原始目的守卫：截获时登记四元组与原始目的，代理只从登记结果取目的，旁路流量原样转发，环回与错配一律拒绝。

公开接口：NewTransparentProxyOriginGuard(cfg OriginConfig, listenAddr string, listenPort int) *TransparentProxyOriginGuard；Config() OriginConfig；ListenAddress() (string, int)；AddBypassAddress(addr string) error；AddBypassPort(port int) error；BypassSize() (int, int)；Register(t FourTuple, originAddr string, originPort int) (OriginRecord, error)；Resolve(t FourTuple, claimedAddr string, claimedPort int) (OriginVerdict, error)；Close(t FourTuple) error；Lookup(t FourTuple) (OriginRecord, LookupState)；Stats() OriginStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 四元组的源地址、目的地址与协议都必须非空，源端口与目的端口必须落在一到六五五三五之间，否则返回 ErrInvalidArgument。
2. 原始目的地址必须非空、端口合法；原始目的地址等于代理自身监听地址时判为环回，返回 ErrLoopback，且不建立任何登记。
3. 目的端口在旁路端口集合内、或目的地址在旁路地址集合内时，按旁路处理：登记结果标记为非代理会话，不占用映射名额，也不计入映射数。
4. 同一四元组重复登记且原始目的相同视为成功，返回首次登记内容；原始目的不同则仍返回首次内容，绝不覆盖。
5. 活跃映射数达到 MaxMappings 时，新四元组登记返回 ErrMappingBudget，已有映射不受影响。
6. 旁路地址与旁路端口各自去重，合计规模达到 MaxBypass 时新增返回 ErrBypassBudget；空地址与越界端口返回 ErrInvalidArgument。
7. Resolve 只认登记结果：四元组没有活跃映射且不属旁路时返回 ErrNoMapping，不采信调用方给出的目的。
8. Resolve 的调用方声明目的与首次登记的原始目的不一致时判为环回错配，返回 ErrLoopback，连接不得建立。
9. Resolve 声明目的与登记一致时放行，上游地址与端口取自登记内容，不接受调用方改写。
10. Close 把活跃映射转为已关闭并释放名额；重复关闭同一四元组视为成功，关闭从未登记的四元组返回 ErrNoMapping。
11. Lookup 区分三种结果：活跃返回 active 与登记内容，已关闭返回 closed 与关闭前内容，从未登记返回 absent；已关闭的四元组再次登记按新连接处理，使用新的原始目的，不复用旧值。
12. 快照保留活跃映射、已关闭映射、两份旁路集合与计数；恢复后已关闭仍是已关闭，不得复活为活跃；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot。

另有几处边界必须定死：登记只接受数值地址，原始目的是域名时直接按参数错误拒绝，解析不放在本模块；旁路集合只在登记时判断一次，连接存续期间修改集合不影响已建立的映射；恢复时只把标记为活跃且属于当前截获轮次的映射保留为活跃，其余一律按已关闭处理。

硬约束：映射登记与连接接管在同一临界区内完成，并在同一次操作里绑定四元组与首次目的（原子性）；同一四元组重复登记只返回首次目的且不覆盖，关闭后重新登记必须换用新目的（幂等与顺序）；映射项数与旁路集合规模都必须封顶，超限失败关闭（上限与预算）；并发登记同一四元组只能产生一条映射（并发）。

请交回环回与错配两种输入下的拒绝结果、关闭前后 Lookup 的三种状态，以及映射达到上限时被拒绝的连接数。

## 运行方式

```bash
go test ./...
```

测试从模块外部导入实现包：`import impl "gsb/batch65-go-safety-net-13"`。
