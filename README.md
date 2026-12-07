# batch65-go-safety-vuln-03

模块路径：`gsb/batch65-go-safety-vuln-03`
包名：`task`
实现文件：`pickle_opcode_jail.go`
用例目录：`tests/`

## 题面

一段序列化指令流在全局解析处指向未登记的名字，裁决器却继续执行后续指令并交回了部分对象；记忆表引用了一个尚未写入的序号，结果却当成空值；结束指令之后还有残留字节，流仍被接受，攻击者可借此拼接额外指令。范围是模块 `gsb/batch65-go-safety-vuln-03` 的文件 `pickle_opcode_jail.go`，包名 `task`，核心类型 `PickleOpcodeJail`，负责沙箱侧的指令解码、操作码白名单、全局名字精确解析、记忆表顺序与栈形态校验。

公开接口：NewPickleOpcodeJail(cfg PickleConfig) *PickleOpcodeJail；Config() PickleConfig；AllowOpcode(op string) error；AllowGlobal(module, name string) error；AllowedOpcodes() []string；AllowedGlobals() []string；Decode(stream []byte) ([]Instruction, error)；Validate(stream []byte) (StreamResult, error)；Stats() PickleStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 指令流必须以 PJ1 加换行开头，之后每条指令独占一行并以换行结束；空流、魔数不符、空行、行首空格或行尾多余内容返回 ErrBadStream。
2. 操作码只接受大写字母组成的名字；需要参数的操作码缺参数返回 ErrBadStream，不接受参数的操作码带参数同样返回 ErrBadStream。
3. AllowOpcode 只接受已经登记的操作码名，空名、小写名或未知名字返回 ErrInvalidRequest；重复登记同一操作码视为成功；AllowedOpcodes 按字典序返回副本。
4. AllowGlobal 的模块与名字都必须非空且只含字母、数字与下划线，含点、空格或其他字符返回 ErrInvalidRequest；登记后以 module.name 的完整点分路径精确匹配。
5. 未在允许集合中的操作码返回 ErrOpcode，并立即停止校验，不执行后续指令；指令数超过 MaxOps 返回 ErrOpBudget，流字节数超过 MaxStreamBytes 返回 ErrStreamBudget。
6. 栈操作按顺序执行：NONE、INT、STR 与 GLOBAL 各压入一个值，POP 弹出一个，DUP 复制栈顶；栈为空时弹出、复制、写入记忆表或构造元组都返回 ErrStackUnderflow。
7. TUPLE 与 LIST 的参数必须是不小于零的整数，且不得超过当前栈深；构造后已构造对象数达到 MaxObjects 返回 ErrObjectBudget。
8. 任何一次压栈使栈深超过 MaxStackDepth 都返回 ErrStackBudget；被拒绝的流不改变任何计数以外的状态。
9. PUT 的序号必须从零开始连续写入，跳号或回写返回 ErrMemoOrder；序号达到 MaxMemo 返回 ErrMemoBudget；PUT 不弹出栈顶。
10. GET 只能引用已经写入的序号，引用未写入序号返回 ErrMemoUnwritten；GET 压入一个值并计入栈深。
11. GLOBAL 的参数必须是至少含一个点的名字路径，否则返回 ErrBadStream；路径按完整字符串精确匹配，登记 pkg.thing 不会放行 pkg.thing.extra，未登记返回 ErrGlobalDenied。
12. 流必须以 STOP 结束，缺少 STOP 返回 ErrNoStop，STOP 之后还有字节或指令返回 ErrTrailing；STOP 之后的残留字节即便流总长度仍在上限之内也一律拒绝；通过后返回操作数、栈深、记忆表条目数、已构造对象数与解析到的全局名字。

硬约束：任一指令失败即整体拒绝，不返回部分对象或部分栈形态（原子）；记忆表写入序号必须连续，引用只能指向已写入项（顺序）；栈深、记忆表大小、已构造对象数与流字节数都按上限失败关闭（上限）；同一条流重复校验必须得到相同结果与相同全局名字序列（确定性）。

请交回被拒绝指令的位置与原因、记忆表写入与引用的序号记录，以及全局名字解析明细。

## 运行方式

```bash
go test ./...
```
