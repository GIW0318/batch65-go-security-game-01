# batch65-go-safety-sys-02

模块路径：`gsb/batch65-go-safety-sys-02`
包名：`task`
实现文件：`umask_creation_arbiter.go`
用例目录：`tests/`

## 题面

新建文件返回的权限与请求值、目录默认项对不上：去掉创建掩码后的位又被默认访问控制项加了回来，特权路径创建的宽松模式没有按登记值收窄，派生出的进程修改掩码后父进程的掩码也跟着变了。范围是模块 `gsb/batch65-go-safety-sys-02` 的文件 `umask_creation_arbiter.go`，包名 `task`，核心类型 `UmaskCreationArbiter`，负责创建掩码继承、默认访问控制项交集与特权固定掩码。

公开接口：NewUmaskCreationArbiter(cfg MaskConfig) *UmaskCreationArbiter；Config() MaskConfig；CreateRoot(processID string, mask uint32) error；CreateDir(dirID string) error；SetMask(processID string, mask uint32) error；MaskOf(processID string) (uint32, bool)；Derive(parentID, childID string) error；ResetPrivileged(processID string) (uint32, error)；SetDefaultACL(dirID string, mask uint32) error；DefaultACL(dirID string) (uint32, bool)；MarkRestricted(dirID string) error；Create(req CreateRequest) (CreatedFile, error)；Stats() UmaskStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateRoot 要求进程标识非空、掩码只含权限位（否则 ErrInvalidMode）；重复返回 ErrProcessExists，进程数超过 MaxProcesses 返回 ErrProcessBudget；CreateDir 重复返回 ErrDirExists。
2. SetMask 只改指定进程，掩码超范围返回 ErrInvalidMode；MaskOf 对未知进程返回 false；未知进程改掩码返回 ErrProcessNotFound。
3. Derive 让子进程按快照继承父进程当前掩码；子进程后续 SetMask 不影响父进程；子标识重复返回 ErrProcessExists，父进程未知返回 ErrProcessNotFound。
4. ResetPrivileged 把指定进程的掩码强制恢复为登记表中的固定掩码并返回该值；未知进程返回 ErrProcessNotFound；父进程掩码不变。
5. SetDefaultACL 为目录登记默认访问控制项掩码，超范围返回 ErrInvalidMode，未知目录返回 ErrDirNotFound，重复登记覆盖旧值；DefaultACL 对未登记目录返回 false。
6. MarkRestricted 给目录加受限标记，未知目录返回 ErrDirNotFound；受限标记只影响后续创建。
7. Create 要求进程、目录、名称非空，任一为空返回 ErrInvalidRequest；未知进程返回 ErrProcessNotFound，未知目录返回 ErrDirNotFound，模式超出权限位返回 ErrInvalidMode。
8. 求值先做请求模式去掉创建掩码中的位，再与目录默认项掩码取交集，两步只清除不置位，最终模式必须是请求模式的子集；特权创建用固定掩码替换第一步并忽略进程自带掩码，第二步仍与默认项取交集。
9. 最终模式没有任何权限位返回 ErrEmptyMode；受限目录下最终模式含组可写或其他可写位返回 ErrRestrictedWrite，且不产生创建记录。
10. 成功创建返回请求模式、最终模式、特权标记与创建序号，序号从 1 递增；Stats 的 Created 累计成功次数，Rejected 只累计进入求值后被拒绝的次数，输入校验失败不计。
11. 快照必须保留全部进程掩码、派生关系、目录默认项、受限标记、固定掩码与计数；恢复后继续按原掩码求值，序号不回到 1；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

需要给出确定结论的边界：默认访问控制项缺失时只按创建掩码求值；受限标记与组可写位同时出现时，以两步求值后的模式为准；特权固定掩码与请求模式完全无交集时按模式为空拒绝。

硬约束：掩码求值与默认项读取必须在同一临界区完成，创建结果要么完全按旧值要么完全按新值（原子性）；掩码随派生进程按快照继承，父子进程相互隔离，恢复后仍保持各自快照（快照/恢复）；模式位在求值过程中只减不增，任何路径都不得置位（单调）。

交回父子进程的掩码差异、特权创建前后的最终模式，以及受限目录拒绝的累计次数。

## 运行方式

```bash
go test ./...
```
