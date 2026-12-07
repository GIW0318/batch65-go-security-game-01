# batch65-go-safety-sys-06

模块路径：`gsb/batch65-go-safety-sys-06`
包名：`task`
实现文件：`sticky_dir_arbiter.go`
用例目录：`tests/`

## 题面

受限目录里非属主删掉了别人的目录项，改名只检查了源目录导致目标目录被越过，目标已有同名项时覆盖裁决被跳过，特权主体操作后归属记录被改写。范围是模块 `gsb/batch65-go-safety-sys-06` 的文件 `sticky_dir_arbiter.go`，包名 `task`，核心类型 `StickyDirArbiter`，负责受限删除标记的归属裁决与跨目录改名策略。

公开接口：NewStickyDirArbiter(cfg ArbiterConfig) *StickyDirArbiter；Config() ArbiterConfig；CreateDir(dirID, owner string, sticky bool) error；SetSticky(dirID string, sticky bool) error；SetWritable(dirID, subjectID string, writable bool) error；Dir(dirID string) (DirInfo, bool)；PutEntry(dirID, name, owner string) error；PutSymlink(dirID, name, owner, target string) error；Entry(dirID, name string) (EntryInfo, bool)；Delete(subject Subject, dirID, name string) (Verdict, error)；Rename(subject Subject, srcDir, name, dstDir, newName string) (Verdict, error)；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateDir 要求目录标识与属主非空，为空返回 ErrInvalidRequest，重复返回 ErrDirExists；sticky 决定该目录是否启用受限删除标记。
2. SetSticky 与 SetWritable 只作用于已存在目录，未知目录返回 ErrDirNotFound，主体标识为空返回 ErrInvalidRequest；写权限按目录与主体分别登记，未登记视为不可写。
3. PutEntry 要求名称与属主非空，为空返回 ErrInvalidRequest，同目录重名返回 ErrEntryExists；PutSymlink 额外要求目标非空（否则 ErrInvalidRequest），目录项记录链接标记与目标；Dir 与 Entry 对未知标识返回 false。
4. 不受限目录的删除只核对主体对该目录的写权限，未登记写权限返回 ErrDenied，目录项保持不变；成功返回 Steps 为 1。
5. 受限目录的删除允许目录属主、被操作项属主或特权主体；其他主体返回 ErrDenied，目录项与归属都不变；成功返回 Steps 为 1。
6. 受限目录的判定与主体是否同时具备多个身份无关，结论只取决于是否满足任一放行条件，同一输入重复裁决结论一致。
7. Delete 成功后目录项移除、Stats 的 Deletes 加一；拒绝时 Denials 加一；Dirs 与 Entries 为当前数量，Renames 为累计改名次数；两者都不改变目录属主与目录项归属记录。
8. Rename 先裁决源目录：受限时按目录属主、被移动项属主或特权放行，不受限时按写权限；未通过返回 ErrDenied 且源项保留；特权主体在删除与改名的全部裁决层都放行。
9. Rename 再核对目标目录写权限，未通过返回 ErrDenied；源目录已通过也不得留下任何改动。
10. 目标目录已存在同名项时追加第三次裁决：受限目标目录只允许目标目录属主、被覆盖项属主或特权主体；未通过返回 ErrDenied，源项与被覆盖项都保留。
11. 三次裁决全部通过才在同一临界区提交：源项移除、被覆盖项移除、源项以新名称进入目标目录并保留原属主与链接属性；成功返回 Verdict 的 Steps 为 2 或 3。
12. 单次改名需要的裁决层数超过 MaxAdjudicationSteps 时返回 ErrStepBudget，任何目录项都不改变，非正上限表示不限制；快照保留目录、属主、受限标记、目录项、写权限与计数，空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

需要给出确定结论的边界：调用者同时是目录属主与被操作项属主时直接放行并只计一次裁决；目标目录项为符号链接时，被覆盖项归属按链接自身的记录判定；受限标记在改名提交前被清除时，以提交时刻的标记为准。

硬约束：源目录裁决、目标目录裁决与目录项替换必须在同一临界区提交，任一失败都不得留下部分改动（原子性）；同一主体对同一目录项的裁决不随遍历顺序或重复调用变化（确定性）；单次改名涉及的裁决层数按配置封顶，超过上限必须整体失败（上限/预算）。

交回受限目录中三类主体的删除结论、目标目录拒绝时源项是否保留，以及覆盖改名的裁决层数。

## 运行方式

```bash
go test ./...
```
