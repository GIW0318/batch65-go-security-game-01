# batch65-go-safety-net-12

模块路径：`gsb/batch65-go-safety-net-12`
包名：`task`
实现文件：`mpls_label_stack_arbiter.go`
核心类型：`MplsLabelStackArbiter`
用例目录：`tests/`

## 题面

接入侧把带标记的报文送进了不该接收它们的接口，转发表换版的一瞬间又出现了半新半旧的下一跳：一部分报文按旧表压栈，另一部分按新表换栈，栈里的标记甚至不属于任何已登记集合。更严重的是，个别接口直接把保留标记注入进来，弹出到空栈后报文还被当作带标记流量继续转发。需要在 gsb/batch65-go-safety-net-12 的 mpls_label_stack_arbiter.go 中实现包名 task、核心类型 MplsLabelStackArbiter 的转发裁决器，负责信任接口判定、按栈顶查表、压栈换栈弹栈、代际替换与保留标记预算。

公开接口：NewMplsLabelStackArbiter(cfg StackConfig) *MplsLabelStackArbiter；Config() StackConfig；TrustInterface(name string) error；UntrustInterface(name string) error；Trusted(name string) bool；RegisterLabel(label uint32) error；LabelRegistered(label uint32) bool；PublishGeneration(entries []ForwardEntry) (int, error)；Generation() int；Forward(ingress string, stack []uint32, local bool) StackVerdict；Stats() StackStats；LastVerdict() StackVerdict；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 入接口不在信任集合且报文带标记时直接丢弃，不查表，Stats 里的查表次数保持不变；带标记指栈长大于零。
2. 信任接口上的无标记报文按无标记转发处理，接受并投递，同样不查表。
3. 信任集合按接口名登记；空名返回 ErrInvalidArgument，重复登记返回 ErrInterfaceTrusted，撤销未登记接口返回 ErrInterfaceUnknown。
4. 转发项只能登记在代际里：一次发布超过 MaxEntries 条、标记重复、动作类型不是压栈换栈弹栈之一，或压栈换栈写入的标记不在该代际已登记集合内，整次发布都被拒绝，现有代际不变。
5. 发布成功后代际号从零开始每次加一，旧代际只读；新代际的动作标记必须来自发布时的已登记集合。
6. 压栈把动作里的标记按顺序放到栈顶，栈深按加入后计算；超过 MaxDepth 时拒绝该动作，原栈保持不变，压栈计数不增加。
7. 换栈只替换栈顶一个标记，栈深不变；动作给出的标记不足一个或多于一个都按动作非法拒绝。
8. 弹栈移除栈顶；剩余非空时按剩余栈投递，弹出后为空时按无标记转发处理。
9. 保留标记零到十五不接受来自接口的注入：非本机来源的报文只要栈内出现保留标记就整包丢弃。
10. 本机来源的报文可以携带保留标记，但每次计入保留标记注入次数；累计超过 ReservedBudget 时丢弃，且不再查表。
11. 查不到栈顶对应的转发项时丢弃并记下无表项原因；没有可用代际时同样丢弃。
12. 快照保留信任集合、已登记标记、当前代际号与转发项、注入与转发计数；恢复后代际号不得回退，旧代际不得被重新写活；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot。

另有几处边界要在实现里定死：弹出后栈为空但出接口要求带标记时，按该出接口的默认标记隐式压入一层，没有默认标记则丢弃；同一入标记在等价路径上只能对应同一动作，发布时按标记去重；开启生存时间传播时只把跳数写入栈顶一层，其余层保持原值。

硬约束：标记栈改写与转发表快照绑定在同一次裁决里完成，单次转发只读一个代际快照，不会出现半新半旧（原子性）；代际号单调递增，旧代际只读，回退或复用代际号一律拒绝（单调）；栈深、每代际转发项数与保留标记注入次数都必须封顶，超过即失败关闭（上限与预算）；并发转发与发布交替进行时，每个结论必须完整落在某一个代际上（并发）。

请交回压栈越界时原栈保持不变的证据、代际切换期间每个结论所属的代际号，以及保留标记注入达到预算前后的丢弃计数。

## 运行方式

```bash
go test ./...
```

测试从模块外部导入实现包：`import impl "gsb/batch65-go-safety-net-12"`。
