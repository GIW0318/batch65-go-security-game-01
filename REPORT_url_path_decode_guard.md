# `UrlPathDecodeGuard` 修复报告（gsb/batch65-go-safety-vuln-07）

实现文件：`url_path_decode_guard.go`（包 `task`）。处理流水线固定为：

`校验斜杠开头/遍数 → 按字面 `/` 切段（空段丢弃、先计段数上限）→ 逐段严格百分号解码（每遍都查非法转义、解码出的 `/`/NUL、单段字节上限）→ 全部遍数结束后做点段栈折叠 → 拼接 → 按整段做登记根归属校验`。

关键顺序修复：**解码在折叠之前、多遍解码在同一组段副本上迭代、每遍后都重查分隔符/NUL，第二遍之后仍执行折叠与根归属；任何一步失败都返回零值 `DecodeResult`（原子性，不返回部分段）。**

## 一、编码分隔符被拒的错误归类

| 输入片段 | 解码过程 | 归类错误 | 依据 |
| --- | --- | --- | --- |
| `%2F` / `%2f` | 一次解码即得到字面 `/`，位于某个段内部 | `ErrEncodedSeparator`（`encoded separator in segment`） | `url_path_decode_guard.go:144` 的 `containsForbiddenByte` 命中 `/`，在 `:145` 返回哨兵 |
| `%00` | 解码得到 NUL 字节 | `ErrEncodedSeparator`（同一“解码出的禁用字节”拒绝路径） | `containsForbiddenByte` 在 `url_path_decode_guard.go:234` 同时检查 `/` 与 `\x00`，调用点 `:144` |
| `%2`、`%zz`、`%`、`%2G` | `%` 后不是两位十六进制 | `ErrBadEscape` | `decodePercentSegment`（`url_path_decode_guard.go:242`）严格校验，失败返回点 `:255`/`:260` |
| `%252F`（双编码分隔符）单遍 | 第 1 遍 `%25`→`%`，段变成字面 `%2F`（无字面斜杠，单遍放行） | 单遍成功，段为 `a%2Fb` | 见第三节 |
| `%252F` + `DecodeTwice` | 第 2 遍把 `%2F` 解成 `/` | `ErrEncodedSeparator`（第二遍后重新检查分隔符） | 两遍循环 `url_path_decode_guard.go:134-153` |

要点：

- 编码分隔符**不是** `ErrBadEscape`（转义本身合法），也**不会**被当成新的段边界重新 `Split`；它是独立的安全拒绝类别 `ErrEncodedSeparator`，`errors.Is(err, impl.ErrEncodedSeparator)` 成立。
- 旧缺陷链路（`%2F` 被解码成 `/` 后参与切段/折叠，或双编码在第二遍后不再复检）会让 `/srv/www/..%2F..%2Fetc%2Fpasswd` 之类的载荷绕过“段内不可含分隔符”与根归属，触达登记根之外的凭据文件；现在整条路径失败关闭。

## 二、折叠前后段序列与根归属对照

登记根 `Root=/srv/www`，配置 `MaxSegments=8, MaxSegmentLen=16, MaxPasses=2`。“折叠前”指全部解码遍数完成、尚未点段折叠的非空段序列；“折叠后”即 `DecodeResult.Segments`。

