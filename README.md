# batch65-go-safety-vuln-01

模块路径：`gsb/batch65-go-safety-vuln-01`
包名：`task`
实现文件：`elf_segment_overlap_guard.go`
用例目录：`tests/`

## 题面

一个可执行镜像的头部声明了两段程序头，实际文件却只够放一段，载入前的防护没有拦住，解析器仍然返回了前半段信息；另一份镜像的两段文件范围部分重叠，虚址区间也互相覆盖，工具却照常列出了段表；节名索引指向字符串表之外时，输出里出现了空名字。这些都属于镜像校验漏洞。范围是模块 `gsb/batch65-go-safety-vuln-01` 的文件 `elf_segment_overlap_guard.go`，包名 `task`，核心类型 `ElfSegmentOverlapGuard`，负责文件头定位、程序头表校验、段范围重叠判定与节名字符串边界检查。

公开接口：NewElfSegmentOverlapGuard(cfg ElfConfig) *ElfSegmentOverlapGuard；Config() ElfConfig；Parse(image []byte) (SegmentReport, error)；Header(image []byte) (FileHeader, error)；SectionNames(image []byte) ([]SectionName, error)；ValidateSegment(seg Segment) error；ValidateSegments(segs []Segment) error；Stats() ElfStats；LastReject() (RejectInfo, bool)；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 文件头固定 64 字节，镜像短于 64 字节返回 ErrShortImage；魔数不是 7F 45 4C 46 返回 ErrBadMagic；类别不是 64 位或字节序不是小端返回 ErrUnsupported。
2. 程序头条目大小必须为 56，节头条目大小必须为 64；声明数量大于 0 而条目大小不符返回 ErrBadHeader；节名索引必须小于节数量，否则返回 ErrBadHeader。
3. 程序头数量超过 MaxProgramHeaders 返回 ErrHeaderBudget，节数量超过 MaxSections 返回 ErrSectionBudget；两者都在读取表之前裁决。
4. 程序头表与节头表必须整体落在文件内：表偏移加上数量乘条目大小不得超出文件长度，也不得发生乘法或加法回绕，否则返回 ErrTableOutOfRange。
5. 每个段的文件偏移与文件大小之和不得回绕且不得超出文件长度，否则返回 ErrSegmentOutOfRange；虚址与内存大小之和不得回绕，否则返回 ErrVaddrWrap。
6. 可加载段的文件大小不得超过内存大小，否则返回 ErrSegmentSize；可加载段的虚址与文件偏移都必须按 PageSize 对齐。
7. 可加载段的 p_align 大于 1 时必须是 2 的幂，且虚址与文件偏移对 p_align 取模必须相等，否则返回 ErrSegmentAlign；非可加载段不参与页对齐与大小关系检查。
8. 任意两段的文件范围只要都非空就不得相交，否则返回 ErrSegmentOverlap；零长度段不参与文件范围重叠判定。
9. 可加载段的虚址范围只要都非空就不得相交，否则返回 ErrVaddrOverlap；内存大小超出文件大小的部分只计入虚址范围，不写入任何文件范围。
10. 节名字符串表的偏移与长度必须落在文件内，长度超过 MaxStrTabLen 返回 ErrStrTabBudget，越出文件返回 ErrSectionName；每个节名必须从索引位置起在表内遇到零字节，否则返回 ErrSectionName，索引不小于表长同样返回 ErrSectionName。
11. Parse 只有在全部检查通过后才返回完整段表与节名；任一检查失败即整体拒绝，返回零值报告，不暴露部分段或部分名字；LastReject 记录拒绝原因与对象序号，成功解析清空它。
12. 同一镜像重复解析必须得到相同段集合与相同拒绝原因；Snapshot 保留上限、计数与最近拒绝；Restore 拒绝空载荷、无法识别或版本不符的载荷并保持现有状态。

硬约束：全部校验通过前不返回任何段，失败整体拒绝并保持零值报告（原子）；同一镜像重复解析得到相同段集合、相同顺序与相同拒绝原因（确定性）；程序头数量、节数量、字符串表长度与段范围都按上限失败关闭（上限）。拒绝不得暴露半个段表。

请交回被拒绝镜像的拒绝原因与序号、可加载段的文件与虚址范围清单，以及节名解码结果。

## 运行方式

```bash
go test ./...
```
