# batch65-go-game-render-10

模块路径：`gsb/batch65-go-game-render-10`
包名：`task`
实现文件：`depth_peel_scheduler.go`
用例目录：`tests/`

## 题面

半透明叶片叠在玻璃后面时，合成结果只显示出最前面一层，后面的颜色被整层吞掉；深度相同的两片草叶还会随机少一片；帧率波动时同一帧偶尔出现只剥了一半的画面。范围是模块 `gsb/batch65-go-game-render-10` 的文件 `depth_peel_scheduler.go`，包名 `task`，核心类型 `DepthPeelScheduler`，负责逐像素剥离键、逐轮剥离、收敛检测、轮数封顶与整帧提交。

公开接口：NewDepthPeelScheduler(cfg PeelConfig) *DepthPeelScheduler；Config() PeelConfig；BeginFrame(frameID, width, height int) error；Submit(layers []Layer) error；Peel() (PeelResult, error)；Current() (PeelResult, bool)；PendingLayers() int；FrameID() int；Stats() PeelStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. BeginFrame 要求帧号非负、宽高为正、像素数不超过单帧像素上限，否则返回 ErrInvalidFrame 或 ErrFrameBudget，并保留上一帧结果与待剥离片元。
2. 片元编号必须为正且同一帧内不重复，坐标必须落在帧内，深度有限且非负，透明度在零到一之间，提交序号非负，否则返回 ErrInvalidLayer。
3. 待剥离片元总数受上限约束，超过返回 ErrLayerBudget；一次提交要么全部登记，要么一个都不登记。
4. 每个像素的片元按深度与提交序号组成的二元键升序排列；比较先看深度，深度相等再看提交序号；键严格大于上一轮基准的片元才有资格进入下一轮。
5. 每轮对每个像素只取有资格片元中键最小的一个；同一轮内同像素只写入一个，深度相等的两个片元分属相邻两轮，顺序由提交序号决定。
6. 每轮结束后统计仍有写入的像素数，为零立即收敛，不再开启新轮；中间轮没有写入的像素保留已经剥离的层，不清空历史。
7. 单帧剥离轮数受上限约束，达到上限后剩余片元不再剥离，也不留到下一帧；轮数上限非正时剥离返回 ErrRoundBudget，当前帧保持上一次结果。
8. 合成按剥离顺序从近到远进行：输出颜色累加颜色乘透明度乘剩余透过率，剩余透过率逐层乘一减透明度；输出透明度等于一减最终剩余透过率。
9. 没有片元的像素输出零颜色与零透明度；片元数少于轮数的像素按其实际层数合成，不补零层。
10. 剥离必须整帧原子提交：先在临时结果中完成全部轮次，再一次性替换当前结果；任何错误都保留上一帧结果与待剥离片元。
11. Current 返回最近一次提交的整帧结果与是否存在，返回数组是副本；PendingLayers 返回尚未剥离的片元数，FrameID 返回当前帧号。
12. 统计返回帧数、执行轮数、已剥离层数、丢弃层数与提前收敛次数；快照保留配置、帧、待剥离片元、当前结果与统计，恢复后当前结果与待剥离数量一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：一帧的剥离层要么整帧合成后一次提交，要么保持上一帧，不暴露只剥了部分层的中间画面（原子性）；单帧剥离轮数有硬上限，达到上限后剩余片元不再剥离，不延长到下一帧（上限/预算）；同一片元集合、同一键比较规则与同一轮数产生逐层相同的剥离顺序与合成结果（确定性/顺序）。

请交回三层片元在轮数上限为二时的合成颜色、等深两层的剥离先后，以及某像素中间轮未写入后保留的层数。

## 运行方式

```bash
go test ./...
```