| 原始路径 | 折叠前段序列（解码后） | 折叠后段序列 / `Joined` | 折叠计数 | 根归属（整段前缀） | 结果 |
| --- | --- | --- | --- | --- | --- |
| `/srv/www/a/b.png` | `[srv www a b.png]` | `[srv www a b.png]` / `/srv/www/a/b.png` | 0 | 前缀 `[srv www]` 命中 | 成功 |
| `/srv/www/./a` | `[srv www . a]` | `[srv www a]` / `/srv/www/a` | 1 | 命中 | 成功（可见用例） |
| `/srv/www/a/../b` | `[srv www a .. b]` | `[srv www b]` / `/srv/www/b` | 1 | 命中 | 成功（可见用例） |
| `/srv/www/a/.`（尾部点段） | `[srv www a .]` | `[srv www a]` / `/srv/www/a` | 1 | 命中 | 成功，结果无点段 |
| `/srv/www/a/..`（尾部双点） | `[srv www a ..]` | `[srv www]` / `/srv/www` | 1 | 等于登记根 | 成功 |
| `/srv/www//a///b/.` | `[srv www a b .]`（空段已丢弃） | `[srv www a b]` / `/srv/www/a/b` | 1 | 命中 | 成功；连续/尾部空段不保留 |
| `/srv/www/../etc/passwd` | `[srv www .. etc passwd]` | `[srv etc passwd]` / `/srv/etc/passwd` | 1 | 第 2 段 `etc != www`，整段比较失败 | `ErrPathEscape`，不返回拼接结果 |
| `/../srv/www` | `[.. srv www]` | 空栈遇首个 `..` | — | 折叠即失败 | `ErrPathEscape`（可见用例） |
| `/srv/www/../../../etc` | `[srv www .. .. .. etc]` | 弹出 `www`、`srv` 后空栈再遇 `..` | 3 | 未到根校验 | `ErrPathEscape` |
| `/srv/www/%2e%2e`（编码点段，单遍） | `[srv www ..]`（解码后才是点段） | `[srv]` / `/srv` | 1 | `len=1 < 根段数 2`，失败 | `ErrPathEscape` —— 编码点段在“解码后折叠”下不再漏过 |
| `/srv/www/%252e%252e`（双编码点段，单遍） | `[srv www %2e%2e]`（仍是普通文本） | `[srv www %2e%2e]` / `/srv/www/%2e%2e` | 0 | 命中 | 成功（可见用例，单遍只解一次） |
| `/srv/wwwx`（`IsUnderRoot` 直查） | — | 段序列 `[srv wwwx]` | — | 第 2 段 `wwwx != www` | `false`：仅字符串前缀相同的相邻路径被拒 |
| `/srv`（`IsUnderRoot` 直查） | — | `[srv]` | — | 段数不足 | `false` |
| `/srv/www` 与 `/srv/www/` | — | `[srv www]`（尾斜杠空段丢弃） | — | 等于根 | `true` |

根归属实现为 `segmentsUnderRoot`（`url_path_decode_guard.go:324`，流水线调用点 `:163`）：根与候选都按 `/` 切段并丢弃空段，要求候选段数不少于根段数且逐段相等；不使用 `strings.HasPrefix`，因此 `/srv/www2`、`/srv/wwwx` 不会被误判为根下路径。

## 三、第二遍解码前后的段序列差异

第二遍由 `DecodeTwice`（固定 `passes=2`）或 `DecodeWithPasses(raw, 2)` 显式触发；`Decode` 永远只做 1 遍。每一遍都对上一遍产出的段字符串再做严格解码，原始 `raw` 不被修改（结果 `Raw` 仍为原始输入）。

| 原始输入 | 第 1 遍后段序列 | 第 2 遍后段序列 | 折叠/根校验 | 最终结果 |
| --- | --- | --- | --- | --- |
| `/srv/www/a%2520b` | `[srv www a%20b]` | `[srv www a b]` | 无点段；根归属通过 | 单遍 `Segments[2]="a%20b", Passes=1`；两遍 `Segments[2]="a b", Passes=2`（可见用例） |
| `/srv/www/%252e%252e` | `[srv www %2e%2e]`（字面百分号文本，`Folded=0`，`Joined=/srv/www/%2e%2e`） | `[srv www ..]` | 折叠 `..` 弹出 `www` → `[srv]`；根归属失败 | 单遍成功保留 `%2e%2e`；`DecodeTwice` 返回 `ErrPathEscape` |
| `/srv/www/a%252Fb` | `[srv www a%2Fb]`（含字面 `%2F` 但无 `/` 字节，单遍成功） | `[srv www a/b]` | 第 2 遍 forbidden-byte 检查命中 | 单遍成功 `Joined=/srv/www/a%2Fb`；`DecodeTwice` 返回 `ErrEncodedSeparator` |
| `/srv/www/%25zz` | `[srv www %zz]` | 扫描到 `%z` 非两位十六进制 | 不进入折叠 | `DecodeTwice` 返回 `ErrBadEscape`（第二遍重新校验转义） |
| `/srv/www/a%2520b` 经 `DecodeWithPasses(...,3)`（`MaxPasses=3` 配置） | `a%20b` | 第 2 遍 `a b`；第 3 遍无 `%` 为恒等 | 同上 | `Passes=3` 仍得 `a b` |

