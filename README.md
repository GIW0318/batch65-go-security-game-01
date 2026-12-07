# batch65-go-safety-vuln-02

模块路径：`gsb/batch65-go-safety-vuln-02`
包名：`task`
实现文件：`pdf_xref_stream_guard.go`
用例目录：`tests/`

## 题面

一份增量更新的文档里，最新交叉引用节把某个对象标为自由，旧节却仍能查到它；压缩对象的序号比对象流声明的对象数还大，寻址结果却返回了空记录；交叉引用节的偏移指到文件之外，防护逻辑仍然继续向前回退，攻击者可以借此让阅读器读到错误的对象。范围是模块 `gsb/batch65-go-safety-vuln-02` 的文件 `pdf_xref_stream_guard.go`，包名 `task`，核心类型 `PdfXrefStreamGuard`，负责尾部起始标记定位、节链回退、对象寻址与增量覆盖。

公开接口：NewPdfXrefStreamGuard(cfg XrefConfig) *PdfXrefStreamGuard；Config() XrefConfig；ReadStartMarker(data []byte) (uint64, error)；Parse(data []byte) (XrefReport, error)；Resolve(number uint64) (ObjectRef, bool)；Objects() []ObjectRef；Sections() []XrefSection；Generation() int；Stats() XrefStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. ReadStartMarker 只在文件末尾 1024 字节内查找 startxref，找不到返回 ErrNoStartMarker；关键字之后必须跟十进制偏移并以 %%EOF 结束，否则返回 ErrBadStartMarker。
2. 最新节偏移必须落在文件内且其后至少容纳 36 字节节头，否则返回 ErrSectionOutOfRange；节头魔数不是 XRS1 返回 ErrBadSection。
3. 每个字段宽度必须在 1 到 8 之间，否则返回 ErrBadWidths；流长度必须恰好等于对象数乘以三个字段宽度之和，否则返回 ErrStreamLength。
4. 流长度超过 MaxStreamLen、声明的对象流数超过 MaxObjectStreams 返回 ErrStreamBudget；节链长度超过 MaxSections 返回 ErrSectionBudget；可见对象数超过 MaxObjects 返回 ErrObjectBudget。
5. 节链只允许向更早的节回退：前驱偏移大于或等于当前偏移时，等于当前偏移返回 ErrChainSelf，大于当前偏移返回 ErrChainBackward；前驱指向文件之外或节头不完整返回 ErrSectionOutOfRange。
6. 记录类型只接受 0、1、2，其他值返回 ErrBadEntryType；类型 1 的对象偏移不得超出文件长度，否则返回 ErrObjectOutOfRange。
7. 类型 2 的对象流编号必须在本节声明的对象流目录中，否则返回 ErrStreamUnknown；序号必须小于该对象流声明的对象数，否则返回 ErrStreamIndex。
8. 目录中声明的每个对象流编号，都必须在合并后的对象表中存在一条类型 1 的记录，否则返回 ErrStreamUnknown；声明与记录不一致不得放过。
9. 同一对象号在多个节出现时以最新一节为准，旧节不得覆盖最新节；只有类型 0 的显式记录才算删除标记。
10. 对象流序号从零开始计数，区间为 0 到对象数减一；解析后 Resolve 只返回可见对象，Objects 按对象号升序返回副本。
11. Parse 只有在整条链和全部记录都通过后才替换索引；任一检查失败整体拒绝，保留上一次成功索引不变并增加拒绝计数；Sections 按最新到最旧返回。
12. Snapshot 保留上限、节链、可见对象、最近一次成功索引与计数；Restore 拒绝空载荷、无法识别或版本不符的载荷并保持现有状态，恢复后 Generation 从保留值继续递增。

硬约束：对象寻址结果与节链解析绑定同一快照，并发解析与寻址只能看到替换前或替换后的完整索引（原子）；节链偏移必须严格递减，不允许自指与循环（顺序）；节数、对象流数、单流长度与对象数都按上限失败关闭（上限）。拒绝不得覆盖上一次成功索引。

请交回节链各段的偏移与对象区间、合并后各对象的归属节，以及压缩对象两级寻址的结果。

## 运行方式

```bash
go test ./...
```
