# batch65-go-safety-vuln-04

模块路径：`gsb/batch65-go-safety-vuln-04`
包名：`task`
实现文件：`multipart_boundary_guard.go`
用例目录：`tests/`

## 题面

<!--PROMPT_START-->
分段报文解析在防护链路上持续错位：同一报文两次解析的分段数对不上，形似分隔的正文行被误切，多行头折叠后重复声明拼成两份，尾声里的分隔行也没拦住。每次错位都要靠人工比对原始报文才能定位，攻击者可用一行形似分隔的内容绕过防护。范围是 gsb/batch65-go-safety-vuln-04 的 multipart_boundary_guard.go，包名 task，核心类型 MultipartBoundaryGuard，负责边界注册、分段解析、头部展开、嵌套分段与尾声登记。

公开接口：NewMultipartBoundaryGuard(cfg BoundaryConfig) *MultipartBoundaryGuard；Config() BoundaryConfig；SetBoundary(boundary string) error；Parse(data []byte) ([]Part, ParseReport, error)；HeaderValue(part Part, name string) string；HeaderValues(part Part, name string) []string；PartBody(part Part) []byte；PartAnomalies(part Part) []string；Epilogue() []byte；Stats() ParseReport；AnomalyCount() int；Reset() error。

需要落地的行为：
1. 边界须非空、不含回车换行、长度不超过七十，长度按字节计，否则返回 ErrBadBoundary 且原边界与报告不变；报文为空返回 ErrInvalidMessage。
2. 分隔行须在报文开头或回车换行之后，整行以两个连字符加边界起头；边界后只允许空格或制表符再接回车换行或数据结尾；边界前缀相同但整行不等一律不算命中，按正文处理。
3. 开放分隔行之前是前导段，不产生分段，也不参与编号与报告；每行开启新分段，编号从一递增，嵌套按父先子后深度优先编号。
4. 头以空行结束；空格或制表符开头的续行并入上一条，折叠处换成一个空格并去尾部空白，普通空格不触发续行；头名不分大小写，取值保留大小写。
5. 重复的内容类型只取第一个值，其余仍可顺序查出，有效值用于后续判定，该分段标记为重复声明。
6. 体长度以实际扫描到的下一个分隔行为准；声明长度与实测不符时以实测为准，两个长度都记录并标记，未声明长度时记录为负一且不参与比较。
7. 头带边界时按嵌套解析，子分段挂在父分段下，嵌套复用同一套边界与头规则，顶层深度为一，每嵌套一层加一；嵌套层数、分段总数与单分段头数超限分别返回 ErrDepthLimit、ErrPartLimit、ErrHeaderLimit，不返回分段。
8. 结束分隔之后是尾声，最多一段并原样保存，尾声不参与分段编号；尾声里再出现分隔行时整份报文按 ErrInvalidMessage 拒绝。
9. 折叠后的头取值允许制表符；出现垂直制表或换页符时接受该分段但写入异常标记，标记不影响该分段被返回。
10. 同一报文重复解析须得到相同划分、编号、标记与计数；解析失败时报告与尾声为零值。
11. Stats 返回分段总数、最大嵌套层数、异常数、边界命中数与尾声长度，命中数累计开放与结束分隔行，计数按分段、标记与命中分别累计；Reset 清空报告与尾声，保留边界配置。

硬约束：编号只增不回退，同一输入在任何顺序下划分相同（顺序与确定性）；嵌套层数、分段总数、单分段头数与边界长度封顶，超限失败关闭且不返回部分结果（上限与原子）；解析在单一临界区完成（并发安全）。

请交回两次解析的编号与标记对照、嵌套报文的最大层数与分段总数，以及超限被拒时的零值报告证据。
<!--PROMPT_END-->

## 运行方式

```bash
go test ./...
```
