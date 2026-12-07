# batch65-go-game-dev-16

模块路径：`gsb/batch65-go-game-dev-16`
包名：`task`
实现文件：`haggle_bargain_arbiter.go`
用例目录：`tests/`

## 题面

多轮议价在交易收尾时暴露出价格错乱：同一会话已经确认的成交价又被下一轮还价改写，商人的让步阶梯在低报价下继续下滑并跌破底价；耐心耗尽后会话还能被重新打开，同一会话甚至写出两份订单。需要在模块 gsb/batch65-go-game-dev-16 的文件 haggle_bargain_arbiter.go 中，以包名 task 实现核心类型 HaggleBargainArbiter，管好报价阶梯、耐心预算与成交锁定。

公开接口：NewHaggleBargainArbiter(cfg HaggleConfig) *HaggleBargainArbiter；Config() HaggleConfig；OpenSession(sessionID string, spec HaggleSpec) error；Session(sessionID string) (HaggleSessionState, bool)；SubmitOffer(sessionID string, seq int, offer int) (OfferAck, error)；SettleRound(sessionID string) (RoundVerdict, error)；Ask(sessionID string) (int, bool)；Ladder(sessionID string) ([]int, bool)；Patience(sessionID string) (int, bool)；Deal(sessionID string) (HaggleOrder, bool)；Stats() HaggleStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 会话标识不能为空，初始报价必须为正且不低于底价，轮数预算与耐心预算都必须为正，否则分别返回 ErrInvalidRequest 或 ErrInvalidConfig；重复打开同一标识返回 ErrSessionExists。
2. 报价阶梯从初始报价起记录每一次被接受的让步，底价是阶梯的硬下界；任何一轮让步都不能把当前报价压到低于底价。
3. 每轮让步幅度从配置的基准步长开始，随已让步轮次按衰减值递减，且不得小于配置的最小步长。
4. 玩家提交还价必须带正序号与正报价；未知会话返回 ErrSessionNotFound，非法输入返回 ErrInvalidRequest。
5. 同一轮内允许重复提交，序号更大的还价覆盖先前还价，只有最后一次有效；序号不大于已记录序号的提交返回 ErrStaleOffer，且不改变耐心、阶梯与轮次。
6. 结算一轮时若没有待处理还价返回 ErrNoPendingOffer，且不消耗轮次预算；每结算一轮消耗一点耐心。
7. 还价达到或超过当前报价即成交，成交价固定为当前报价而不是玩家报价，订单标识固定为会话标识加 #1，轮次取成交轮次，只写一份订单。
8. 还价落在底价与当前报价之间时商人按让步阶梯下调报价，并把新报价追加进阶梯；还价低于底价时本轮不产生让步。
9. 耐心耗尽或轮数预算用尽时会话关闭，返回的判定标记 Closed，此后该会话不再接受还价，也不能以同一标识重新打开，更不再产生订单。
10. 已成交会话的订单价格、订单标识与轮次保持不变；重复读取 Deal 返回同一份订单，再次还价返回 ErrAlreadyDealt 且价格不变，Ask 返回成交时的报价。
11. 快照必须保存配置、每个会话的报价、阶梯、轮次、耐心、待处理还价与订单，恢复后能从原状态继续结算；恢复不得改变已记录的耐心与阶梯。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有会话不变；Config 返回构造时的让步策略。

硬约束：成交价写入、耐心扣减与阶梯更新必须在同一步完成，同一会话只能产生一份订单（原子性）；同一轮多次还价按序号取最后一次，恢复后的轮次与订单标识不得回退（幂等/顺序）；让步轮数、单轮让步下限、耐心总预算与轮数上限都必须有界，越界时失败关闭（上限/预算）；同一会话的报价只由初始报价、底价与已接受还价决定，任何调用顺序都得到相同阶梯（确定性）。

请交回一份会话的完整报价阶梯、成交订单价格，以及耐心耗尽时的关闭结论。

## 运行方式

```bash
go test ./...
```
