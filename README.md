# batch65-go-game-render-08

模块路径：`gsb/batch65-go-game-render-08`
包名：`task`
实现文件：`lightmap_gutter_dilator.go`
用例目录：`tests/`

## 题面

光照贴图在采样时，图表边缘经常混进图集背景的黑色，网格接缝处出现一圈暗边；把扩张环数调大后，相邻图表又互相串色。范围是模块 `gsb/batch65-go-game-render-08` 的文件 `lightmap_gutter_dilator.go`，包名 `task`，核心类型 `LightmapGutterDilator`，负责图表登记、边界提取、逐环扩张、共享沟槽归属与图集快照。

公开接口：NewLightmapGutterDilator(cfg GutterConfig) *LightmapGutterDilator；Config() GutterConfig；AtlasSize() (int, int)；RegisterChart(spec ChartSpec) error；ChartInfo(chartID int) (ChartInfo, bool)；ChartCount() int；DilateChart(chartID, rings int) (int, error)；DilateAll() (DilateReport, error)；RingsWritten(chartID int) (int, bool)；TexelAt(x, y int) (float64, error)；SetTexel(x, y int, value float64) error；OwnerAt(x, y int) (int, bool)；Stats() DilateStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 图集宽高必须为正；图表编号必须为正且不得重复，重复登记返回 ErrChartExists。
2. 图表矩形必须完全落在图集内，宽高为正，沟槽宽度非负，数值数组长度等于宽乘高且全部有限，否则返回 ErrInvalidChart。
3. 掩码为空表示内容矩形内全部有效；掩码非空时长度必须等于宽乘高；有效纹素数为零返回 ErrInvalidChart。
4. 不同图表的内容矩形不得重叠，也不得互相包含，重叠返回 ErrChartOverlap；预留区可以重叠，共享沟槽的写入资格在登记时按图表编号较小者确定，与扩张调用顺序无关。
5. 第零环是内容矩形内与矩形外部相邻的有效纹素；内容矩形内部的无效纹素不属于边界，也不从内部开始扩张；扩张只写内容矩形之外的空纹素。
6. 第 k 环按八邻域判定：与第 k-1 环或更早已填充纹素相邻、属于本图表预留区且具备写入资格的空纹素，取相邻已填充纹素的平均值写入；同一环内的写入互不作为输入。
7. 每个图表的扩张环数受上限约束；请求环数超过上限返回 ErrRingBudget，该图表保持原样，不写入半环。
8. 请求环数为零只保留第零环；沟槽宽度为零时同样不写任何沟槽纹素，也不返回错误。
9. 扩张在环数用尽、预留区写满或再无可写纹素时停止；已经写入的纹素不得被同一图表或其它图表改写；两个图表预留区相邻且没有空纹素间隔时，双方都不进入对方内容矩形，原值保持不变。
10. OwnerAt 对内容纹素与已填充沟槽纹素返回图表编号，空纹素返回假；TexelAt 越界返回 ErrOutOfAtlas；SetTexel 只能写不属于任何图表预留区的空纹素，否则返回 ErrOccupiedTexel。
11. 统计返回图表数、第零环纹素数、已填充沟槽纹素数、共享沟槽纹素数与累计写入次数；RingsWritten 返回每个图表实际完成的环数。
12. 快照保留图集数值、归属、图表登记、环数与统计；恢复后逐纹素取值、归属与统计一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：单个图表的扩张要么全部环写完，要么保持扩张前内容，不留下半环（原子性）；每个图表的环数有硬上限，达到上限即停止，不越过预留沟槽（上限/预算）；同一图集、同一布局与同一环数产生逐纹素相同的结果，共享沟槽归属不依赖处理顺序（确定性）。

请交回单个图表两环扩张后的沟槽填充范围、共享沟槽纹素的归属结论，以及超出环数上限时保持原样的纹素数量。

## 运行方式

```bash
go test ./...
```
