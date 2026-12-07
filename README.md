# batch65-go-safety-auth-12

模块路径：`gsb/batch65-go-safety-auth-12`
包名：`task`
实现文件：`tenant_key_namespace.go`
用例目录：`tests/`

## 题面

两个租户恰好分配了同一个句柄字符串，乙租户的调用方按句柄取密钥时却拿到了甲租户的密钥；同一租户删除句柄后重新分配同一字符串，旧引用继续命中新密钥；租户轮换代际后，旧代际的句柄仍能解析。这些问题都指向命名空间边界没有被逐层核对。更麻烦的是，同一个句柄字符串在不同租户内都能分配成功，调用方无从判断拿到的是哪一份密钥。需要在 `gsb/batch65-go-safety-auth-12` 的 `tenant_key_namespace.go` 中实现包名 `task`、核心类型 `TenantKeyNamespace` 的租户密钥命名空间。模块只保存命名空间状态，不接触真实密钥材料，密钥标识只作为解析结果返回。

公开接口：NewTenantKeyNamespace(cfg NamespaceConfig) *TenantKeyNamespace；Config() NamespaceConfig；RegisterTenant(tenantID string) (TenantView, error)；DestroyTenant(tenantID string) error；RotateTenant(tenantID string) (int64, error)；AssignHandle(tenantID, handle, keyID string) (HandleRef, error)；RemoveHandle(tenantID, handle string) error；ResolveHandle(contextTenantID string, ref HandleRef) (KeyRef, error)；InspectTenant(tenantID string) (TenantView, bool)；Stats() NamespaceStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 租户标识不能为空白；租户代际从 1 起单调递增；重复注册存活租户返回 ErrTenantExists；销毁后重新注册同一标识必须得到更大的代际。
2. 每个租户拥有相互隔离的命名空间；句柄字符串允许在不同租户内重复，互不影响。
3. 分配要求租户存活、句柄与密钥标识非空；租户标识空白返回 ErrInvalidRequest；同一租户内已存在的句柄返回 ErrHandleExists，不得覆盖旧密钥。
4. 每次分配产生从 1 起单调递增的修订号，句柄引用同时携带租户标识、租户代际、句柄与修订号。
5. 每租户句柄数受上限约束，达到上限返回 ErrHandleBudget 且不占位；上限非正表示不限。
6. 解析必须使用当前上下文的租户标识；上下文租户不存在或已销毁返回 ErrTenantNotFound，空白上下文返回 ErrInvalidRequest。
7. 解析要同时核对引用中的租户标识、代际与修订号；任一不符一律按未找到处理，返回 ErrHandleNotFound，不得先取出密钥再判断归属。
8. 删除句柄后旧引用立即失效；同一字符串重新分配后必须换代，旧引用不得命中新密钥；删除不存在的句柄返回 ErrHandleNotFound。
9. 租户轮换把代际推进到更大值并清空该租户全部句柄；旧代际的句柄一律失效，即使映射表还在。
10. 销毁租户保留代际墓碑，命名空间整体不可解析；销毁后不得再分配或解析，统计分别记录存活租户、销毁墓碑与句柄数；InspectTenant 对已销毁租户返回墓碑视图。
11. 快照保留租户代际、句柄映射、修订号水位、墓碑与计数；恢复后新注册租户的代际不得回退，已销毁租户不得复活，计数里的解析与未命中随快照往返。
12. 恢复拒绝空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；统计分别计数存活租户、销毁墓碑与当前句柄数，并累计解析成功与未命中次数。

硬约束：并发分配同一句柄只能成功一次，其余必须返回 ErrHandleExists；租户代际与修订号只增不减；解析必须在一个原子步骤内完成归属与修订号核对。

请交回同名字符串在两个租户内的不同密钥、轮换后代际的推进结果，以及句柄达到上限时的失败计数，并说明上下文租户与引用租户不一致时的返回路径。

## 运行方式

```bash
go test ./...
```
