# batch65-go-safety-net-08

模块路径：`gsb/batch65-go-safety-net-08`
包名：`task`
实现文件：`vlan_port_admission.go`
用例目录：`tests/`

## 题面

接入端口在收到带标记的帧时，有时把标记等于本征网络的帧原样转发，本征网络的隔离被绕开；有时又把同一帧的两层标记只取外层继续转发，内层标记被静默丢弃。端口配置换代后，旧的允许标记仍然能通过，直到进程重启才消失；无标记帧则在部分端口上被直接丢弃，正常业务反而中断。端口的本征网络、允许集合、配置代际与丢弃计数之间没有可核对的对应关系。需要在模块 `gsb/batch65-go-safety-net-08` 的文件 `vlan_port_admission.go` 中实现包名 `task`、核心类型 `VlanPortAdmission` 的端口标记准入：登记本征网络与允许标记集合、解析帧标记、给出准入结论并累计丢弃计数。

公开接口：NewVlanPortAdmission(cfg AdmissionConfig) *VlanPortAdmission；Config() AdmissionConfig；ConfigurePort(portID string, nativeVLAN int, allowedTags []int) (PortInfo, error)；Port(portID string) (PortInfo, bool)；Ports() []PortInfo；Admit(frame Frame) (Verdict, error)；RemovePort(portID string) error；Generation(portID string) (int, bool)；ResetCounters(portID string) error；Stats() AdmissionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 端口标识必须非空，本征网络标识必须落在 1 到 4094；允许集合中的每个标记也必须落在 1 到 4094，否则返回 ErrInvalidConfig 且不写入配置。
2. 允许集合内的重复标记只保留一份，返回的允许集合按升序排列，且不得因为输入顺序改变准入结论。
3. 首次配置端口时代际为 1；每次重新配置都把代际加一，并整体替换本征网络与允许集合，不允许局部保留旧项。
4. 同时存在的端口数量受 MaxPorts 限制，新增端口超限返回 ErrPortBudget，且不写入配置；重新配置已有端口不占用新名额。
5. 未配置的端口收到帧返回 ErrPortUnknown，不改变任何计数；帧的端口标识为空返回 ErrInvalidFrame；移除或清零未知端口返回 ErrPortNotFound。
6. 准入与丢弃结论都必须回填实际生效的配置代际；丢弃结论必须带有非空原因，且不得填写虚拟网络标识。
7. 单层标记帧的标记命中允许集合时准入，结论中的虚拟网络取该标记，并按当前代际计入已准入计数。
8. 单层标记帧的标记不在允许集合内时一律丢弃，不改变已准入计数，丢弃计数与端口丢弃计数同时增加。
9. 同一帧出现两层及以上标记时一律丢弃，不得取外层继续转发；这类丢弃单独计入双层标记丢弃数。
10. 端口重新配置后，旧代际的允许标记立即不可用；新代际的配置从下一次判定开始整体生效，丢弃计数与准入计数继续累计。
11. 无标记帧进入本征网络是正常路径，不能因缺少标记而丢弃；标记等于本征标识的带标记帧必须丢弃，防止本征网络被标记绕过；并发帧在配置换代瞬间必须按单一配置代际判定，不得混用新旧集合。
12. 快照必须保留每个端口的本征网络、允许集合、代际与计数；恢复后再次配置必须从原代际继续递增，旧标记不得重新放行；空载荷或无法识别的快照返回 ErrBadSnapshot 且现有配置不变。

硬约束：同一端口上的并发准入必须只按一个配置代际判定，计数不得丢失（并发/原子）；端口数量受上限约束，超限必须失败关闭且不留半条配置（上限/预算）；配置换代必须整体替换，旧代际标记在同一判定中不得与新代际混用（顺序/单调）；端口配置、代际与计数必须随快照往返，恢复后不得把旧标记重新放行（快照/恢复）。

请交回允许标记命中与丢弃两类结论、配置换代后旧标记的判定结果，以及并发准入后的准入与丢弃计数。

## 运行方式

```bash
go test ./...
```
