# batch65-go-safety-vuln-06

模块路径：`gsb/batch65-go-safety-vuln-06`
包名：`task`
实现文件：`path_search_guard.go`
用例目录：`tests/`

## 题面

<!--PROMPT_START-->
命令解析给出的候选与预期不一致：相对目录和组可写目录中的同名文件仍被选中，受限目录只核对了可执行位没核对属主，目录身份变化后旧解析结果继续被复用。排查时只能逐个目录手工比对，执行入口可能落到被替换的候选上，绕过既有防护，属于路径劫持与权限提升面。范围是 gsb/batch65-go-safety-vuln-06 的 path_search_guard.go，包名 task，核心类型 PathSearchGuard，负责搜索路径登记、目录与文件登记、候选核对、缓存代际与跳过记录。

公开接口：NewPathSearchGuard(cfg PathSearchConfig) *PathSearchGuard；Config() PathSearchConfig；SetSearchPath(entries []string) error；SearchPath() []string；RegisterDirectory(path, identity, owner string, groupWritable, restricted bool) error；RegisterFile(dirPath, name, owner string, executable bool) error；SetExecutable(dirPath, name string, executable bool) error；SetDirectoryIdentity(path, identity string) error；Resolve(command string) (ResolveResult, error)；Lookup(command string) (ResolveResult, bool)；Generation() int；CacheSize() int；InvalidateCache() error；Stats() ResolveStats。

需要落地的行为：
1. 命令为空或含空字节返回 ErrBadCommand；含斜杠时只按给出的路径解析，不写缓存，命中返回目录序号负一，未登记返回 ErrNotFound，不可执行返回 ErrNotExecutable。
2. 不含斜杠时按搜索路径逐目录拼接，命中第一个合格候选即返回；拼接为目录、斜杠与文件名，目录与文件名之间只补一个斜杠。
3. 空串、相对目录、未登记目录与组可写目录条目一律跳过并记入结果；同一目录重复出现时每条各自记录一次，不合并，跳过记录保留目录路径与原因字段。
4. 命中后核对可执行位与属主；受限目录要求属主等于特权主体，属主核对以文件登记信息为准，不符按跳过，不可执行也按跳过处理；候选核对后被替换时本次仍按已核对结果生效，下次重新核对。
5. 可执行位可后续修改，修改后下一次解析看到新状态，可执行位被清除的文件不再作为命中；文件登记、可执行位修改、身份变化、路径变化与显式作废都清除缓存并推进代际；代际只增不减。
6. 缓存以命令为键，只保存命中的路径与代际，首次解析未命中，再次解析同一命令命中，路径与代际与首次一致，代际从一算起。
7. 缓存条目数受上限约束，达到上限后新结果不再写入，已有条目保留，仍可正常解析，CacheSize 不超过上限。
8. 搜索路径条目数与单条路径长度超限时分别返回 ErrSearchLimit 与 ErrPathLimit，原搜索路径与代际不变。
9. Stats 统计成功解析数、命中数、未命中数、跳过次数与失败次数，失败次数包含被拒绝的解析请求；Lookup 只查缓存不触发搜索。
10. 同一搜索路径、同一目录身份集合与同一命令须得到同一结果；解析失败不留下部分候选或半写入缓存。

硬约束：身份核对、代际推进与缓存写入在同一临界区完成（原子与并发安全）；搜索路径与目录身份集合决定代际，同一输入得到同一结果（确定性）；条目数、缓存数与单条路径长度封顶（上限）。

请交回被跳过目录的序号与原因归类、身份变化前后的缓存命中对照，以及缓存达到上限后的条目数与命中结论。
<!--PROMPT_END-->

## 运行方式

```bash
go test ./...
```
