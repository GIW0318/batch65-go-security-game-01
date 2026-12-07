# batch65-go-game-av-05

模块路径：`gsb/batch65-go-game-av-05`
包名：`task`
实现文件：`karaoke_timing_allocator.go`
用例目录：`tests/`

## 题面

逐字高亮上线后，长句的最后一个字总比音乐晚一截，短句里权重很小的字又直接消失；把边界表打印出来才看到，整行时长除不尽时余数全堆在最后一字，最短驻留被忽略后还出现了时长为零甚至倒挂的字。范围是 gsb/batch65-go-game-av-05 的文件 karaoke_timing_allocator.go，包名 task，核心类型 KaraokeTimingAllocator，负责逐字权重归一、整数刻度分配、余数结转、最短驻留裁决以及边界表封存。

公开接口：NewKaraokeTimingAllocator(cfg TimingConfig) *KaraokeTimingAllocator；Config() TimingConfig；RegisterLine(spec LineSpec) (LineTiming, error)；ReplaceLines(lines []LineSpec) (int, error)；LookupLine(lineID string) (LineTiming, bool)；BoundaryAt(lineID string, index int) (int64, error)；CharAt(lineID string, ticks int64) (int, bool)；Generation() int；Stats() TimingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

1. 行编号必须非空，结束刻度必须大于开始刻度，权重序列非空且每个权重非负；不满足返回 ErrInvalidLine，行表不变。
2. 整行权重全为零时无法按权重分摊，整行退回整行显示，原因记为 zero-weights；单个权重为零的字仍占用一个最短驻留名额，只是不参与按权重分摊，也不从边界表中删除。
3. 逐字理想时长按字权重占整行权重之和的比例换算；每个字先取下整，剩余刻度按下标顺序逐字加一，直到用完，不全部堆到最后一个字，各字时长之和必须严格等于整行时长。
4. 每个字的时长不得低于 MinDwellTicks；被抬到最短驻留的字，多出的刻度从它后面的字按权重扣减，靠后的字再被抬升时继续向后扣减。
5. 某字被抬升后，后面可供扣减的权重之和为零，或扣减会让某个后续字变为负数时，整行放弃逐字高亮并退回整行显示，原因记为 min-dwell，不产生负时长字。
6. 单行字数受 MaxCharsPerLine 限制；超限的行整行退回显示，原因记为 char-limit，不裁剪权重继续分摊，也不丢掉这一行。
7. 行表总条目受 MaxLines 限制，超限返回 ErrLineTableFull，行表不变。
8. 相邻字共享边界：前字的结束刻度就是后字的开始刻度，不回退也不重叠；首字开始等于整行开始，末字结束等于整行结束。
9. 逐字边界表封存后不再变化；LookupLine 返回该行的完整快照，BoundaryAt 按字下标返回开始刻度，CharAt 返回该刻度所在字，刻度等于边界时归入后一个字；对整行退回的行调用 BoundaryAt 返回 ErrFallbackTiming，行不存在返回 ErrLineNotFound。
10. 同一行编号以完全相同的内容再次登记时返回已封存的边界表，不重复分摊，也不改变计数；内容不同则返回 ErrLineExists。
11. ReplaceLines 先校验并计算全部新行，任何一行不合法就整体拒绝并返回 ErrInvalidLine，旧行表与代次不变；全部合法才整体替换并推进代次。
12. 快照必须保留行表、代次、每行的边界表与分摊结果；恢复后同一行再次登记复用封存边界，不重新分摊。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，行表与代次保持不变。Stats 汇总行数、逐字行数、退回行数、字数与代次。

硬约束：同一权重表、同一起止与同一最短驻留必须产生逐字相同的边界时刻；单行字数与行表条目都是硬上限，超限整行退回或失败关闭；边界表、代次与分摊结果必须随快照往返，恢复后不得重新分摊。

请交回三个等权字在十个刻度上的逐字边界、极小权重字被抬到最短驻留后的完整时长序列，以及超限行退回整行时的原因与字数。

## 运行方式

```bash
go test ./...
```
