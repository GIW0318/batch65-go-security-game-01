# batch65-go-safety-sys-01

模块路径：`gsb/batch65-go-safety-sys-01`
包名：`task`
实现文件：`landlock_ruleset_inheritance.go`
用例目录：`tests/`

## 题面

Landlock 规则集栈在追加第二层后出现了与预期相反的结果：旧层已经拒绝的写权限被新层重新放开，同一路径按层的声明顺序而不是最长匹配裁决，已生效的层还能被删除并把权限整体退回。更隐蔽的是，进程 exec 之后 no_new_privs 标记消失，后续加层全部失效，快照恢复又把层栈顺序和路径规则打乱。需要在模块 gsb/batch65-go-safety-sys-01 的文件 landlock_ruleset_inheritance.go 中实现包名 task、核心类型 LandlockRulesetInheritance 的 Landlock 规则集分层收窄：维护可叠加的层栈，按各层交集计算有效权限并按最长路径规则给出拒绝结论。

公开接口：NewLandlockRulesetInheritance(cfg LandlockConfig) *LandlockRulesetInheritance；Config() LandlockConfig；SetNoNewPrivs(enable bool) error；NoNewPrivs() bool；InstallLayer(id string, handled Access) (Layer, error)；AddPathRule(layerID, path string, access Access) error；Apply() (LandlockStats, error)；EffectiveHandled() Access；EffectiveAccess(path string) Access；Allowed(path string, access Access) bool；Layer(id string) (Layer, bool)；Layers() []Layer；DeleteLayer(id string) error；ReplaceLayer(id string, handled Access, rules []PathRule) (Layer, error)；Fork() *LandlockRulesetInheritance；Exec() error；Stats() LandlockStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. SetNoNewPrivs 首次开启后标记不可再关闭，重复开启幂等；标记未开启时 InstallLayer、AddPathRule、Apply 返回 ErrNoNewPrivs，失败路径不得改动层栈与路径规则。
2. InstallLayer 要求层标识非空且全栈唯一，handled access 非零；新层 handled 必须是已有各层 handled 交集的子集，超出返回 ErrWideningDenied 且有效权限不变；声明更少的 handled 合法，不自动继承旧层未声明的位。
3. 新层初始未生效；AddPathRule 只能写入未生效层，路径必须是绝对规范路径，access 非零且不得超出该层 handled，否则返回 ErrInvalidPath 或 ErrInvalidRequest；同层重复路径返回 ErrDuplicateRule。
4. Apply 要求标记已开启且存在未生效层，一次性把全部未生效层转为生效并返回统计；没有未生效层返回 ErrNoPendingLayer；生效后的层不可再改，删除或替换请求命中时返回 ErrLayerEffective。
5. 有效权限按已生效层逐层计算后取交集：每层先按最长匹配规则裁决，规则路径为目录时其后代路径继承该规则，匹配边界以斜杠分隔，根路径 "/" 匹配全部绝对路径；没有匹配规则的层授予零权限。
6. EffectiveAccess 返回最终交集，Allowed 仅在请求位全部被覆盖时返回 true；非法路径按零权限处理，不得回退到父规则、根规则或默认放行。
7. DeleteLayer 只能删除未生效层，成功删除后层栈与规则总数同步减少；未知层返回 ErrUnknownLayer。
8. ReplaceLayer 只能替换未生效层，替换后的 handled 仍须是下方层 handled 的子集，规则整体替换并重新校验；放宽或命中已生效层都失败关闭。
9. 层数与路径规则总数由配置封顶：达到 MaxLayers 再加层返回 ErrLayerLimit，规则总数超过 MaxRules 返回 ErrRuleLimit，超限时已有层与规则保持原样。
10. Fork 返回独立副本，继承层栈、handled、路径规则、no_new_privs 与统计，父子后续修改互不影响；Exec 保留标记、层栈与有效权限并累计次数，之后仍可在收窄方向继续加层。
11. Snapshot 与 Restore 必须往返保留层栈顺序、每层 handled 与规则、生效状态、标记与统计；Restore 对空载荷、无法解析、版本不符或破坏收窄链的数据返回 ErrBadSnapshot 且当前状态不变；同一层同一路径的并发安装只能有一个成功，其余返回 ErrDuplicateRule。

硬约束：同一层同一路径的并发安装与层栈更新必须原子完成，成功者唯一（并发/原子）；层栈、handled access、路径规则、no_new_privs 与统计必须随快照往返一致，恢复失败不得留下半更新状态（快照/恢复）；同一操作序列必须得到相同的有效权限、相同的拒绝结论与相同的统计计数（确定性）；层数与路径规则总数受配置封顶，超限一律失败关闭而不是截断（上限/预算）。

请交回新层尝试放宽旧层权限时返回的错误与有效权限、同一路径并发安装的成功数量，以及快照恢复前后同一路径的裁决结论。

## 运行方式

```bash
go test ./...
```
