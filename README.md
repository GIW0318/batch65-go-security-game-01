# batch65-go-safety-vuln-08

模块路径：`gsb/batch65-go-safety-vuln-08`
包名：`task`
实现文件：`mmap_truncate_fence.go`
用例目录：`tests/`

## 题面

<!--PROMPT_START-->
文件长度变化与映射记录对不上：映射长度超过文件长度仍能建立，写到末尾之外没先扩展文件，截断把可写映射截到长度以下，长度变化后旧映射还读到零页而非失效。排查时只能对照映射表手工推算，上层把零页当真实数据继续处理，攻击者可借此越过映射边界，绕过上层防护。范围是 gsb/batch65-go-safety-vuln-08 的 mmap_truncate_fence.go，包名 task，核心类型 MmapTruncateFence，负责文件长度代际、映射建立、写入扩展、截断围栏与映射注销。

公开接口：NewMmapTruncateFence(cfg MappingConfig) *MmapTruncateFence；Config() MappingConfig；CreateFile(name string, length int) error；FileLength(name string) (int, error)；FileGeneration(name string) (int, error)；MapFile(id, file string, offset, length int, writable bool) (Mapping, error)；Write(mappingID string, offset int, data []byte) error；Read(mappingID string, offset, length int) ([]byte, error)；Truncate(file string, newLen int) error；Close(mappingID string) error；Mapping(mappingID string) (Mapping, bool)；Stats() FenceStats。

需要落地的行为：
1. 创建文件长度须非负且不超上限，否则 ErrBadLength 或 ErrLengthLimit；同名重复返回 ErrFileExists；文件内容初始为零，初始代际一，未知文件查询返回 ErrFileNotFound。
2. 建立映射要求偏移非负、长度为正、映射长度与每文件活动映射数不超上限、偏移加长度不超文件长度，偏移与长度都按字节计；违反返回 ErrBadLength、ErrMappingLimit 或 ErrMapBeyondEOF，重复标识返回 ErrMappingExists。
3. 写入在映射长度内时直接写内容，读取与写入一致；读取返回副本，副本长度为请求长度，改动返回值不影响后续读取。
4. 写入越过末尾时先扩展文件到覆盖终点，扩展后的新区域补零，再把映射长度写回记录；上限不允许扩展返回 ErrWriteLimit，文件长度、映射长度与内容不变。
5. 截断把任一可写映射截到新长度以下时返回 ErrTruncateBelowMapping，文件长度与代际不变；只读映射允许截断但其后访问按失效处理。
6. 文件长度每次变化都推进代际且只增不减，长度未变化时不推进代际；达到上限时拒绝变化并返回 ErrGenerationLimit，文件保持原长度。
7. 长度变化后，仍在新长度内的可写映射更新代际继续可用，可写映射的代际随记录一起更新；只读映射不更新，访问返回 ErrMappingStale，不返回零页。
8. 读写先核对状态再核对范围：未登记、已注销、代际落后分别返回 ErrMappingNotFound、ErrMappingClosed、ErrMappingStale，读取越界返回 ErrReadBeyondMapping；关闭按标识注销，关闭后名额释放，重复关闭只生效一次。
9. 同一文件多映射时截断按全部可写映射统一判定；扩展成功但记录写回失败须回退长度与代际，扩展与记录更新要么都生效要么都不生效。
10. 映射记录包含标识、文件、偏移、长度、可写标志、代际与关闭标志，Mapping 查询返回副本。
11. Stats 统计文件数、映射总数、活动数、已关闭数、写入次数、截断次数与代际落后访问次数，活动数与已关闭数之和等于映射总数，失败的写入不计入写入次数。

硬约束：长度扩展、代际推进与映射记录更新同临界区完成，失败不留半更新（原子与并发安全）；重复关闭只生效一次（幂等）；映射数、单映射长度、文件长度与代际号封顶（上限）。

请交回可写映射阻止截断时的长度与代际快照、只读映射在长度变化后的访问结论，以及扩展失败前后的长度对照。
<!--PROMPT_END-->

## 运行方式

```bash
go test ./...
```
