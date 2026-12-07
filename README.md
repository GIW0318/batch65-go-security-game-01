# batch65-go-safety-vuln-05

模块路径：`gsb/batch65-go-safety-vuln-05`
包名：`task`
实现文件：`option_terminator_guard.go`
用例目录：`tests/`

## 题面

<!--PROMPT_START-->
命令行工具把参数交给下游后行为不对：带终止符的调用把终止符后的内容继续当选项，短选项簇里的取值选项没吃掉簇余字符，形似选项的负数被拆成未知开关，缺值的调用还返回半截参数序列。现场只能靠回放整条参数序列定位，错位的取值会让只读调用带上写参数，攻击者可借此越过权限边界，属于参数注入面。范围是 gsb/batch65-go-safety-vuln-05 的 option_terminator_guard.go，包名 task，核心类型 OptionTerminatorGuard，负责选项声明、簇展开、取值绑定、终止符识别与位置参数保留。

公开接口：NewOptionTerminatorGuard(specs []OptionSpec, limits ParseLimits) (*OptionTerminatorGuard, error)；Specs() []OptionSpec；Limits() ParseLimits；Declare(name string, short byte, takesValue bool) error；Parse(args []string) (ParseResult, error)；Value(result ParseResult, name string) (string, bool)；Values(result ParseResult, name string) []string；Count(result ParseResult, name string) int；Positionals(result ParseResult) []string；Terminated(result ParseResult) bool；MarkedCount(result ParseResult) int；Validate() error。

需要落地的行为：
1. 声明要求长名非空、短名为字母或零、长名与短名都不得重复，短名零表示只有长名，违反分别返回 ErrBadSpec 与 ErrDuplicateOption，构造失败不留下可用解析器。
2. 解析从左到右线性推进；遇到单独终止符就消费它，终止符本身不进入位置参数，其后所有参数原样作为位置参数，即使形似选项也不再解释，Terminated 记为真。
3. 长选项只接受精确名或等号形式，等号形式只切分第一个等号；前缀缩写返回 ErrUnknownOption；不接受取值的选项带等号返回 ErrUnexpectedValue。
4. 短选项簇按字符从左到右逐个展开，未知字符返回 ErrUnknownOption；需要取值的短选项吃掉簇内余下字符，余下为空才取下一个参数，该参数即使正好是终止符也作为取值。
5. 簇尾取值选项缺后续参数、长选项缺等号后取值、取值选项后已无参数时返回 ErrMissingValue，整条解析失败，失败时不消费后续参数。
6. 取值超长返回 ErrValueLimit；单条参数的选项字符数超限返回 ErrClusterLimit；参数总条数超限返回 ErrArgsLimit。
7. 任何失败都不产出半成品：返回结果必须是全零值，选项、位置参数、标记与终止状态都不保留，已经绑定的取值也一并丢弃。
8. 以连字符开头但不符合选项形状的内容按位置参数保留并计入标记，例如单独一个连字符、三个连字符开头的内容与负数形式，标记只用于提示不改变归属。
9. 位置参数不终止选项识别，选项可出现在位置参数之间，选项之间的相对次序不变；位置参数与选项都按原始次序记录。
10. 同一选项多次出现时每次记录一次，Value 返回最后一次取值，Values 按次序返回全部取值，Count 返回出现次数，取值切片与内部状态隔离。
11. Declare 在已有解析器上追加选项，重复长名或短名返回 ErrDuplicateOption；Specs 与 Limits 返回副本，改动副本不影响内部状态。

硬约束：参数按原始次序推进，终止符之后不再回看（顺序与确定性）；簇长度、取值长度与参数总数封顶，超限失败关闭（上限）；失败不返回部分结果，声明与解析在同一临界区完成（原子与并发安全）。

请交回终止符前后位置参数的对照、簇展开与取值绑定记录，以及缺值调用返回全零结果的证据。
<!--PROMPT_END-->

## 运行方式

```bash
go test ./...
```
