# batch65-go-game-av-02

模块路径：`gsb/batch65-go-game-av-02`
包名：`task`
实现文件：`multisample_zone_resolver.go`
用例目录：`tests/`

## 题面

同一套鼓组在快速连击时，相邻几次击打总落在同一个采样变体上，听感像机械重复；换到音高横跨两个区的位置，声音又只取了一个区，原本应有的交叉淡化消失了。范围是 gsb/batch65-go-game-av-02 的文件 multisample_zone_resolver.go，包名 task，核心类型 MultisampleZoneResolver，负责采样区登记、覆盖匹配、层权重归一、轮转变体选取以及已发声请求的快照保留。

公开接口：NewMultisampleZoneResolver(cfg ResolverConfig) *MultisampleZoneResolver；Config() ResolverConfig；RegisterZone(spec ZoneSpec) (int, error)；ReplaceZones(zones []ZoneSpec) (int, error)；LookupZone(zoneID int) (ZoneSpec, bool)；Select(req NoteRequest) (NoteSelection, error)；Sounded(requestID string) (NoteSelection, bool)；RRPosition(group string) (int, bool)；ExplainCoverage(pitch, velocity int) ([]int, error)；Generation() int；Stats() ResolverStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

1. 每个区必须登记音高区间、力度区间、根音、调音偏差与轮转组；边界非负且下界不大于上界，根音落在合法音高内，调音偏差是有限数；不满足返回 ErrInvalidZone，区表不变。
2. 区编号必须为正且唯一；重复编号返回 ErrZoneExists；区表条目受 MaxZones 限制，超限返回 ErrZoneTableFull，已有区表不变。
3. 一次发音请求按音高与力度收集覆盖该点的全部区；力度为零的请求仍按区间匹配，不因零力度跳过所有区；没有任何区覆盖时返回空选择而不报错。
4. 同一轮转组内的变体互斥，只选一个；按上次选中编号之后的下一个可用变体选取，到末尾回到组内编号最小的变体，上次选中编号跨请求保留。
5. 轮转组只有一个变体时每次都选它，游标不前进，也不报错；轮转组为空表示该区不参与轮转，与其他不参与轮转的区一起全部参与层计算。
6. 参与层计算的区按音高区间中心到请求音高的距离、以及调音偏差的绝对值计算权重，中心越近、偏差越小权重越大；归一后各层权重之和为一，同权重按区编号升序。
7. 单次请求参与的层数取配置上限与请求上限中更严格者；超出按权重降序、同权重按编号升序稳定舍弃多余层，舍弃后的层权重重新归一。
8. 请求音高恰好落在两个区间的端点重叠处时，两个区都参与，不按先登记者独占；区间为闭区间，下界与上界都算覆盖。
9. 选择结果带区表代次与各区的根音、调音偏差；返回的层集合是该次发声的快照，后续区表更新不得改动已经返回的结果。
10. 区表更新只影响后续请求；登记或整表替换成功都推进代次；同一请求编号再次提交返回原选择，不重复推进轮转游标，也不重复计入请求数，只计入重放计数。
11. 快照必须保留区表、代次、每个轮转组的上次选中编号与已发声请求的选择；恢复后同一请求不重复推进游标，新请求从快照记录的位置继续。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，区表、代次与游标保持不变。

硬约束：同一区表、同一请求与同一游标必须得到相同的层集合与权重，同权重按编号升序；单次请求的层数与区表条目都是硬上限，超限按规则舍弃或失败关闭；游标、代次与已发声选择必须随快照往返，恢复后不得重新分配或重复推进。

请交回两个重叠区在同一音高上的层数与权重和、轮转组连续三次请求的选中编号，以及区表替换前后旧请求快照的代次与区编号。

## 运行方式

```bash
go test ./...
```
