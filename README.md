# batch65-go-game-other-01

模块路径：`gsb/batch65-go-game-other-01`
包名：`task`
实现文件：`mentor_contract_registry.go`
用例目录：`tests/`

## 题面

新赛季开放后，带教关系出现三类错乱：段位差明显不够的申请也结成了契约并占掉了师父的名额；徒弟出师后师父的名额仍然被占着，无法接收新的徒弟；解除契约后的同一对师徒在冷却期内又立刻重新结契。另有一名徒弟同时出现在两位师父名下，出师记录也被后来的解除操作覆盖。

范围是模块 gsb/batch65-go-game-other-01 的文件 mentor_contract_registry.go，包名 task，核心类型 MentorContractRegistry，负责登记段位、校验段位差与带教名额后结成契约、处理出师与解除、维护解除冷却与永久出师记录。

公开接口：NewMentorContractRegistry(cfg MentorConfig) *MentorContractRegistry；Config() MentorConfig；SetRank(playerID string, rank int) error；Rank(playerID string) (int, bool)；Apply(req ContractRequest) (Contract, error)；Dissolve(contractID, actorID string, frame int64) (Contract, error)；CompleteTraining(apprenticeID string, frame int64) (Contract, error)；Contract(contractID string) (Contract, bool)；ActiveContractOf(apprenticeID string) (Contract, bool)；ApprenticesOf(mentorID string) []string；Graduations(mentorID string) []Contract；Stats() MentorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 段位必须为非负整数；玩家标识为空返回 ErrInvalidPlayer，段位为负返回 ErrInvalidRank；未登记段位的玩家参与结契返回 ErrRankUnknown。
2. 结契要求师父段位减去徒弟段位不小于最小段位差，正好相等允许；不足返回 ErrRankGap，且不产生契约。
3. 同一师父同时带教的人数不得超过带教名额；已满返回 ErrMentorQuota，不改变任何名额。
4. 同一徒弟同时只能有一位师父；已有带教中的契约返回 ErrApprenticeBusy；师父与徒弟为同一人返回 ErrInvalidRequest。
5. 同一请求编号重复提交只生效一次，返回首次结成的契约且不改变状态；同一请求编号携带不同师父或徒弟返回 ErrRequestReused。
6. 契约编号按结成顺序从 c-1 开始递增，编号计数器必须随快照往返，恢复后不得重发旧编号。
7. 解除只能由契约中的师父或徒弟发起；第三方发起返回 ErrNotParty，契约编号不存在返回 ErrContractNotFound，已出师或已解除的契约返回 ErrContractFinished。
8. 解除成功后契约进入已解除，记录结束帧并释放师父名额；同一对师徒从解除帧起进入冷却，冷却帧数内再次结契返回 ErrCooldown，冷却只约束这一对。
9. 完成带教条件后徒弟自动出师：契约转为已出师并记录结束帧，师父名额立即释放，出师记录永久保留且不可回退。
10. 已出师的契约不能再解除、不能重复出师，任何尝试都返回 ErrContractFinished 且状态不变。
11. 快照保存段位、全部契约、请求编号索引、冷却起点、出师记录与编号计数器；恢复后冷却判定、名额占用与编号递增必须与快照前一致。
12. 空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；统计返回契约数、带教中、已出师、已解除与冷却记录数。

硬约束：契约结成与师父名额占用、徒弟唯一性判定必须在同一步完成，并发提交同一请求只能产生一份契约（并发/原子）；同一请求编号只生效一次，同一徒弟同时只有一位师父（幂等/顺序）；师父带教名额、最小段位差与解除冷却帧数都是硬上限（上限/预算）；解除冷却起点、出师记录与编号计数器必须随快照往返（快照/恢复）。

请交回段位差不足与名额已满两种拒绝后的名额计数、出师与解除各自的名额释放结果，以及冷却期内同一对师徒的拒绝帧号。

## 运行方式

```bash
go test ./...
```
