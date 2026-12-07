# batch65-go-safety-auth-17

模块路径：`gsb/batch65-go-safety-auth-17`
包名：`task`
实现文件：`claim_consistency_matrix.go`
用例目录：`tests/`

## 题面

同一主体在令牌、用户信息与内省结果里给出的声明开始互相打架：字符串大小写不同被当成两个值，同一组权限换个顺序就被判为不一致，某个来源没有给出某项声明却被当成空值参与比较，核对结论时对时错。需要把多源声明按声明名收集、按值类型归一，再与唯一权威来源比较。在模块 gsb/batch65-go-safety-auth-17 的文件 claim_consistency_matrix.go 中实现包名 task、核心类型 ClaimConsistencyMatrix 的声明一致性矩阵：来源登记、声明登记、主体登记、声明提交、归一核对与冲突记录。

公开接口：NewClaimConsistencyMatrix(cfg ClaimMatrixConfig) *ClaimConsistencyMatrix；Config() ClaimMatrixConfig；RegisterSource(sourceID string) error；RegisterClaim(name string, kind ClaimKind, authority string) error；RegisterSubject(subjectID string) error；Submit(subjectID, sourceID string, claims map[string]string) error；Evaluate(subjectID string) (ClaimReport, error)；Lookup(subjectID string) (ClaimReport, bool)；SetAuthority(name, sourceID string) error；Stats() ClaimStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 来源标识与主体标识都必须非空；重复登记分别返回 ErrSourceExists 与 ErrSubjectExists，空值返回 ErrInvalidRequest。
2. 声明名必须非空，值类型只能是字符串、布尔、整数与列表四种，其他类型返回 ErrInvalidRequest；重复声明名返回 ErrClaimExists。
3. 声明登记时给出的权威来源如果非空，必须是已登记来源，否则返回 ErrSourceUnknown；权威来源允许暂时留空，但核对时会失败。
4. 提交要求主体与来源都已登记，未知主体返回 ErrSubjectUnknown，未知来源返回 ErrSourceUnknown；声明集合为空返回 ErrInvalidRequest。
5. 提交里出现未登记的声明名返回 ErrClaimUnknown；值无法按声明类型解析返回 ErrClaimMalformed，整次提交不写入任何声明。
6. 同一来源对同一声明重复提交按覆盖处理，只保留最后一次的值；不同来源的声明互不覆盖。
7. 字符串归一为去掉首尾空白并把字母折成小写；整数归一为十进制标准写法，去掉前导零与正号；布尔与字符串形式的同义值必须先归一，不能直接按字节比较；列表按元素去空白、去重后排序，元素顺序不同但集合相同必须视为一致。
8. 核对时逐声明比较：权威来源提供的值作为基准，其他已提供该声明的来源逐个比较，任一不等即记为一条冲突，整份报告判为不接受。
9. 某来源缺失声明时按未提供处理，不得视为空值参与比较；权威来源未提供某项声明时该项记为缺失，其他来源提供了同一项也不改变缺失结论。
10. 声明登记时权威来源为空，核对直接返回 ErrAuthorityMissing，不产生报告；SetAuthority 可补齐或更换权威来源，未知声明返回 ErrClaimUnknown，未知来源返回 ErrSourceUnknown。
11. 每个主体可保存的声明数量受 MaxClaimsPerSubject 限制，非正表示不限制；超出上限返回 ErrClaimBudget，且不写入任何一条，已有声明保持不变。
12. 快照必须保留来源、声明定义、主体、已提交的声明与计数器；恢复后核对结论与冲突记录保持一致。Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一主体同一来源的并发提交不得丢失任何一条不同声明的写入，最终报告必须看到全部声明（并发/原子）；声明定义、权威来源与已提交值必须随快照往返，恢复后不得把缺失声明当成空值（快照/恢复）；归一规则固定且不随来源变化，同一输入在任何提交顺序下得到同一归一值（确定性）；声明数量按主体计数并失败关闭（上限/预算）。

请交回同一组声明的归一值、冲突条目明细，以及权威来源缺失时的核对结论。

## 运行方式

```bash
go test ./...
```