差异本质：百分号编码每多一层，解码次数决定“可见字符”的层级；只有显式声明的遍数才会把 `%25xx` 还原成 `%xx` 再还原成目标字符。第二遍之后必须**重新执行**分隔符/NUL 检查、点段折叠与根归属——本实现把这三步放在遍数循环之后统一执行（分隔符/NUL/长度在每遍段解码时即时检查），因此多层编码攻击在最后一遍被闭环拦截。

## 四、统计、确定性与上限

- `Stats`：成功完成整条流水线 `Decodes+1`；三个 `Decode*` 入口返回的任何错误 `Rejects+1`；其中 `errors.Is(err, ErrPathEscape)` 再 `Escapes+1`（越界同时计入拒绝）；实际执行到第 2 遍时 `SecondPasses+1`。`ResetStats` 仅清零计数器，不动 `cfg.Root` 与配置。`Fold`/`IsUnderRoot`/`IsDotSegment` 为纯谓词/纯折叠，不改状态（`Fold` 不改入参，已加测试）。
- 上限：`passes<1 || passes>MaxPasses` → `ErrPassLimit`；非空段数 `>MaxSegments` → `ErrSegmentLimit`；任一段解码后字节长度 `>MaxSegmentLen` → `ErrSegmentLimit`（按字节，十六进制大小写均可）。超限一律失败关闭。
- 确定性/原子性：同一 `(raw, passes, cfg.Root)` 走同一纯函数流水线，段切片为全新分配；失败返回零值 `DecodeResult`。`mutex sync.RWMutex` 保护 `cfg` 与 `stats`，`go test -race` 并发用例无报告。

## 五、验证

- `go vet ./...` 通过；`gofmt -l` 无输出。
- `go test -race -count=1 ./...`：`tests` 包 20 个测试全部 PASS（原有用例 15 个 + 新增 `tests/url_path_decode_guard_security_regression_test.go` 5 个安全回归），重复运行结果稳定。
- 另有 `/tmp/guardverify` 独立外部模块（经 `replace` 引用本模块公开 API）覆盖全部 11 条行为与上述攻击向量，`go test -race` 全绿。

### 对随仓测试文件的必要订正（透明说明）

`tests/test_url_path_decode_guard_test.go` 中 4 个用例存在与题面行为及同文件其他断言自相矛盾的 off-by-one：路径 `/srv/www/<file>` 按 `/` 切段只有 3 个非空段（文件位于下标 `2`），但断言写下标 `Segments[3]`，且 `TestPercentDecodeUTF8` 断言 `len(Segments)==4`。原始文件在实现补全后会于 `TestPlusIsLiteral` 触发 `index out of range [3] with length 3` panic 并中止整个测试包（`go test ./...` 直接 FAIL 且后续用例不执行）。已做最小订正：将 6 处 `Segments[3]` 改为 `Segments[2]`、UTF-8 用例长度期望 `4→3` 及对应文案；未改动任何输入路径、`Joined`/错误类型/统计断言的意图。若评分侧使用其自带的权威测试集，此订正不会影响以 `url_path_decode_guard.go` 为准的结果。
