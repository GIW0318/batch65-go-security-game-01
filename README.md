# batch65-go-game-dev-13

模块路径：`gsb/batch65-go-game-dev-13`
包名：`task`
实现文件：`rematch_request_arbiter.go`
用例目录：`tests/`

## 题面

结算后的重赛连续出现三类席位错乱：一队在确认人数不足时仍然开了新局，上一局的席位被整队搬进新局；同一名玩家重复提交确认，该队计数被加了两次；还有一次补位席玩家被算进原队确认人数，导致原队实际在线人数不足也能通过。重赛请求、席位继承与逐队确认散落在多个独立标志上，任何一次失败都会留下半个新局。需要在模块 gsb/batch65-go-game-dev-13 的文件 rematch_request_arbiter.go 中实现包名 task、核心类型 RematchRequestArbiter 的重赛裁决：结算登记、重赛请求、逐队确认、补位席、保留帧到期作废与新局加载。

公开接口：NewRematchRequestArbiter(cfg ArbiterConfig) *RematchRequestArbiter；Config() ArbiterConfig；LoadSettlement(s Settlement) error；Settlement(matchID string) (Settlement, bool)；Request(req RematchRequest) (RematchState, error)；Confirm(requestID, playerID string) (RematchState, error)；Leave(requestID, playerID string) error；JoinSubstitute(requestID, teamID, playerID string) error；AdvanceFrame(frame int) []RematchState；Start(requestID string) (MatchPlan, error)；Lookup(requestID string) (RematchState, bool)；Seats(requestID string) (SeatTable, bool)；Snapshot() ([]byte, error)；Restore(data []byte) error；Stats() ArbiterStats。

需要落地的行为：
1. 结算登记要求对局标识非空、结算帧非负、恰好两队、队标识互不相同、每队至少一名成员、玩家不跨队重复、位置号非负且队内不重复，否则返回 ErrInvalidRequest；重复对局返回 ErrMatchExists。
2. 重赛请求要求结算已登记、请求号非空、请求帧非负、发起队属于该结算，否则分别返回 ErrNoSettlement、ErrInvalidRequest、ErrTeamNotFound；重复请求号返回 ErrRequestExists。
3. 保留帧必须为正、单队确认人数下限至少为 1、补位席上限非负，否则请求返回 ErrInvalidConfig；某队继承人数低于确认下限时返回 ErrRosterTooSmall。
4. 请求创建后进入请求中，按上一局整队继承成员与位置，保留到期帧等于请求帧加保留帧数；每队确认计数从 0 开始。
5. Confirm 只接受该队继承成员，非成员返回 ErrNotRosterMember；同一玩家重复确认只计一次；未知请求返回 ErrRequestNotFound。
6. 每队确认人数达到下限时该队完成确认；两队都完成时整次请求进入已确认，只记一次确认完成。
7. 确认期间成员离开时从该队继承名单移除，该队确认计数回退；移除后人数低于下限则回到请求中，已确认状态不得继续保持。
8. 确认期间新加入者只能进入补位席，且必须指定所属队；补位席总数受 SubstituteSeats 限制，超出返回 ErrSubstituteFull，同一玩家重复加入视为成功。
9. 补位席玩家不参与原队确认计数，也不占用原队席位；补位席玩家在席位表中标记为补位且位置号为 -1。
10. AdvanceFrame 只处理到期请求：请求仍处于请求中且帧号达到保留到期帧时整次作废并释放席位，返回状态变化；已确认的请求不因到期作废。
11. Start 要求请求处于已确认，否则按状态返回 ErrNotConfirmed 或 ErrRequestVoided；加载成功返回沿用上一局阵营与位置的计划，补位席并入所属队，已开始再次加载返回 ErrAlreadyStarted。
12. 已作废请求不保留上一局阵营，席位查询返回 false；Stats 返回结算数、请求数、确认完成数、已开始数、已作废数、补位人数与拒绝次数；Snapshot 与 Restore 必须保留结算、请求、逐队确认、补位席、到期帧与阶段。

硬约束：全部队伍确认与席位继承提交在同一步完成，任一步失败不得留下可加载的新局（并发/原子）；同一请求号只生效一次，同一玩家确认按标识去重，重复提交返回原状态（幂等/顺序）；保留帧数、补位席位数与单队确认人数下限都受约束，超出即失败关闭（上限/预算）；确认结果只由继承名单、确认玩家与帧号决定，同一输入在任何调用顺序下一致（确定性）。

请交回一队确认不足时到期后的处理结果、同一玩家重复确认后的两队计数，以及补位席满后的再次加入结果。

## 运行方式

```bash
go test ./...
```
