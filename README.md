# batch65-go-safety-vuln-09

模块路径：`gsb/batch65-go-safety-vuln-09`
包名：`task`
实现文件：`lockfile_integrity_guard.go`
用例目录：`tests/`

## 题面

某次依赖同步后安装结果与锁定文件对不上：闭包只有三个模块，锁定文件却多出一条早已停止维护的条目，安装器照样装出不一致的版本；另一次闭包缺了传递依赖的条目，校验直到安装阶段才失败；同一模块路径两个版本并存时，结论还随遍历顺序变化。漏洞在于多余条目被静默忽略、缺失条目没有提前拦截，防护必须落在闭包层面，并留下可审计的拒绝原因。范围是 gsb/batch65-go-safety-vuln-09 的 lockfile_integrity_guard.go，包名 task，核心类型 LockfileIntegrityGuard，负责登记锁定条目、声明依赖边、重算摘要、展开闭包并给出可安装条目。

公开接口：NewLockfileIntegrityGuard(cfg LockfileConfig) *LockfileIntegrityGuard；Config() LockfileConfig；AddLockEntry(entry LockEntry) error；RemoveLockEntry(path, version string) error；LockEntries() []LockEntry；SetRoots(roots []LockRef) error；AddRequirement(parent, child LockRef) error；AddReplace(from, to LockRef) error；AddArtifact(path, version, content string) error；DigestFor(path, version, content string) string；Verify() (VerifyReport, error)；InstallableEntries() ([]LockEntry, error)；Snapshot() ([]byte, error)；Restore(data []byte) error；Stats() GuardStats。

需要落地的行为：
1. 锁定条目以模块路径与版本为键，路径或版本为空返回 ErrInvalidRequest；摘要长度超过 MaxDigestLength 返回 ErrDigestLength；同一键登记两次返回 ErrDuplicateEntry；已登记条目数达到 MaxLockEntries 后继续新增返回 ErrEntryBudget。
2. SetRoots 声明直接依赖，空列表或空路径返回 ErrInvalidRequest；AddRequirement 登记父到子的需求边，两端都必须非空，重复需求边只保留一条；AddReplace 把某个来源引用改指到另一个模块路径与版本。
3. AddArtifact 保存模块内容供摘要重算；锁定条目、根、需求边、替换与制品的任何变更都使已有校验结论立即失效。
4. Verify 从直接依赖出发展开传递闭包，直接依赖为第 0 层；闭包内每个节点都必须在锁定文件中有条目，缺失返回 ErrMissingEntry，缺失判定先于制品与摘要比对；展开深度超过 MaxClosureDepth 返回 ErrDepthBudget。
5. 锁定文件中不属于闭包的条目视为多余，返回 ErrExtraEntry，不得先剔除再放行；多余条目在摘要比对之前判定，报告中的 Extras 给出多余条数。
6. 闭包内每个节点必须有制品内容，缺失返回 ErrNoArtifact；条目摘要必须与按模块路径、版本与内容重新计算的值一致，不一致返回 ErrDigestMismatch；摘要与路径和版本绑定，换了版本即使内容相同也不匹配。
7. 同一模块路径的多条版本条目并存时，闭包内只采用需求边明确要求的版本，未被要求的版本不得因登记靠前或排序靠前而被选中；两个版本同时被闭包引用属于冲突，返回 ErrVersionConflict；只有一个版本被引用时，另一个版本的条目按多余条目处理。
8. 条目摘要为空时即使来源标识齐全也不可用，来源标识只是提示，不能替代摘要，不参与摘要比对。
9. 替换指令生效后按替换目标展开闭包；被替换的来源不再被任何需求引用时按多余条目处理，仍被其他需求引用时继续参与闭包比对。
10. 校验通过后 InstallableEntries 按路径与版本排序返回闭包内条目；未通过或结论已失效时返回 ErrNotVerified，不得返回部分条目。
11. 快照保留条目、根、需求边、替换、制品与校验结论；恢复后的结论不得直接沿用，必须重新校验；恢复失败返回 ErrBadSnapshot，现有内容与结论保持不变。

硬约束：闭包展开与条目比对与遍历顺序无关，同一输入给出相同的条目顺序与多余计数（确定性）；校验通过前不返回任何可安装条目，校验结论与可安装集合在同一临界区提交，并发校验不得看到部分闭包（原子性）；闭包深度、条目数与单条目摘要长度都必须封顶，达到上限即失败关闭（上限）。

请交回闭包缺失与多余条目各自的拒绝结果、摘要绑定路径与版本的比对结论，以及快照恢复后重新校验得到的条目数。

## 运行方式

```bash
go test ./...
```
