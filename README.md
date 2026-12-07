# batch65-go-safety-auth-02

模块路径：`gsb/batch65-go-safety-auth-02`
包名：`task`
实现文件：`factor_category_coverage.go`
用例目录：`tests/`

## 题面

认证因子的覆盖度计算在停用与移除后没有变化：同一枚通行密钥先登记成持有因子，又以同一材料登记成固有因子，覆盖度就从两类变成了三类；停用一枚知识因子后，覆盖度仍显示满足；最后删掉某一类里唯一的因子，账户依然停留在满足状态。根因是覆盖度按记录条数与上一次结论累加，而不是按类别重新计算。需要在模块 gsb/batch65-go-safety-auth-02 的文件 factor_category_coverage.go 中实现包名 task、核心类型 FactorCategoryCoverage 的因子类别覆盖：登记因子、启停因子、移除因子、按类别重算覆盖度并给出补强结论。

公开接口：NewFactorCategoryCoverage(cfg FactorCoverageConfig) *FactorCategoryCoverage；Config() FactorCoverageConfig；RegisterFactor(factor Factor) error；EnableFactor(factorID string) error；DisableFactor(factorID string) error；RemoveFactor(factorID string) error；Factor(factorID string) (Factor, bool)；FactorsInCategory(category string) []Factor；Coverage() CoverageReport；Status() string；Stats() FactorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. RegisterFactor 要求因子标识与材料指纹非空，类别只能是 knowledge、possession、inherence 之一；空值返回 ErrInvalidRequest，未知类别返回 ErrUnknownCategory。
2. 同一因子标识只能登记一次，重复登记返回 ErrFactorExists，且不能用第二次登记改写已固化的类别或材料指纹。
3. 类别在登记时固化；登记时按输入把因子记为可用或停用，停用的记录保留但不计入覆盖度。
4. EnableFactor 与 DisableFactor 只切换可用状态，不删除记录、不改类别；未知标识返回 ErrFactorNotFound；重复启停同一状态视为成功。
5. 同一材料指纹出现在多条记录中时只计一个类别，归属按登记顺序最早的那条记录决定，后续记录计入忽略重复数。
6. 覆盖度只按不同类别数计算；同一类别登记再多可用因子也不增加覆盖度。
7. Coverage 报告的类别按 knowledge、possession、inherence 的固定顺序列出，并同时返回参与计数的因子数与忽略的重复记录数。
8. 策略要求值 MinCategories 小于等于 0 时按 1 类处理；不同类别数达到要求即返回 satisfied，否则返回 needs_more，布尔结论与状态字符串必须一致。
9. RemoveFactor 删除记录后必须立即重算覆盖度；删除或停用某类别中唯一的因子后，若类别数低于要求，状态必须退回 needs_more，而不是保留上一次结论。
10. 移除不存在的因子返回 ErrFactorNotFound，同一因子第二次移除仍返回 ErrFactorNotFound；移除会使该材料指纹重新可用，后续登记的记录可以占用它。
11. Stats 报告已登记、可用、停用、不同材料指纹与重算次数，其中不同材料指纹按全部已登记记录计数；Snapshot 必须保留登记顺序、类别、材料指纹、可用状态与要求值，Restore 拒绝无法识别的载荷并返回 ErrBadSnapshot，失败时现有记录与状态保持不变。

硬约束：登记、启停、移除与覆盖度计算共用同一个互斥区，并发调用不得看到半更新的记录表（并发/原子）；登记顺序、类别、材料指纹、可用状态与要求值必须随快照往返，恢复后同一材料的归属不得改变（快照/恢复）；覆盖度只由当前可用记录与登记顺序决定，重复查询必须得到相同报告（确定性）；类别总数固定为三类，要求值超过 3 时永远无法满足，不得按记录条数虚增（上限/预算）。

请交回同一材料跨类别登记后的覆盖类别数、停用唯一因子前后的状态，以及恢复前后同一账号的覆盖结论。

## 运行方式

```bash
go test ./...
```
