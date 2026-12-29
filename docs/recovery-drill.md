# 从快照恢复并核对外部结果

同一数据目录正常重启时，保留有效租约和已提交的回执。恢复历史快照时，先假定备份之后有新的吊销、续期、发令、部署或审批。数据库不能撤回已经发生的外部效果。即使快照中显示“排队”，原服务也可能随后完成了操作。

## 先决定恢复路径

| 现场 | 处理 | 可以继续的证据 |
| --- | --- | --- |
| 进程意外退出，本机持久卷可读 | 保留数据库、同目录 WAL 和管理文件，使用原程序、密钥及配置重新打开原目录。不要手工删 WAL 或把单个数据库文件复制到别处运行 | 完整性检查通过，只有一个进程持锁，已有租约、续期回执与指令状态符合预期 |
| 原库缺失、受损或必须回到某个时点 | 停止原调度器，隔离所有副本，恢复到空白的新目录 | 备份校验通过，恢复库处于冻结状态，原目录和备份均保留 |
| 主密钥、文件、签名清单、迁移台账或模块组合不匹配 | 停在隔离环境，找回匹配的材料或改用其他已核验的完整备份 | 重新校验通过。不能换一把新密钥、改台账或仅拷贝缺失部分绕过校验 |

记录停服时刻、快照时刻、最后一次已知提交、外部系统最后一笔记录和每个证据来源。先隔断设备、Broker、Webhook、SSH、外部任务、Agent 与公共管理入口。不得同时运行两份调度器。校正时钟和时区，估算数据卷、恢复目录、临时校验目录和 WAL 的空间余量。使用受限测试目录和独立托管的密钥，备份本身不提供静态加密。

## 在同版程序上执行离线核对

以下 PowerShell 示例假设原服务已停止，操作者持有备份权限。路径仅作示例。`snapshot` 与 `isolated` 必须是未占用的新路径。已有备份时跳过创建步骤。每一步单独检查退出码，失败后保留原件并停止。

```powershell
$bin = '.\out\matrestra.exe'
$key = 'D:\keys\drill.key'
$source = 'D:\drill\source'
$snapshot = 'D:\drill\snapshot'
$copy = 'D:\drill\isolated'
& $bin backup create $snapshot --data $source --key-file $key
if ($LASTEXITCODE) { throw '创建失败' }
& $bin backup verify $snapshot --data $source --key-file $key
if ($LASTEXITCODE) { throw '校验失败' }
& $bin backup restore $snapshot --data $copy --key-file $key
if ($LASTEXITCODE) { throw '恢复失败' }
& $bin reconcile list --data $copy --key-file $key
```

核对 `manifest.json` 和 `manifest.mac`、模块列表、迁移版本、文件摘要以及 `recovered.json` 中的非敏感设置。在线备份不保留实际监听地址。另行找回受管目录之外的宿主日志、证书、部署和连接策略，重新检查指纹、凭据版本与配置。以 [存储规程](storage.md) 的完整验证结果为准。冻结库启动应被拒绝。

记录 `reconcile list` 返回的 `Instance`、`Frozen`、`Pending` 和指标。按项目、目标、操作号、消费者和因果标识查询外部独立证据。以下是三种不同记录的示例，不能逐行批量照抄。

```powershell
& $bin reconcile job JOB_ID confirmed --data $copy --key-file $key
& $bin reconcile event MESSAGE_ID CONSUMER abandoned --data $copy --key-file $key
& $bin reconcile request REQUEST_ID abandoned --data $copy --key-file $key
```

- `confirmed` 需要证据表明对应效果已完成。`abandoned` 表示停止处理该条记录，会写失败审计。两者均不会重发命令。需要独立核验的任务不能用普通放弃代替核对。
- 缺少模块回执的 `request` 只允许在冻结或排空时明确放弃，通用命令不能代写成功回执。保留原件和外部实际结果，另行记录人工处置。
- 若待办的实际结果仍不明，保持冻结。没有平台待办也不能证明设备、许可、审批或生产版本已一致。先完成独立核对并保留证据，再进行下一步。

重新执行 `reconcile list`，确认待办清空、实例号匹配、原服务仍隔离。将下方实例号替换为报告中的真实值。解冻后仍只允许受控管理端及逐项核验所需的连接。

```powershell
& $bin reconcile resume INSTANCE_ID --data $copy --key-file $key
if ($LASTEXITCODE) { throw '尚未解冻，请保留副本并重新核对' }
& $bin reconcile list --data $copy --key-file $key
```

旧会话、临时登录凭据和旧确认票据失效。恢复钩子、解冻和 `reconcile.resume` 审计在同一事务提交。发生写入失败时检查冻结标记、空间和数据库状态，修复根因后重试。大库需单独验证写事务时限。若模块保留 `review` 或 `verify` 记录，按原目标补齐独立证据，不要把所有状态改为成功。

