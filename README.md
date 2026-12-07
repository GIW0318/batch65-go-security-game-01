# batch65-go-game-av-07

模块路径：`gsb/batch65-go-game-av-07`
包名：`task`
实现文件：`clahe_tile_mapper.go`
用例目录：`tests/`

## 题面

夜间关卡的地面材质在开启对比度增强后出现网格状色块，瓦片交界处还能看到一圈突兀的亮边；统计结果还显示每帧的总像素计数在增强后变少了。排查确认：直方图超过裁剪上限的计数被直接削掉而没有摊回，瓦片映射表只按左上角一张表取值，部分瓦片因为超出本帧可处理数量而整块空掉。

范围是模块 gsb/batch65-go-game-av-07 的文件 clahe_tile_mapper.go，包名 task，核心类型 ClaheTileMapper，负责把亮度平面切成固定瓦片、按裁剪上限削平直方图并摊回余量、生成每瓦片映射表，并对像素做四邻域双线性取值。

公开接口：NewClaheTileMapper(cfg ClaheConfig) *ClaheTileMapper；Config() ClaheConfig；SubmitFrame(frame LumaPlane) error；ContinueFrame() error；Output() ClaheResult；TileRect(tx, ty int) (TileRect, bool)；TileTable(tx, ty int) ([256]byte, bool)；Sample(x, y int) (byte, bool)；Pending() bool；TilesDone() int；Stats() ClaheStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置要求瓦片列数、行数与单次可处理瓦片数为正，裁剪上限不得为负；帧宽不得小于瓦片列数、帧高不得小于瓦片行数、像素长度必须等于宽乘高，否则返回 ErrInvalidConfig 或 ErrInvalidFrame。
2. 瓦片边界按列序号乘帧宽除以瓦片列数计算，右边界用下一列序号同样计算，不做四舍五入；TileRect 对越界列行返回 false。
3. 裁剪上限为零表示不做均衡，所有瓦片映射表为恒等表，输出与输入逐像素相同。
4. 裁剪上限为正时，逐桶把超过上限的计数削到上限，削下的总量记为余量；余量先按桶数均摊，除不尽的零头从桶序号零开始逐个补一，补完即止。
5. 摊回后允许某些桶再次超过上限，不再做第二轮削减；摊回后的计数总和必须等于该瓦片像素数。
6. 由摊回后的直方图计算累计分布，映射值等于累计计数乘二百五十五再除以瓦片像素数，整数除法向下取整。
7. 某个瓦片内所有像素值相同时，该瓦片映射表为恒等表，不做任何拉伸。
8. 像素取值先按横坐标乘瓦片列数除以帧宽得到瓦片列与横向权重，纵坐标同理；相邻瓦片序号越界时钳到最近的合法瓦片，权重照常参与合成，不重新归一。
9. 四个映射值按四个权重加权求和后除以帧宽乘帧高，整数除法向下取整；样本顺序固定，保证同一输入逐像素一致。
10. 每次 SubmitFrame 与 ContinueFrame 最多统计 TileBudget 个瓦片，顺序为先行后列；全部瓦片统计完成后才生成该帧输出并封存，封存前 Output 保持上一帧结果不变。
11. 帧号必须严格大于上一帧帧号，否则返回 ErrFrameOrder；上一帧尚未封存时提交新帧返回 ErrFramePending；未处理瓦片保留上一帧映射表，恢复后从下一个瓦片继续且不重复统计。
12. 快照保存配置、当前帧像素、已完成瓦片数、各瓦片映射表与输出；恢复后继续统计所得输出必须与不中断处理逐像素一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一亮度平面、同一瓦片划分与同一裁剪上限必须产出逐瓦片相同的映射表和逐像素相同的输出（确定性/帧序）；单次提交或续处理最多统计 TileBudget 个瓦片（上限/预算）；已完成瓦片数与映射表必须随快照往返，恢复后不得重复统计（快照/恢复）。

请交回单桶计数被削平后各桶的摊回数量、四个瓦片交界处像素的加权取值，以及瓦片预算截断时仍沿用上一帧映射表的瓦片序号。

## 运行方式

```bash
go test ./...
```
