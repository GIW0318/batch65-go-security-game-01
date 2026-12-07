# batch65-go-safety-vuln-07

模块路径：`gsb/batch65-go-safety-vuln-07`
包名：`task`
实现文件：`url_path_decode_guard.go`
用例目录：`tests/`

## 题面

<!--PROMPT_START-->
百分号解码后的路径与登记根对不上：编码形式的分隔符在解码后被当成新的段边界，点段在解码之前就被折叠导致编码点段漏过，需要第二遍解码的入口在第二遍之后没有重新检查根归属，尾部点段也被直接丢弃。排查时只能逐段手工解码比对，静态资源入口可能读到登记根之外的凭据文件，绕过入口防护，属于路径穿越与越权读取面。范围是 gsb/batch65-go-safety-vuln-07 的 url_path_decode_guard.go，包名 task，核心类型 UrlPathDecodeGuard，负责逐段解码、点段折叠、解码遍数控制与根归属校验。

公开接口：NewUrlPathDecodeGuard(cfg DecodeConfig) *UrlPathDecodeGuard；Config() DecodeConfig；SetRoot(root string) error；Root() string；Decode(raw string) (DecodeResult, error)；DecodeTwice(raw string) (DecodeResult, error)；DecodeWithPasses(raw string, passes int) (DecodeResult, error)；Fold(segments []string) ([]string, error)；IsUnderRoot(path string) bool；IsDotSegment(segment string) bool；Stats() DecodeStats；ResetStats() error。

需要落地的行为：
1. 路径须以斜杠开头，否则返回 ErrBadPath；登记根须为绝对路径，根为空同样视为非法，否则 SetRoot 返回 ErrBadRoot 且原根不变。
2. 路径先按斜杠切段，再逐段百分号解码，分段在解码前不做任何规范化，段序列保留完整路径的全部段；解码结果含斜杠或空字节时整条失败，不得把解码出的斜杠当成新段边界。
3. 百分号后须是两位十六进制，十六进制大小写均可，缺失或非法返回 ErrBadEscape；加号保留为普通字符。
4. 点段折叠在解码之后进行，只折叠恰好一个点或两个点的段；一个点丢弃，两个点弹出上一段，空栈再遇两个点返回 ErrPathEscape。
5. 折叠后的段序列拼接为斜杠开头的路径；结果须等于登记根或位于其下，根归属按整段比较，不做字符串前缀匹配，否则返回 ErrPathEscape 且不返回拼接结果。
6. 连续斜杠产生的空段与尾部空段不保留，空段不参与折叠计数；尾部点段按同一规则折叠，结果不留下点段。
7. 单遍只解码一次；第二遍须由 DecodeTwice 或 DecodeWithPasses 显式声明，第二遍解码不修改原始输入，之后重新检查分隔符、空字节与点段，再做折叠与根归属校验。
8. 遍数小于一或超过上限返回 ErrPassLimit；段数与单段长度超过上限返回 ErrSegmentLimit，两个上限分别按段数与字节长度计算。
9. 同一输入与同一遍数须得到相同段序列、拼接结果与折叠计数，两者都从同一次解码产生；失败不返回部分段。
10. IsUnderRoot 对登记根与其下路径返回真，对仅前缀相同的相邻路径返回假，且不修改任何状态；IsDotSegment 只认恰好一个点或两个点的段。
11. Fold 对已解码段序列做纯折叠，不改入参；Stats 统计成功解码数、拒绝数、越界数与第二遍次数，越界同时计入拒绝数，ResetStats 清零且不影响登记根与配置。

硬约束：同一输入与同一遍数得到同一段序列（确定性）；段数、单段长度与解码遍数封顶，超限失败关闭（上限）；解码、折叠与根归属校验一次性完成，失败不返回部分路径（原子性）。

请交回编码分隔符被拒的错误归类、折叠前后段序列与根归属的对照，以及第二遍解码前后的段序列差异。
<!--PROMPT_END-->

## 运行方式

```bash
go test ./...
```
