# 安装组合、停用恢复与权限边界

2026-12-29 在 [`c98ae99b`](https://github.com/Yui100901/matrestra/commit/c98ae99b5f3aef10eee1b7a8ad603152b0173dbc) 实测 [#47](https://github.com/Yui100901/matrestra/issues/47)。Windows 11 amd64 和 Ubuntu 24.04（WSL2，Linux 6.6.87.2 amd64）各跑 12 组，五对精简与全量子集、全量停用 AI、全量同时启用均通过下述安装检查。两个平台使用同一台电脑。未做现场切换、容量或推广验收。

## 每组实测

[逐项对照表](verification/installation-matrix.tsv)每列是一套安装，列名为“构建标记/启用组合”。开头列出两端主程序的 SHA-256 和独立结果。两轮的模块、表、HTTP 状态和审计计数逐项一致后，才合成这张表。横线表示该列未编入、没有该表或该步骤不适用。

| 启用组合 | 已启用模块 | 精简包 / 全量包实际表数 | 精简包 / 全量包返回 404 的接口数 | 每组启停审计 | 授权后读取 |
| --- | ---: | ---: | ---: | ---: | --- |
| 授权中心 `license` | 8 | 77 / 238 | 335 / 25 | 18 | 商业许可列表 |
| 项目构建 `delivery` | 9 | 129 / 238 | 202 / 25 | 21 | 项目构建任务 |
| 服务监控 `services` | 4 | 51 / 238 | 367 / 25 | 6 | 服务列表 |
| 设备看板 `sensors` | 10 | 83 / 238 | 317 / 25 | 24 | 设备观测列表 |
| 群控 `iot` | 16 | 112 / 238 | 275 / 25 | 42 | 群控历史 |
| `complete/without-ai` | 27 | — / 238 | — / 9 | 75 | 上述五项 |
| `complete/all` | 28 | — / 238 | — / 9 | 78 | 上述五项 |

精简包启用全部编入模块。全量包编入 28 个模块，表数包括迁移版本表和 SQLite 内部表。每组都用实际程序的 `modules` 输出、运行中模块状态、只读 `sqlite_schema` 和迁移台账核对[装配清单](../web/assemblies)。

每组在启用后向[管理端契约](../web/src/api/generated.ts)中的 450 个方法和路径发送无会话请求，排除初始化、登录和退出，写方法只发送空对象。返回码逐条列出。全量子集有 9 个未编入的样例接口和 16 个停用时隐藏的邮件接口返回 404。其余接口可能先拒绝无效输入或过期确认。此轮只核对路由响应，授权判定另用真实登录和有效查询验证。

## 权限与重启

1. 每组从独立空库建 east、west 两个空间，核对 east 的 manager、developer、tester、publisher、approver 五个成员。管理员用引导码建立，无初始业务授权。尝试停用最后一名管理员返回 409。普通成员 developer 首次改密后登录。
2. 新装只启用 platform、iam。按依赖启用对应模块，复制业务角色后绑定完整四维范围。开发成员切换到未加入的 west、复制角色和操作模块均返回 403。尝试停用仍被依赖的目录模块时预览不给确认值。每次成功的启停确认重放均返回 409。
3. 初装、未授权、停用、停用后重启、撤权时，业务查询均返回 403。授权、授权后重启、恢复模块时均返回 200 和空业务列表。每次同时核对 `/me` 的当前空间、可用权限与资源权限。停用按逆依赖顺序进行。服务退出后重跑迁移，再启动、恢复并撤权。按模块和顺序核对每个平台 375 条成功启停审计，并按同一绑定编号核对授权和撤销。
4. 五个精简包另在同一目录换用本次全量程序启动。新增模块保持停用，原角色和修订不变，已撤权查询仍返回 403。这里只验证同提交扩装和重复迁移，未执行跨发布版本升级。

## 独立回归与限制

- Windows 全量宿主的 37 项测试覆盖 R1–R7、排空重启、队列重验、停用期不补跑、订阅撤权、MQTT 重启、助手隔离与十室双应用。Linux 复跑这 37 项，另加部署、回执及安全重试等 15 项，52 项均通过。部分用例使用受控时钟和合成对象。安装组合只做业务读取，业务写入由独立用例核对。
- Windows 管理端使用 Node.js 24.24.0 和 Chrome 159.0.8154.113。U1–U3 两套样板共 96 个视口与缩放组合，覆盖首访、深链、键盘、触控模拟及错误恢复。真实授权、许可续期和图编辑另外运行。导航检查覆盖基础包和全量停用时各 41 个入口、38 个入口实时撤权、20 项在线停用及 3 项退出登录。
- `license`、`complete` 的 L1、L2、U2 均通过。浏览器、审计、只读 SQLite 和回环 HTTPS 客户端核对三机争两席、到期清零、续期重试、换机与撤销。十室用例核对两个应用和在途撤权。群控按操作和批次编号核对历史与审计，发送前后中断均没有重复下发。
- 文件交付两包都跑了发布页面、跨项目模板、单机重试和失败后当前版本检查，远程传输使用替身。另在 Linux 非 root 进程运行 [SSH 执行器测试](../internal/modules/delivery/runner/stage_test.go)，经真实回环 SSH 在临时目录切换文件、目录、原始文件，回读原件并拒绝损坏输入。独立审批和两目标原件回滚的完整历史记录见 [P4 的 B1](p4-verification.md)。本次没有重跑外部 Jenkins 或生产目标。
- 全量启用只说明模块能进入启用状态。无 AI 组合单独验收，P6 标记为未选装。额外在空 PATH 和停用助手时验证手工图编辑与回环监控。选装 AI 的审批、回执及未测范围见 [#46](p6-verification.md)，容器双机互通见 [#42](containers.md#验收与复跑)。本轮没有连接外部模型、Docker 主机、客户硬件或真实生产 Broker。[现场核验](batch3.md)仍单独跟踪。

## 复跑与清理

使用干净检出、Git、Go 1.27.5 和 Python 3.11 以上版本。从仓库根目录准备执行器与主程序。可以在同一构建机上交叉编译两端。构建步骤核对版本信息、编译标记、目标平台和 `CGO_ENABLED=0`。将对应目录连同其中的 `builds.json` 交给相同提交的目标系统执行。

```sh
go run ./tools/executors
python -B tools/installation_matrix.py build out/windows --os windows
python -B tools/installation_matrix.py build out/linux --os linux
```

在 Windows 运行第一条，在 Linux 运行第二条。Windows 可用 Git Bash，避免旧版 PowerShell 重定向时写入 UTF-16。每次执行重新核验程序摘要。两端 JSON 以 UTF-8 保存后，在同一检出运行后面三条。仅复核一端时可单独运行对应的 `check`。

```sh
python -B tools/installation_matrix.py run out/windows > out/windows.json
python3 -B tools/installation_matrix.py run out/linux > out/linux.json
python -B tools/installation_matrix.py check out/windows.json
python -B tools/installation_matrix.py check out/linux.json
python -B tools/installation_matrix.py compare out/windows.json out/linux.json > out/comparison.tsv
```

`python -B -m unittest discover -s tools` 包含缺组、重复、版本不符、缺表、路由错误、少重启、撤权后放行和跨平台差异等反例。缺项、中断和校验失败须保留失败信息，不能用另一轮补齐。重跑会生成新密钥和数据库。每个宿主仅监听随机回环端口，正常退场后回收临时目录。只保留本次构建与脱敏清单，原始日志和临时身份不提交。

独立回归按[控制台说明](web.md)准备浏览器、OpenSSL、Node 与页面构建。需要先构建核心包以及 `lab-core`、`lab-full`、`license`、`delivery`、`services`、`sensors`、`iot`、`complete`、`engine`、`rooms`、`flows` 页面。下列命令从仓库根目录用 sh 执行。

```sh
set -e
common="R[1-7]|PlanFence|RestartDuringDrain|HTTPInstallParity|WorkerDrain"
common="$common|DeliveryExternalResumeSkipsPausedCycle|ProductScheduleRestartAndRevoke"
common="$common|NotificationSuspendRestart|SpaceLifecycleScheduleIsolationAndNoCatchup|AssistantModuleGate"
common="$common|AssistantProductionApprovalIsolation|BatchPauseAndReceiptAfterModuleStop"
common="$common|BatchFrozenRevisionWavesAndRevocation|MQTTBrokerRestartAndPause|LogSubscriptions"
common="$common|OpenThresholdSubscriptionDoesNotImplyRead|OpenTenRooms|SceneRestrictedCallerRevokedAtDelivery"
common="$common|HTTPSObservationRevokedBeforeDelivery|SessionSourceAndRevocation|SeatsSimultaneousAndRestart"
common="$common|LicenseBatchBoundaryAndRestartReceipt|BuildRetryRestartAndStop|AuthorizationAuditRollback"
common="$common|OpsIntervalSkipsBacklogAndRechecksTrust"
go test -tags complete -count=1 -timeout 12m ./internal/host -run "^Test($common)"

# Linux 普通用户额外运行
extra="DeployLossUsesJournalInsteadOfReplayingWrites|DeployPolicyAndPlatform"
extra="$extra|ServiceReleaseSeparatesActivationFromAttempt|ServiceReleaseShowsActivatedUnhealthy"
extra="$extra|ServiceVersionCheckRejectsStaleProductionRequest|NoStandaloneDeliveryOrProductionReviewAPI"
extra="$extra|SingleDeployRetry|SingleDeployRetryGuards|OpenRestrictedCommandReceiptsAndUnknown"
extra="$extra|BatchRecoveryBeforeAndAfterIssue|BatchMixedSettlementAndSafeRetry"
extra="$extra|BatchRetryRechecksLatestBeforeNextWave|BindingTransferRecallAndLowerLimits"
extra="$extra|DeviceReceiptIsAtomicWithEffect|DeviceReceiptSurvivesRestart"
go test -tags complete -count=1 -timeout 12m ./internal/host -run "^Test($extra)$"
go test -count=1 -run '^TestSSHStageAndRollback$' ./internal/modules/delivery/runner

# Windows 桌面运行
for tag in delivery complete; do
  MATRESTRA_TEST_RELEASE_WEB="$tag" go test -tags "$tag" -count=1 ./internal/host \
    -run '^Test(ReleaseConsole|ServiceRelease|ServiceVersionCheck|NoStandaloneDeliveryOrProductionReviewAPI)'
done
cd web
for test in layout live-lab authorization engine center-layout license-center rooms clients batches telemetry services module-checks delivery navigation-access; do
  node "tests/$test.mjs"
done
node tests/batches.mjs complete
node tests/telemetry.mjs complete
```
