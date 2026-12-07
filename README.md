# batch65-go-safety-auth-07

模块路径：`gsb/batch65-go-safety-auth-07`
包名：`task`
实现文件：`duty_conflict_closure.go`
用例目录：`tests/`

## 题面

职责分离的冲突闭包没有算清。两条职责在直接冲突表里没有连线，经中间职责可达，系统仍然放行，直到有人把三条职责摆在一起才发现；另一处是豁免登记只写了主体和截止步，没有写具体职责对，导致该主体名下所有职责都绕过了判定；还有撤销一条职责后，旧结果仍被沿用，新的授予继续按过期闭包判定。范围是模块 gsb/batch65-go-safety-auth-07 的文件 duty_conflict_closure.go，包名 task，核心类型 DutyConflictClosure，负责登记职责、声明冲突边、按传递闭包判定授予、按职责对登记豁免、撤销后重算以及快照恢复。

公开接口：NewDutyConflictClosure(cfg DutyClosureConfig) *DutyConflictClosure；Config() DutyClosureConfig；SetStep(step int64) error；CurrentStep() int64；AddDuty(dutyID string) error；DeclareConflict(dutyA, dutyB string) error；GraphGeneration() int；Grant(subjectID, dutyID string) (GrantResult, error)；Revoke(subjectID, dutyID string) error；Duties(subjectID string) ([]string, error)；Exempt(subjectID, dutyA, dutyB string, untilStep int64) (Exemption, error)；Conflicts(subjectID string) (ConflictReport, error)；Stats() DutyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 职责标识非空，重复登记返回 ErrDutyExists；登记新职责或新冲突边都会让图代际加一，重复声明同一条冲突边按无向边视为成功且不再加代际。
2. DeclareConflict 的两端必须是已登记职责，否则返回 ErrDutyNotFound；两端相同返回 ErrInvalidRequest；A 对 B 与 B 对 A 是同一条边。
3. Grant 要求主体与职责标识非空，职责未登记返回 ErrDutyNotFound；同一主体重复授予同一职责视为成功但不重复计数，结果里的 Granted 为 false。
4. 授予前按冲突图的传递闭包判定：新职责与主体已有职责之间存在任意长度的冲突路径时返回 ErrDutyConflict，整次授予不落库，已授予集合与计数保持不变。
5. 直接冲突边只是闭包的一部分；A 与 B 冲突、B 与 C 冲突时，A 与 C 即使没有直接边也处于同一冲突闭包，授予必须拒绝。
6. 豁免必须指明主体、具体职责对与截止步，截止步必须大于当前步；豁免按无序职责对登记，同一职责对后登记的截止步替换前一条。
7. 豁免只对该职责对生效：同时存在 A 与 C 的冲突时，登记 A 与 B 的豁免不会让授予 C 通过，也不会把 A 与 C 记成已抑制。
8. 豁免在截止步之前抑制该对的冲突；截止步过后，下一次冲突判定必须把这对职责重新列为未解决，既有授予不会自动撤销，但新的授予必须被拒绝。
9. Revoke 只删除主体名下已授予的职责，未授予返回 ErrDutyNotGranted，主体未知返回 ErrSubjectUnknown；撤销后闭包按剩余职责重算。
10. 每个主体的已授予职责受 MaxDutiesPerSubject 限制，达到上限返回 ErrDutyBudget 且不落库；非正上限表示不限制。
11. Duties 返回按字典序排序的职责副本，未知主体返回 ErrSubjectUnknown；Conflicts 返回未解决与已抑制两组职责对，都按左端和右端排序，事后声明的冲突也要出现在报告里。
12. 快照必须保留职责、冲突边、图代际、主体授予、豁免记录与当前步；恢复后图代际从原值继续递增，旧豁免的截止步仍按恢复后的当前步判断，未解决冲突不得因为恢复而消失；空载荷或无法识别的载荷返回 ErrSnapshotInvalid 且现有状态不变。

硬约束：并发授予两条互相冲突的职责只能有一个成功，另一个必须看到先完成的结果并返回 ErrDutyConflict；图代际、授予、豁免与当前步必须随快照往返；豁免只按职责对登记并带截止步；职责列表与冲突报告必须排序稳定，同一状态在任何调用顺序下都要给出同一份报告。

请交回传递闭包下的授予结论、豁免前后的冲突报告，以及撤销职责后的重算结果。

## 运行方式

```bash
go test ./...
```