## 逐项核对和开放

| 对象 | 核对证据 | 开放条件 |
| --- | --- | --- |
| 人员、审批和自动化身份 | 备份后停用的账号、角色、委派、凭据、复核人、目标修订和已消费的审批 | 先让受控管理员重新登录。按外部台账恢复应有的禁用和撤权，必要时轮换密码、访问凭据及会话。已执行审批只留历史，仍需执行则重新申请和复核 |
| 节点分组 | 现场成员、节点修订、角色、申请人及复核人的当前权限 | 解冻时作废旧的待批、已批及普通目标快照，保留分组和审批记录。核实后[重新冻结目标](resources.md#分组与冻结目标)，高风险目标需另一人重新批准。若恢复包仅[离线保留节点历史](modules.md#保留节点历史后缩小安装包)，首次启用该归档修订时执行相同处理 |
| 许可和席位 | 许可编号、状态、原截止、续期请求号、绑定代次、席位、离线宽限的最晚截止 | 临时席位已清空，可用密钥转为[恢复待核对](licenses.md#历史快照的许可核对)。只逐条恢复确认有效的许可。恢复后重新登记、激活和心跳。已入账请求核查原回执，禁止重复加时 |
| 设备动作 | 原操作号、尝试号、设备代次、现场读数、设备本地日志、迟到回执 | 旧身份暂停，旧投递队列移除。快照中的排队、已发和已接收动作均标记 `unknown`。在[设备动作](actions.md)登记人工结论。证据不足保持待核对，不能补发来验证 |
| 执行图与发布 | 原任务、因果标识、运行版本、主机指纹、服务路径、槽位、原件与目标摘要、已保存的健康结果 | 保留物理目标锁。在[部署详情](deployment.md)选择“核对目标”，确认是否会在原基线上标记放弃。网络不可达或摘要不符时继续待核对。实际版本匹配后按保存的回执结案，不重新切换或重跑健康检查 |
| 场景调用 | 父子调用号、流程运行号、设备操作号、现场读数和已有回执 | 未决调用及目标转为“结果待核实”，保留已知终态及幂等记录。相同请求键只返回原记录。已有设备动作时在动作页核对。快照还没生成设备动作时，按原操作号在独立台账核实，不用重发来试探 |
| 分批运维和定时计划 | [运维记录](operations.md)中的目标、批次、尝试号、终端输出、最近一次实际执行时间 | 未能确认的派发与重试转为待核对，历史失败不再允许直接重试。按目标登记独立证据。旧预览失效，计划保留定义且暂停。核清执行时隙后重新预检并保存计划 |
| 容器和邮件 | [容器](containers.md)的实际目标、镜像摘要、操作号和锁，以及[邮件](notifications.md)的中继记录和送达凭证 | 排队或执行中的容器变更保留目标锁并进入复核。旧邮件即使在快照中排队也按结果未知处理。核清后再启用通道，重新验证收件地址和订阅范围 |
| 服务探测与 SSH 监控 | [服务](services.md)的探测地址、身份和间隔，以及 [SSH](ssh.md) 指纹、采样和历史保留设置 | 探测与后台采样暂停，先核对目标再重新启用。历史到期清理独立暂停。进入“服务器管理 → 监控策略”，检查天数和待删范围后再恢复清理。可继续关闭后台采样。恢复采样会跳过错过的周期 |
| 规则和调度 | 已执行的时隙、已投递事件、下游运行、仓库基线、外部任务上报凭据 | 保留[执行图规则](graph-rules.md)定义，启用中的规则暂停并提升修订。核对完成后逐项重新启用，检查下一次执行时间。关闭原流程只结束协调状态，不补跑下游步骤，不替代部署或设备核对 |
| 仓库与数据保护 | [仓库触发](repositories.md)绑定、最后提交、项目备份介质、实际保留点及清理计划 | 回调和轮询暂停。核对来源后重新绑定当前规则修订。核实[项目数据保护](project-data-protection.md)的未决任务和实际副本后，重新保存计划，确认下次备份时间。重开自动清理前再次核对可删除范围、保留和已验证的恢复点 |

核对 `reconcile.job.checked`、`reconcile.resume`、`scenes.unknown`、`actions.reconcile.executed` 或 `actions.reconcile.not_executed`、`delivery.reconcile`、实际结果和 `engine.review.closed` 对应的对象与时间。重复提交旧复核值不得产生第二次效果。只有关键待办已核清、原服务保持停用、可能重入的入口均已重新鉴权、外部版本一致且复核人签字后，才逐项放开网络和调度。若仍有差异，撤回新增入口并记录补偿，保留本轮审计。需要重做时重新选择有效备份并恢复到另一新目录。

## 复跑隔离回归

在仓库根目录使用 Go 1.27.5，并确保 Git 命令可用。下列用例仅用临时库、临时本地仓库、随机测试密钥、回环监听、隔离子进程和内置传输夹具。生产策略在执行图中生效，远端切换由内存夹具代替。测试不使用真实生产主机、外部数据库服务或硬件。

```powershell
$env:GOMAXPROCS = '3'
$env:CGO_ENABLED = '0'
go test -tags complete -count=1 -v -run '^TestRecoverySnapshot' ./internal/host ./internal/platform/store ./internal/platform/remote
go test -tags complete -count=1 -v -run '^Test(BackupVerifyRestore|CrashBeforeDelivery|RestoredWorkRequiresReconciliation|GraphLostLeaseNoSecondSend|DeployLossUsesJournalInsteadOfReplayingWrites|MQTTBrokerRestartAndPause|HTTPSActionsRecoveryAndLateResult|RestorePendingAuthority|SeatsSimultaneousAndRestart|CancelDuringHandshake)$' ./internal/platform/store ./internal/platform/work ./internal/host ./internal/modules/ssh/transport
```

选装 Agent 时，先按 [Agent 构建说明](../agent/README.md) 在 `agent` 目录完成构建，使用支持的 Node 24 版本，再从仓库根目录运行。

```powershell
$env:MATRESTRA_TEST_AGENT = (Resolve-Path -LiteralPath .\agent\dist\worker.js).Path
go test -count=1 -v -run '^Test(InstalledAdapter|RejectedWorker|AgentIsolationAndExit)$' ./internal/modules/ai/agent
```

## 演练记录

| 字段 | 记录要求 |
| --- | --- |
| 时间和范围 | 实例代号、构建、模块、数据量、备份和恢复时间、最后已知正确提交、首次就绪、业务重新开放时间 |
| 数据缺口 | 备份到停服间的操作号、外部流水、已补录与无法核实的条数。未知范围标成未知，不填零 |
| 外部结果 | 原请求号、目标、版本与摘要、证据位置、处置、补偿、剩余风险及责任人。不保存明文密钥、密码或令牌 |
| 决议 | 同意开放的模块、仍隔离的模块、复核人、下一次核验时间、原件留存位置和回退方案 |

一次 Windows 本机小样本中，14 模块混合库备份加校验约 293 毫秒，恢复到冻结副本并打开约 144 毫秒。原库在备份后补记了一条设备执行结果和一次切换成功。恢复时两者均需人工核对，核对完成后仍只有一次发送和一次切换。另一次强制退出留下 535632 字节 WAL，约 11 毫秒打开，已提交记录保留，未提交修改未出现。测量不含排障、人工核对和真实流量切换时间。

2026-12-29 在 Windows 本机用完整装配运行上面的快照专项，宿主 15 项、存储和远程各 1 项通过。下表按风险列出修复前后的对照。对照中的主机、邮箱和设备均为隔离夹具。

| 恢复时的现场 | 修复前 | 同一场景复测 |
| --- | --- | --- |
| 旧定时计划和运维批次 | 旧计划多发两次，未结束的批次没有转交复核 | 已过三个周期仍无新增派发。核对后重新保存计划，下一周期仅执行预期的两台。部分失败、排队和已接受重试分别验证 |
| 已投递邮件和已执行容器操作 | 旧队列将邮件误记为取消，容器操作留在队列 | 邮件结论保持未知且不重发，容器保留一把锁，删除旧预览并等待复核 |
| 无需凭据的 HTTP 探测 | 恢复后仍访问原地址 | 目标在原时间线只收到一次请求。重新审核并启用前没有新请求 |
| SSH 默认采样和按天清理 | 恢复后自动派发采集。已暂停采样的空间也会删除过期历史 | 默认、按天和已暂停三种策略均未调度或删除。恢复删除需要按当前样本预览和确认，可继续暂停后台采集 |
| 场景等待子流程、尚未下发 | 原实例已经成功的同号命令在设备重新登记后再次出现 | 同库重启只下发一次。旧副本解冻后两轮推进及同键调用均未再下发。补测不含流程和不含设备的两种精简装配 |

后续补测 `TestRecoverySnapshotNodeGroups` 和 `TestRecoverySnapshotRetainedNodeGroups`。原库在备份后补批一条请求并撤销审批权，恢复旧副本后曾能重新取得审批票据并通过旧目标校验。修复后，旧目标无法通过提交、预检、延迟派发和计划复核。另测离线保留节点、用精简包备份并恢复、再装回节点模块。解冻或重新启用时若最后的审计写入失败，作废处理一起回滚。新审批经过正常停启和同库重开仍有效。两项测试只检查授权，未向设备发令。

真实容量和磁盘耗尽、宿主断电、长期积压、实际硬件动作、外部 Broker 集群、真实 SSH 目标上的切换、生产凭据轮换以及完整业务恢复时长仍须在授权的独立环境验证。SQLite 页数上限只模拟库写满，不能证明文件系统或磁盘控制器的故障行为。
