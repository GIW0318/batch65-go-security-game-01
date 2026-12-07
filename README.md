# batch65-go-safety-auth-14

模块路径：`gsb/batch65-go-safety-auth-14`
包名：`task`
实现文件：`auth_time_window.go`
用例目录：`tests/`

## 题面

夜班时段按 22:00 到次日 06:00 配置后，凌晨请求全被拒绝；主体时区是上海，服务端在协调世界时，按本地上午配置的窗口却在下午才放行；例外截止后仍持续放行，直到配置被重新加载。同类问题还出现在跨零点配置与夏令时切换当天，判定结果与人工核对不一致。需要在 `gsb/batch65-go-safety-auth-14` 的 `auth_time_window.go` 中实现包名 `task`、核心类型 `AuthTimeWindow` 的认证时段窗口。窗口只按周内循环，不引入节假日表；所有判定输入都是显式时刻，模块不读取系统时钟。

公开接口：NewAuthTimeWindow(cfg TimeWindowConfig) *AuthTimeWindow；Config() TimeWindowConfig；SetNow(now time.Time)；Now() time.Time；Configure(subjectID, timeZone string, intervals []WeekInterval) error；Authorize(subjectID string, at time.Time) (WindowDecision, error)；Allow(subjectID string) (WindowDecision, error)；GrantException(subjectID string, until time.Time) (ExceptionRecord, error)；RevokeException(subjectID, exceptionID string) error；SubjectInfo(subjectID string) (SubjectWindow, bool)；Stats() WindowStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置要求主体标识非空、时区可加载；区间数超过上限返回 ErrIntervalBudget 且不改动旧配置。
2. 区间用周内星期与当天分钟表示；星期在 0 到 6，起点在 0 到 1439，终点在 0 到 1440，越界返回 ErrInvalidRequest。
3. 终点等于起点视为空区间，永不命中；终点小于起点表示跨零点。
4. 判定先把请求时刻换算到主体时区，再用换算后的星期与分钟比较，不得用服务端本地时区替代。
5. 普通区间左闭右开：起点分钟允许，终点分钟不允许；跨零点区间必须拆成当天到 24 点与次日 0 点到终点两段判定。
6. 夏令时回拨使同一本地时刻出现两次时，两次都必须按本地时刻判定并落在窗口内；前跳造成的空洞按换算结果处理。
7. 未配置或未知主体返回 ErrSubjectNotFound；区间为空的主体一律判为窗口外。
8. 窗口外必须依赖例外；没有有效例外时判定为拒绝并计入拒绝数；窗口外且无例外时不得建立会话。
9. 例外只对指定主体生效，有效区间从签发时刻起、到截止时刻前为止；截止时刻及以后不再放行，无需重新加载配置，也不得扩散到其他主体；例外记录保留签发与截止时刻，便于审计追溯。
10. 签发例外要求主体存在、截止时刻严格晚于当前时刻；同一主体新的例外替换旧例外，旧例外标识立即失效。
11. 撤销例外必须同时匹配主体与例外标识，不匹配返回 ErrExceptionNotFound，主体不存在返回 ErrSubjectNotFound；判定结果包含允许与否、原因、主体、换算后的星期与分钟、生效例外标识与判定代际，判定代际从 1 起并在每次成功判定后递增。
12. 快照保留服务时钟、主体时区、区间、例外、判定代际与计数；恢复拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，且现有内容不变；统计返回主体数、区间数、已登记例外数与判定计数，允许与拒绝只统计成功返回的判定，错误路径不计入。

硬约束：配置、判定与例外签发必须原子，失败不得留下半更新状态，并发判定不得看到半更新的窗口；例外、判定代际与计数必须随快照往返；同一主体同一时刻的判定必须稳定可复现。

请交回跨零点时段与普通时段的放行结论、例外撤销前后的窗口外结果，以及快照恢复后判定代际是否连续。

## 运行方式

```bash
go test ./...
```
