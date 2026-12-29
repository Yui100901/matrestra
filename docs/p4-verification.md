# P4 项目构建与发布验收

> 本文保留 B1 和 U3 旧构建的验收清单和实测结果。独立生产审批仅适用于当时的版本，当前文件部署和原件恢复使用[项目执行图](production-releases.md)。

[计价服务模拟验收（#302）](pilot-release.md)记录容量预检、双机停批、原件回滚、丢回执对账和部署详情复查。

[规划 #1](https://github.com/Yui100901/matrestra/issues/1) · [审批与回滚 #41](https://github.com/Yui100901/matrestra/issues/41) · [交接与撤回 #43](https://github.com/Yui100901/matrestra/issues/43) · [逐项记录](verification/p4.json) · [逐作业复跑](jenkins-migration.md)

2026-12-24，`delivery` 和 `complete` 分别从独立空库和空白 Jenkins、Gitea 实例完成 B1。五个独立阵序账号按职责完成项目、授权、触发、构建、跨机交付、发布与撤回。两种组合都观察到 **A/A → B/A → A/A**，恢复时沿用原始文件，没有重新构建。全程只操作隔离目标，未切换生产流量。

## 构建与范围

- **B1** 使用 [2278d59](https://github.com/Yui100901/matrestra/commit/2278d593ce93fded39efb618a4a6b52b1dc99dec) 的 Linux amd64 主机测试程序，Go 1.27.5，`CGO_ENABLED=0`，`-trimpath -ldflags="-s -w"`。Ubuntu 22.04.5 LTS，内核 6.8.0-138-generic，Git 2.34.1、Git LFS 3.7.0、Docker 28.1.1、Gitea 1.22.3、Jenkins 2.510、Java 21、SSH 端 Python 3.12。两种编译标记均在进程内装配 platform、iam、catalog、nodes、vault、ssh、projects、engine、delivery。Docker 只提供隔离的测试主机。
- **U3 和交付页面** 使用 [a9b6288](https://github.com/Yui100901/matrestra/commit/a9b6288883764fc81c72f155c2c11b69905ab96f) 的 Windows amd64 主程序与对应控制台，Windows 10 19045，Go 1.27.5，Node.js 24.13.0，npm 11.6.2，Chrome 159.0.8154.59。两次源提交之间只增加文档和浏览器测试，服务和前端产品代码相同。`complete` 编入 16 个模块，U3 只启用基础模块和 engine，B1 只启用上述九个模块。
- 服务端和浏览器分开取证。主机用例运行真实模块、SQLite、后台作业和 SSH 传输，调用应用服务并通过 HTTP 接收真实 Gitea 推送。浏览器用例以真实会话操作页面，双会话生产审批测试使用 SSH 测试替身。没有把页面测试算成实机传输。

| 组合 | 构建 | SHA-256 |
| --- | --- | --- |
| U3 | `engine-windows-amd64` | `5b7d8f223467c097dc51c86674f0fa04ee09ce153f1a78464ae3bfb1ca13e6cc` |
| U3 | `dist-engine` | `76ddc855af25b6a0bb4253b4b5ddd4b53a043fdc3e45ae601b05740e6b01cd2d` |
| U3 | `complete-windows-amd64` | `3822b014ee17d5c7788df8a4973f6c72f6085696e1eabcb5d95fe36be41cd2ec` |
| U3 | `dist-complete` | `b1b326ac02c80767ac9f44ae7a863ebebe83385f3e7324ec46e7e6b4145aad6f` |
| B1 | `delivery-host.test-linux-amd64` | `eb5c883d3bed8a72660fd5eb58cb8fabd6b963154bffe391b8f45ea60cdbc862` |
| B1 | `complete-host.test-linux-amd64` | `b3c5b242bb059f029f28a2ccfa9fead9d245b8d6380ca2ad8f9a562f70cda4fd` |
| B1 页面 | `delivery-windows-amd64` | `7837ab4755f0318fcc4ff5385f0f42076e160405f2d7ea6245d9b8889faff24c` |
| B1 页面 | `dist-delivery` | `487067cf10bd603c7dec9bcb2da8ba92f344d421499e0c75aa4930c8fe2c01f6` |

两份 Linux 测试程序在本机计算的摘要均与服务器上的上传件一致。网页按区分大小写、使用正斜杠的相对路径排序，对 `index.html` 和 `assets` 下每个文件的 SHA-256、两个空格、相对路径及换行组成的清单再取 SHA-256。Windows 的 `complete` 主程序和页面在两套测试中的摘要相同。

### 复核原始构建

本次在 Windows 上交叉编译。实测普通检出统一改为 CRLF 后，五个程序的摘要都发生了变化。源文件和嵌入的 SQL、JSON、Python 脚本在验收时有不同的换行格式。用[当时的换行清单](verification/p4-build.attributes)在两个独立工作树中重新检出，逐项比较 511 份构建输入，分别重建两份 Linux 测试程序和三份 Windows 主程序，五个摘要均与上表一致。

以下命令在仓库根目录的 PowerShell 7.4 及以上版本的新会话中运行，使用 Go 1.27.5 和尚未占用的 `out/p4-receipts` 路径。仅在复核这两次历史构建时传入清单，不会改动常规检出配置。请保持原有安装的迁移文件字节不变，平台会核对历史 SQL 摘要。

```powershell
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$attr = (Resolve-Path docs/verification/p4-build.attributes).Path.Replace('\', '/')
$base = (New-Item -ItemType Directory -Path 'out/p4-receipts').FullName
$env:CGO_ENABLED = '0'
$env:GOARCH = 'amd64'
$env:GOOS = 'linux'
git -c "core.attributesFile=$attr" worktree add --detach "$base/b1" 2278d593ce93fded39efb618a4a6b52b1dc99dec
foreach ($tag in 'delivery', 'complete') {
    go -C "$base/b1" test -c -trimpath -tags $tag '-ldflags=-s -w' -o "$base/$tag.test" ./internal/host
}
$env:GOOS = 'windows'
git -c "core.attributesFile=$attr" worktree add --detach "$base/ui" a9b6288883764fc81c72f155c2c11b69905ab96f
foreach ($tag in 'engine', 'complete', 'delivery') {
    go -C "$base/ui" build -trimpath -tags $tag -o "$base/$tag.exe" ./cmd/matrestra
}
Get-ChildItem -LiteralPath $base -File | Get-FileHash -Algorithm SHA256 | Format-List Hash, Path
git worktree remove out/p4-receipts/b1
git worktree remove out/p4-receipts/ui
```

核对后回收 `out/p4-receipts` 中的五个文件和临时目录。脚本仅构建程序，不会启动服务或连接演练主机。网页摘要由 [recordBuild](../web/tests/runtime.mjs) 对实际加载的构建目录单独计算。

## 两份自由风格作业

旧端是[新建的 Jenkins 自由风格作业](../testdata/acceptance/p4/jobs.groovy)，使用合成输入。旧作业在 Jenkins 内部检出 Gitea 的指定提交，独立完成测试、归档和跨机传送。阵序使用与 Gitea 远端核对过的本地发布克隆。两端执行对应仓库内同一版本的测试脚本。每套环境首次运行是 Jenkins 构建 1，撤回后固定相同提交再次运行是构建 2，四个作业实例的两次运行均为 SUCCESS。

| 组合 | 作业 | 双跑提交 | 阵序手动构建 | 盘点与交接索引 |
| --- | --- | --- | --- | --- |
| delivery | `site-check` | `f7ba4a60e9bd6e8975f40a398f0741e66ac1c56a` | `NNPIJHYP4WHTGQCUEGCSUH2EGR` | `TX52X5BMBCPCZL7DDDA4REPZJG.1–7` |
| delivery | `catalog-package` | `4e9844aa6c1700f4cad4bc02b6a5b5078c37ef58` | `KUA4PHQUTUVPPUDW6XIVL3GAMU` | `23QKLUDZFPU4A2OEQZYZR4UQ23.1–7` |
| complete | `site-check` | `8b5f1558c1f831f2dbf0c3245a41983684b9cd21` | `R4S4N557RNBSBEIQALVM24RKSH` | `RFM3MVA6GEH77DET4MKXIX5UM3.1–7` |
| complete | `catalog-package` | `66bd5af82b6e96d87b531eded11f493dc21a7160` | `POWBSGRJGV4DRTO6USQKV2I6BW` | `LUM5JAXYWN5DGWU2HW42VIKOKR.1–7` |

- `site-check` 无业务参数，检查标题 `site-ready`，只归档 `product.txt`。两套环境双跑和恢复时的文件 SHA-256 均为 `745c208e52b3b11d2479cabd00da82f7a086273963926e683a52999a566c2365`。
- `catalog-package` 输入公开文本 `FLAVOR=canary` 和布尔 `VERBOSE=true`。旧作业通过受限 SSH 接收端写入，阵序由测试账号的上游规则只传递选中的原件。两端逐字节核对 `A catalog-ready canary true` 和末尾换行，SHA-256 均为 `96598256bee6ef0211bc18b66ce3b1212cae6171529f78694b2ac842f9bfc21d`。测试机读回 B 的 SHA-256 为 `5fb2290ccc88246dcd477fb4ea5c6a5b31ec8e38ef4f32eabbe4f6ee08e4e2ca`。
- 每个作业均经历盘点、同提交对照、停旧、放新、冻结新、准许恢复旧、结束七次修订。以作业标识和修订号查交接证据。逐项记录还列出成员、机器、构建、上游、部署、原件和检查的关联标识。

## 推送与审批

每次推送产生新提交，先收到 HTTP 202。将 Gitea 原签名、投递号和正文原样重投，收到 HTTP 200 和相同跟踪号。每次只新增一个父图运行。两次人工对照加三次推送共五个构建，撤回期间再次尝试也未增加。两次 A 的提交号不同，内容相同。发布及回滚明确使用推送生成的那一份 A。

| 组合 | 推送 | Gitea 投递号 | 父图运行 | 原件 |
| --- | --- | --- | --- | --- |
| delivery | site-check A | `1d706169-7ad9-4650-bcb2-78b1daf78d87` | `OYZER2RIFSB2PEUH5G5NIUZBGO` | `MZBE6JPH5AMWVBLZO4TWLU5X74` |
| delivery | catalog-package A | `5a4c0e24-5128-48f4-99e2-c253985d4848` | `VDYCWWKMITEAQ6BRW75UQFITKG` | `LNCY2RHEFJWRVAZ7EN7SBYVOTG` |
| delivery | catalog-package B | `5c5dceb0-0a49-48a9-88e5-965636e95812` | `GQBTDQJTZ3EIPDNCSF4VUNZQ37` | `R3TGFZL2SVHZZWTADIPJ5UM6HG` |
| complete | site-check A | `105e33a2-ae29-4a92-a0ca-f54b6a89c919` | `LAL6KKU625FWR4FAISSIUOHRS3` | `A2RUTXMHPLSVAKWGJLXACR7SGD` |
| complete | catalog-package A | `4125d8b4-dcfd-4ac8-9f6f-fce5eae4686e` | `JUGDEG4DHAIYOGBXGCA2PXGZ6P` | `XB5K5ZRQ4S5NDRMAYGE5JZCMYT` |
| complete | catalog-package B | `310bc9ac-88a4-4a97-b0a3-f9b74f7da319` | `5LQAOYHM7EO3HF52PBPDMHENUQ` | `MC4UHJHTGOQ67VTKUQDR3NXSZ3` |

管理账号创建成员并撤销临时登记权限。开发账号只有构建机连接和两个签名引用，测试账号只有测试机连接，发布账号只有两台受保护目标的连接。审批人不持有目标凭据。开发账号尝试测试部署被拒，管理、开发、测试、审批四个账号均不能提交生产发布。每次申请都实测拒绝自批和审批人代执行。每次回滚有新申请、新批准和新执行记录。

| 组合 | 结束时间 UTC | 操作与实测结果 | 申请与批准事件索引 |
| --- | --- | --- | --- |
| delivery | 05:49:37.487 | 发布 A，双机通过 | `K6SMRVOMWR5JOQK7OONPXLBDCG.FOFXKDXC5FCMYVVJZ3TZ422R2C` |
| delivery | 05:49:46.109 | 发布 B，首台健康失败，次台跳过 | `OURUETKJ3A6U6ORNYPEEMODOFU.5KHNNTMGV66GTLH22ZJOY5SCRU` |
| delivery | 05:49:48.943 | 重新批准历史 A，仅恢复首台 | `IVRHEICODRZPB2AIUFNFGULKRQ.R5HU7IKKAAIJIONQLR75WSZO6H` |
| complete | 05:51:55.479 | 发布 A，双机通过 | `XJLERYAIO2YXQQNIOPH36TSLXW.SR425KS7ZMY6HARUNH3ZETULXX` |
| complete | 05:52:03.834 | 发布 B，首台健康失败，次台跳过 | `XXLKH4BOZ4SHGRFQOV66RWNXNS.KOARZW4TO3Q6G2RE6E2PE2KG2X` |
| complete | 05:52:06.763 | 重新批准历史 A，仅恢复首台 | `FPLQBYQI3JGKZWHKUCYNICZGKP.64PV7XGW4G4AZTNTA5IB7QSHOB` |

- `delivery` 恢复时将槽位 `DLFTHMCRQBSVDG5QGZGIATRYLC` 替换为 `J7LDE5MEUUDS64GXTMS3A5SN6B`。恢复原件与首次发布同为 `LNCY2RHEFJWRVAZ7EN7SBYVOTG`，原构建 `2T3E65JFUIB4U64RUSTSKTIOAB`。
- `complete` 恢复时将槽位 `WZN7CVJ4Z62EDEELT56RHTGEIE` 替换为 `7R2DELQ5NI273Q3KAIAIUXLUVB`。恢复原件与首次发布同为 `XB5K5ZRQ4S5NDRMAYGE5JZCMYT`，原构建 `34OCI3UA337KDIANNQDHPC4T4W`。

## 互斥写入与撤回时间线

日期均为 2026-12-24，使用 UTC。旧账号只能执行固定文件接收命令。每次切换都以旧账号和新账号分别检查目录权限，对无权方实际发起写入并要求返回拒绝。切换读取入口时两个账号都没有写权。隔离的受保护目标已恢复 A 后，测试机仍保留 B 供撤回前核对。

| UTC · delivery | UTC · complete | 检查点 |
| --- | --- | --- |
| 05:48:56.926 | 05:51:09.619 | 双方无写权，开始 |
| 05:49:00.671 | 05:51:14.823 | 只允许旧作业写入 |
| 05:49:04.090 | 05:51:19.077 | 旧作业已停，队列和执行器均空，撤销写权 |
| 05:49:13.551 | 05:51:28.422 | 只允许新作业做同提交对照，读入口仍为旧 A |
| 05:49:18.500 | 05:51:35.313 | 双方均停，验证原件与目标 |
| 05:49:22.340 | 05:51:39.210 | 只允许新作业写入，读入口切到新 A |
| 05:49:51.343 | 05:52:09.198 | 撤回，双方均停，读回测试机 B |
| 05:49:53.891 | 05:52:11.782 | 仅允许旧作业按固定提交重跑 |
| 05:49:57.410 | 05:52:16.856 | 两方均停，读入口恢复旧 A |
| 05:49:59.092 | 05:52:18.287 | 复查无写权、无排队和执行中作业 |

`TestOptInP4Pilot` 在 `delivery` 和 `complete` 上分别用时 64.60 秒和 70.92 秒。各自退出后删除六个临时容器及匿名卷、专用网络、临时 SSH 镜像、凭据和目录。另行撤除调试环境，复查没有本次演练标签的容器、网络和镜像。

## 各工单与回归

以下 26 个 PR 共 83 个非合并提交。对每个 PR 核对 Verify 的最终分支提交、合并提交的两个父提交和文件树，原提交均是主分支祖先。本验收 PR 另计。

| 工单 | PR 与最终检查 | 核查内容 |
| --- | --- | --- |
| [#25](https://github.com/Yui100901/matrestra/issues/25) | [#106](https://github.com/Yui100901/matrestra/pull/106) [CI](https://github.com/Yui100901/matrestra/actions/runs/51481682333) · [#107](https://github.com/Yui100901/matrestra/pull/107) [CI](https://github.com/Yui100901/matrestra/actions/runs/51482647771) | [项目](projects.md)独立包、引用授权、跨项目隔离、并发修订和删除后共享资源仍在 |
| [#26](https://github.com/Yui100901/matrestra/issues/26) | [#103](https://github.com/Yui100901/matrestra/pull/103) [CI](https://github.com/Yui100901/matrestra/actions/runs/51476617986) · [#104](https://github.com/Yui100901/matrestra/pull/104) [CI](https://github.com/Yui100901/matrestra/actions/runs/51478785467) | [图编译](graph-compiler.md)、诊断、依赖隔离、版本和草稿 |
| [#27](https://github.com/Yui100901/matrestra/issues/27) | [#105](https://github.com/Yui100901/matrestra/pull/105) [CI](https://github.com/Yui100901/matrestra/actions/runs/51479824956) | [调度与恢复](graph-runtime.md)、等待重启、跳过、取消及失租后不重发 |
| [#28](https://github.com/Yui100901/matrestra/issues/28) | [#110](https://github.com/Yui100901/matrestra/pull/110) [CI](https://github.com/Yui100901/matrestra/actions/runs/51489226789) | [来源约束](graph-rules.md)、资源事件、试算、定时和上游去重、撤权后拒绝 |
| [#29](https://github.com/Yui100901/matrestra/issues/29) | [#111](https://github.com/Yui100901/matrestra/pull/111) [CI](https://github.com/Yui100901/matrestra/actions/runs/51491499066) | [图编辑器](graph-editor.md)、模板取消和追加、版本冲突、未知步骤及键盘操作 |
| [#34](https://github.com/Yui100901/matrestra/issues/34) | [#108](https://github.com/Yui100901/matrestra/pull/108) [CI](https://github.com/Yui100901/matrestra/actions/runs/51485376446) | [SSH](ssh.md) 指纹与凭据修订，实机使用独立凭据复验连接 |
| [#35](https://github.com/Yui100901/matrestra/issues/35) | [#109](https://github.com/Yui100901/matrestra/pull/109) [CI](https://github.com/Yui100901/matrestra/actions/runs/51488067799) | [监控](services.md)双回环 HTTP 与 TLS、超时、证书预警、维护抑制与恢复 |
| [#36](https://github.com/Yui100901/matrestra/issues/36) | [#112](https://github.com/Yui100901/matrestra/pull/112) [CI](https://github.com/Yui100901/matrestra/actions/runs/51493949266) | [日志](logs.md)五人共用采集、跨空间和撤权、续读与导出权限。实机检查文件轮转、截断和临时 journal 单元 |
| [#37](https://github.com/Yui100901/matrestra/issues/37) | [#113](https://github.com/Yui100901/matrestra/pull/113) [CI](https://github.com/Yui100901/matrestra/actions/runs/51495999978) | [运维](operations.md)五个模拟目标按 1、2、2 分批，核对阈值、失联不重发和漏跑。实机查询内核并在临时目录核对写入与越界拒绝 |
| [#38](https://github.com/Yui100901/matrestra/issues/38) | [#114](https://github.com/Yui100901/matrestra/pull/114) [CI](https://github.com/Yui100901/matrestra/actions/runs/51498162826) · [#115](https://github.com/Yui100901/matrestra/pull/115) [CI](https://github.com/Yui100901/matrestra/actions/runs/51499745620) | [多仓库锁](repositories.md)、[推送](gitea.md)、轮询、失败回执。真实推送与重复请求见上表 |
| [#39](https://github.com/Yui100901/matrestra/issues/39) | [#116](https://github.com/Yui100901/matrestra/pull/116) [CI](https://github.com/Yui100901/matrestra/actions/runs/51501830117) · [#117](https://github.com/Yui100901/matrestra/pull/117) [CI](https://github.com/Yui100901/matrestra/actions/runs/51503870939) · [#118](https://github.com/Yui100901/matrestra/pull/118) [CI](https://github.com/Yui100901/matrestra/actions/runs/51505619279) | [构建](builds.md)缺省与显式值、并行和纯命令、临时工作区、向导仅建草稿 |
| [#40](https://github.com/Yui100901/matrestra/issues/40) | [#119](https://github.com/Yui100901/matrestra/pull/119) [CI](https://github.com/Yui100901/matrestra/actions/runs/51506898110) · [#120](https://github.com/Yui100901/matrestra/pull/120) [CI](https://github.com/Yui100901/matrestra/actions/runs/51508178304) · [#121](https://github.com/Yui100901/matrestra/pull/121) [CI](https://github.com/Yui100901/matrestra/actions/runs/51509992052) · [#122](https://github.com/Yui100901/matrestra/pull/122) [CI](https://github.com/Yui100901/matrestra/actions/runs/51511271265) | [原件](artifacts.md)留存、测试部署、历史复用、目录内容、别名互斥、断传与丢回执查证 |
| [#41](https://github.com/Yui100901/matrestra/issues/41) | [#123](https://github.com/Yui100901/matrestra/pull/123) [CI](https://github.com/Yui100901/matrestra/actions/runs/51512585513) · [#124](https://github.com/Yui100901/matrestra/pull/124) [CI](https://github.com/Yui100901/matrestra/actions/runs/51514151270) · [#125](https://github.com/Yui100901/matrestra/pull/125) [CI](https://github.com/Yui100901/matrestra/actions/runs/51515620077) | [审批](production-releases.md)独立权限、并发只消费一次、输入或基线变化、撤权过期、缺件损坏及通用运维旁路拒绝 |
| [#43](https://github.com/Yui100901/matrestra/issues/43) | [#126](https://github.com/Yui100901/matrestra/pull/126) [CI](https://github.com/Yui100901/matrestra/actions/runs/51517058206) · [#127](https://github.com/Yui100901/matrestra/pull/127) [CI](https://github.com/Yui100901/matrestra/actions/runs/51520581617) · [#128](https://github.com/Yui100901/matrestra/pull/128) [CI](https://github.com/Yui100901/matrestra/actions/runs/51521825075) | [作业盘点](jenkins-migration.md)、阻断差异、脱敏草稿、真实双跑、独占交接、冻结及恢复 |

[执行图浏览器测试](../web/tests/engine.mjs)在 engine 和 complete 分别核对空图、模板、未保存退出、切换路由后返回、首访与刷新样式、键盘移动、画布滚动、发布、试算和真实运行。另对深链加载失败后刷新恢复做断言。每包 16 组窗口和原生缩放组合，各测属性和发布预检，共 64 次布局核验。320 CSS 像素下另测放大操作。仅事件入口、未知步骤和冲突后另存用精简包单独复测。

[交付浏览器测试](https://github.com/Yui100901/matrestra/blob/a9b6288883764fc81c72f155c2c11b69905ab96f/web/tests/delivery.mjs)验证两个真实临时 Git 仓库、向导、只读与窄屏、迁移阻断、空触发草稿及无密钥继承。[审批页](https://github.com/Yui100901/matrestra/blob/a9b6288883764fc81c72f155c2c11b69905ab96f/internal/host/release_console_test.go)另以两套会话从申请走到历史原件回滚。两套主机程序还分别通过构建、原件管理、部署、上游触发和审批回滚的实机用例。服务端反例含不同人越权、同人自批、并发消费、凭据与策略变化、撤权、过期、基线漂移、缺件、内容损坏和重启后未知回执，详见[测试](https://github.com/Yui100901/matrestra/blob/2278d593ce93fded39efb618a4a6b52b1dc99dec/internal/host/production_release_test.go)。

## 故障、复跑和未测范围

- 调试时旧作业首次跨机失败。测试机只允许新账号，随后单独增加仅能使用指定公钥和固定接收命令的旧账号。修正后在两套新实例上从构建 1 重跑。首次自动核验只读到单次操作回执，改从详情查询七次修订。并行建网遇到地址池不足，改按说明逐套运行，未修改宿主机网络配置。
- 初次 CI 曾发现迁移索引顺序、空请求体、SSH 页面定位、Go 格式和项目弹窗时序问题，均追加提交处理。项目测试等待表单稳定和真实保存响应，其他账号授权变更后重新加载权限，两个组合各连续通过三次。
- 按[复跑说明](jenkins-migration.md)运行 B1，按[控制台说明](web.md)运行 U3。常规 CI 使用 `bash tools/check.sh` 和 `bash tools/check-web.sh`，不会自动启动外部 Jenkins。实机测试单独显式运行。脱敏清单用于复核历史结果，重新运行时构建编号以外的随机提交、成员和审计标识会变化。
- **未测** 包括客户 Jenkins 插件和私有脚本、真实生产流量切换、外部代理与生产证书、真实数据库补偿、主机重启、硬件触控和长时间负载。Gitea 使用内部 HTTP 与签名回调，未测试公网 Hook。五个角色由独立账号和会话驱动，未组织五名真人值班。仅安装文件交付功能，容器应用交付归 #42，AI 未选装。
