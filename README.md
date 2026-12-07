# batch65-go-safety-auth-15

模块路径：`gsb/batch65-go-safety-auth-15`
包名：`task`
实现文件：`restore_epoch_fence.go`
用例目录：`tests/`

## 题面

从备份恢复后，备份生成之后签发的凭据仍在通过认证；备份里带回更早的代际记录时，服务把当前代际直接降回了备份值；恢复期间并发签发的新凭据被恢复覆盖，序号出现重复。这些现象在恢复窗口前后反复出现，人工核对代际与序号也很难定位。需要在 `gsb/batch65-go-safety-auth-15` 的 `restore_epoch_fence.go` 中实现包名 `task`、核心类型 `RestoreEpochFence` 的恢复代际栅栏。模块只维护代际、签发索引与凭据记录，不保存真实密钥材料；认证只做栅栏判断，不校验口令。

公开接口：NewRestoreEpochFence() *RestoreEpochFence；CurrentEpoch() int64；LoadEpoch(epoch int64) error；Issue(credentialID string) (CredentialRecord, error)；Reissue(credentialID string) (CredentialRecord, error)；Authenticate(credentialID string) error；MarkBackup() BackupMark；LastBackup() (BackupMark, bool)；RestoreFromBackup(mark BackupMark) (RestoreReport, error)；Credential(credentialID string) (CredentialRecord, bool)；Stats() FenceStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 签发要求凭据标识非空，重复签发返回 ErrCredentialExists；每条记录携带签发时的代际与从 1 起单调递增的签发序号。
2. 当前代际从 1 起；外部只能把它推进到不小于当前值，写入更小值返回 ErrEpochRegression 且保持原值，零或负值返回 ErrInvalidRequest。
3. 认证要求记录存在且未被栅栏标记；已标记返回 ErrCredentialFenced，未知返回 ErrCredentialNotFound。
4. 备份水位记录当前代际与当前签发序号，可多次生成，最近一次水位可查询；签发序号超过已签发数的水位视为非法，水位代际非正或序号为负同样非法。
5. 从备份水位恢复时，新代际必须严格大于恢复前的当前代际，不得直接采用备份里的代际值；若备份水位来自更早的恢复点，也只能以外部当前代际为基准继续前进。
6. 恢复后，代际高于备份水位或签发序号晚于备份水位的凭据一律标记为受限，认证拒绝，直到重新签发；受限记录保留原代际，便于审计核对。
7. 恢复只增加受限标记，不得解除已有受限状态；解除只能逐条重新签发。
8. 重新签发保留凭据标识，写入当前代际与新的签发序号，并清除受限标记。
9. 恢复前的凭据只要代际不高于水位且序号不晚于水位，恢复后仍然可用，其代际与序号不得被成组改写。
10. 恢复过程中并发的签发必须落在恢复后的代际，不得被恢复覆盖，也不得产生重复签发序号。
11. 快照保留代际、签发序号、凭据记录、备份水位与计数；快照恢复拒绝低于当前代际或低于当前签发序号的内容，返回 ErrEpochRegression，且现有内容不变。
12. 快照恢复拒绝空载荷或无法识别的载荷，返回 ErrBadSnapshot，且现有内容不变；统计返回凭据数、受限数、当前代际、已签发数、备份与恢复次数，口径按当前记录实时汇总。

硬约束：代际与签发序号只增不减；恢复栅栏与签发必须原子，不能出现介于两个代际之间的记录；快照往返不得让代际或序号回退；重放旧备份不得让任何已受限凭据重新可用。

请交回恢复前后代际的推进值、备份水位两侧凭据的认证结论，以及重新签发前后的受限标记变化，并给出恢复后仍需重新签发的凭据清单。

## 运行方式

```bash
go test ./...
```
