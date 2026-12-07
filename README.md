# batch65-go-safety-sys-04

模块路径：`gsb/batch65-go-safety-sys-04`
包名：`task`
实现文件：`device_access_rule_chain.go`
用例目录：`tests/`

## 题面

同一设备先后命中允许与拒绝两条规则时结果反了，子组在父组新增规则后被连带改变，规则链替换过程中单次打开读到半新半旧的链。范围是模块 `gsb/batch65-go-safety-sys-04` 的文件 `device_access_rule_chain.go`，包名 `task`，核心类型 `DeviceAccessRuleChain`，负责设备访问权限的规则链排序裁决、子组继承快照与代际策略。

公开接口：NewDeviceAccessRuleChain(cfg AccessConfig) *DeviceAccessRuleChain；Config() AccessConfig；CreateGroup(groupID string) error；CreateSubgroup(parentGroupID, groupID string) error；AppendRule(groupID string, rule Rule) (int, error)；ReplaceChain(groupID string, rules []Rule) (int, error)；Rules(groupID string) ([]Rule, int, bool)；GroupInfo(groupID string) (GroupInfo, bool)；Groups() []string；Open(groupID string, dev DeviceRef) (Decision, error)；Stats() AccessStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateGroup 要求标识非空，重复返回 ErrGroupExists；新组代际从 1 开始，规则链为空；Groups 按创建顺序返回组标识。
2. CreateSubgroup 要求父组存在（否则 ErrGroupNotFound）、子标识非空且未占用；继承深度超过 MaxInheritDepth 返回 ErrDepthBudget；子组复制父组当前规则链作为继承快照，GroupInfo 的 Inherited 为快照前缀长度，此后父组变化不影响子组，子组代际独立从 1 开始。
3. AppendRule 校验规则：类型只能是 char、block 或通配符，主次设备号只能是非负整数或通配符，否则返回 ErrRuleInvalid；成功返回该规则在链中的下标。
4. 规则链长度达到 MaxRulesPerChain 返回 ErrRuleBudget；链中通配项数达到 MaxWildcards 返回 ErrWildcardBudget；非正配置表示不限制。
5. 子组追加允许规则时，若与继承快照中任一拒绝规则的设备集合相交，返回 ErrLoosenDenied 且链不变；追加拒绝规则不受此限，子组可以收紧。
6. 通配只在整段生效：类型通配匹配 char 与 block 两种类型，主设备号通配匹配任意主号，次设备号通配匹配任意次号，不做前缀或区间匹配。
7. Open 从链首逐条比对，以最后一条匹配规则为准；无匹配按默认拒绝处理，Decision 的 Matched 为 false 并计入 DefaultDenials。
8. Open 要求设备类型为 char 或 block、主次设备号非负，否则返回 ErrInvalidRequest；未知组返回 ErrGroupNotFound。
9. ReplaceChain 只对根组开放，子组调用返回 ErrReplaceSubgroup；新链整体生效并把代际加一，旧链不再参与任何裁决。
10. ReplaceChain 同样受单链规则数与通配项数上限约束，规则数超限返回 ErrRuleBudget，通配项数超限返回 ErrWildcardBudget，代际与旧链保持不变。
11. 单次 Open 只读取一个代际的完整链，替换与裁决互不穿插；Decision 的 Generation 指出本次裁决使用的代际；Stats 的 Groups、TotalRules、Opens、Allowed、Denied、DefaultDenials 为累计计数。
12. 快照保留全部组、继承深度、规则链、继承分界、代际与计数；恢复后继续按原代际递增，子组继承分界不丢失；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

需要给出确定结论的边界：同一设备同时被类型通配规则与具体设备号规则命中时，仍按链上靠后的一条裁决；父组后续新增拒绝不会波及子组已有快照；规则链为空时默认结论为拒绝，继承边界与根组一致。

硬约束：规则链代际替换与打开裁决绑定同一快照，单次打开不得混用两个代际（原子性）；以最后一条匹配规则为准，链上次序决定结果，同一输入重复裁决结论一致（顺序/确定性）；单链规则数、继承深度与通配项数分别封顶，达到上限必须失败关闭（上限/预算）。

交回同一设备在两条冲突规则下的最终结论、子组追加被拒前后的链长度，以及替换代际后单次打开使用的代际。

## 运行方式

```bash
go test ./...
```
