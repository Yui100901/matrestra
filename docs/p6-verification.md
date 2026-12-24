# P6 选装 AI 验收

对应 [#1](https://github.com/Yui100901/matrestra/issues/1) 的 P6 与 [#46](https://github.com/Yui100901/matrestra/issues/46)。[逐项记录](verification/p6.json)按[基线用例](../testdata/acceptance/scenarios.tsv)的 AI1–AI5 分列通过与未测范围。业务账户、业务凭据、项目、发布目标和模型响应均使用合成测试数据。

## 构建与环境

2026-12-24 在两套隔离环境复核。按 [#3 的 D2、D7](https://github.com/Yui100901/matrestra/issues/3) 保留独立 TypeScript 适配进程。[来源核查](sources/README.md)未确认可再分发旧代码，按新版标准流契约独立实现。

- **Linux** 使用 Ubuntu 22.04.5 x86_64、Go 1.27.5、sqlc 1.31.1、Node.js 24.22.3、npm 11.19.1、Chrome for Testing 161.0.8219.4。取 [#151 的提交 cd832e44](https://github.com/Yui100901/matrestra/commit/cd832e449fa74b5d4ee3dca852c3de465c40e05e) 的 Git 树，保留提交信息。临时 SQLite 库使用单独生成的密钥，测试服务只监听回环地址。主机可执行文件使用 `CGO_ENABLED=0` 和 `-trimpath` 构建。
- **Windows** 使用 Windows 10 x64、Go 1.27.5、Node.js 24.13.0、npm 11.6.2、Chrome 159.0.8154.59。相同提交通过 API 重新生成比对、`complete` 的 `TestAssistant*` 系列、严格类型检查、两种管理端构建与助手浏览器测试。
- **安装组合** 在 `ai` 包上启用凭据、执行图和助手，在 `complete` 包上额外核对设备等来源权限。独立打包 `matrestra-agent` 0.1.0。缺组件、停用组合和无 AI 的基础包分别测试。完整包中的其他功能按各自测试启用，不要求同时开启所有模块。

以下 SHA-256 对应上述 Linux 集成构建。主机与网页取自 [recordBuild](../web/tests/runtime.mjs)，网页摘要覆盖入口和按相对路径排序的资源清单。Agent 摘要取自干净目录构建并解包的 `package/dist/worker.js`。主机含版本信息，不同提交构建的摘要可能不同。

| 组合 | 主机 | 网页 |
| --- | --- | --- |
| `ai` | `952f6df2669447232c05eb6811e9ffcc142827153e2b9e83dcdb6c368a935507` | `3030080a0a89400c9f5977451313834475ad6a9a1631d322c62bfc8229f9564a` |
| `complete` | `215583ff12baf42d9dcef27489a0392772b41a0d0953c932cb39a74b4311cdb4` | `25f846f88504fb25be55b7025060d88496111203b0cc8514a66a57809300fdb3` |

Agent 入口文件为 `c6fdc62fec2fb6151bd13b5977e030ae5640b8ca29148d13142f17a498547c2d`。

该提交的 19 个前端组合逐个比对了 202 条 API 路径。另外在合入群控模块的 [2364d0da](https://github.com/Yui100901/matrestra/commit/2364d0da95585826ad792e0bf49787c642e342d1) 构建 `complete` 主机测试程序。使用实际解包的适配器，通过 21 个助手顶层测试，包含故障注入和停用时的审批隔离断言。按用例分别启用模块，所用测试程序与脚本摘要、模拟范围及操作编号见逐项记录。

## 按工单核对

### [#44 独立 Agent](https://github.com/Yui100901/matrestra/issues/44)

| 输入与预期 | 实际结果与证据 |
| --- | --- |
| 单独复制 Agent 的构建文件，安装产物无需开发依赖 | 通过。`tools/check-agent.sh` 在干净目录编译严格 TypeScript，5 项 Node 测试通过。解压 npm 包后没有源码或 node_modules，Node 可直接进行握手和取消。Go 主服务构建不调用这套 npm 脚本 |
| 缺少 Node、缺少脚本和停用 AI 均应保留其他工作台 | 通过。`web/tests/ai.mjs` 在精简包和完整包检查缺失、不兼容、进程退出、替换安装及停用。无 Node 的页面提示用精简包验证。`check_isolation` 另用完整包在清空 `PATH` 后和停用助手后各手动探测一次本机健康地址，两次均为 200，历史保留 2 条。停用后 `ai/check` 与 `ai/tools` 返回 403，手工图仍可保存 |
| 合法请求返回对应结果，非法帧和超时均有界结束 | 通过。真实子进程完成请求。`TestInstalledAdapter`、`TestRejectedWorker` 和 `TestStrictResponseFrames` 覆盖版本、会话、请求标识、乱序、超限、取消、超时及非预期退出 |
| 子进程不能继承业务凭据和管理会话 | 通过。`TestAgentIsolationAndExit` 在父进程为各敏感字段设置标记值，子进程参数、环境和握手输入均不含这些值。禁止额外工具输出、创建子进程和写文件 |
| 停用和升级不能让旧调用或已执行的操作再次生效 | 通过。`TestAssistantModuleGate` 在调用期间停用和重新启用，拒绝过期结果。停用后探测计数不增加。`TestAssistantProposalChanges` 验证未执行授权失效 |

### [#45 问答、诊断与草稿](https://github.com/Yui100901/matrestra/issues/45)

| 输入与预期 | 实际结果与证据 |
| --- | --- |
| 主用超时或额度不足按序切换，权限失败必须停止 | 通过。`TestTLSFailover`、`TestFrozenTurnAndSharedDeadline` 和 `TestAssistantDoesNotRetryDenial` 验证候选和整轮预算。`web/tests/ai-provider.mjs` 连接本地 HTTPS 夹具，429 转备用成功，403 不切换，重启可读历史并能打开手工工作台 |
| 无权数据和凭据不得外发，迟到回复不能覆盖新一轮 | 通过。`TestAssistantDiagnostics` 在两个隔离空间核对项目、设备、运行、日志源和来源失效。`TestAssistantFences`、`TestAssistantInvalidation` 及 `TestAssistantTurns` 覆盖失租、模型或凭据变化与同一请求恢复 |
| 上游已构建时仅部署正确产物。预览不保存、发布或运行 | 通过。`TestAssistantTemplate`、`TestAssistantDraftProposals` 和 `TestAssistantDraftBoundaries` 覆盖模板、模型、组合、暂停或伪造入口、额外参数及缺失的步骤提供方。预览后草稿修订、发布版和运行记录保持不变 |
| 三种方式按同题独立核对，区分编译和意图 | 通过。[8 题 24 个离线候选](assistant-cases.md)与 `TestAssistantOfflineCorpus` 逐项符合预期，包括对能编译但消费错误产物、缺少分支或重复构建的候选予以拒绝 |

### [#46 提案与回执](https://github.com/Yui100901/matrestra/issues/46)

唯一核准的写工具为 `graph.save_draft` v1，默认关闭，低风险仅指可取回的未发布草稿。`ai.tools`、`ai.propose` 和 `ai.approve` 仍按高风险权限单独授权。作用域限定到一名成员和一张图，必须有 `engine.edit` 且只允许单一手动入口。提案有效期 15 分钟，保留最近一次替换前草稿，下一次保存或发布后清除。领取和回执由同一笔本地事务保证。其他写工具均未核准。

| 输入与预期 | 实际结果与证据 |
| --- | --- |
| 只读、代操作、自批和手动入口暂停均应被拒 | 通过。`TestAssistantPolicy`、`TestAssistantCannotRestorePausedManualSource`、`TestAssistantProposalBoundaries` 和 `TestAssistantProposal` 分别验证策略替换、已发布入口暂停、当前图不合格、他人的建议、同人审批和无编辑权 |
| 批准后改图、会话、权限或凭据必须使原提案不能执行，草稿不能代批生产 | 通过。`TestAssistantProposalChanges`、`TestAssistantProposalWithdrawal` 与 `TestAssistantProposalCredentialChange` 复核身份、授权与版本。`TestAssistantProductionApprovalIsolation` 用同一审批人及同一登录会话双向交换两份凭证，均被拒绝。草稿审批通过后停用助手，草稿授权撤销。原有正式发布凭证仍能在发布夹具中独立批准，传输与切换计数都为零 |
| 并发确认或断线重试时，同一操作只能写一次，恢复时先查原记录 | 通过。`TestAssistantProposal` 中的 8 路并发确认只新增了一个草稿修订，修订号从 1 变为 2。提交、批准、领取、图保存和回执共用同一操作编号，发布和运行均为零。`web/tests/ai-approval.mjs` 在提交成功后丢弃响应，两种安装包都只发出一次保存请求。关闭策略、重启后查到原回执。停用 AI 后取回旧稿，手工保存才产生修订 3 |
| 伪造参数、错误输出、不明结果和停用工具均不得越权 | 通过。`TestAssistantProposalUncertainReceipt` 覆盖虚报成功、回传错误修订、写入回滚及模拟未定回执。原提案与另一会话对同一图修订的重试均被拒绝。`TestAssistantRecoverDraft` 验证只读隔离、恢复点清除及并发保护 |

## 升级、备份和恢复

[升级与恢复用例](../tools/upgrade_ai.py)通过实际命令行与 HTTP 接口操作。两种输入都清空服务进程的 `PATH`，不安装 Agent，不使用外部模型。

1. 从 [#146 合并提交 d3559fde](https://github.com/Yui100901/matrestra/commit/d3559fde7f52c97843f5d7e2a35db8309a4d26a7) 的 `ai` 包创建手动图、未发布草稿与离线建议。期望新版本不增权、保留历史。用上述 `cd832e44` 的 `ai` 包打开同一数据库两次，成员、授权、草稿与原建议内容一致，状态为 `draft_ready`，提交保存提案返回 403。
2. 新库用三名成员完成一次保存，再批准第二份提案并领取确认凭证。创建、核验备份并恢复到空目录。恢复后先冻结，核对无待处理外部操作后恢复服务。原回执完全一致，第二份提案已撤销，写策略关闭并升至修订 2。复用旧凭证和重新申请确认均返回 409。图仍为修订 2，运行数为零。

`tools/packages.py` 每次检查 `ai` 包时都运行第 2 项。跨提交升级需要额外提供旧二进制。按 `ai` 组合在两个对应的干净检出目录分别构建，以下命令中的 `$old` 和 `$new` 为其绝对路径。

```bash
CGO_ENABLED=0 go build -trimpath -tags ai -o out/matrestra-ai ./cmd/matrestra
```

在含验收脚本的仓库根目录运行。浏览器测试需要支持页面缩放的完整 Chrome 或 Chromium。非默认路径用 `CHROME` 指定。

```bash
python3 -B tools/upgrade_ai.py "$old" "$new"
bash tools/check.sh
bash tools/check-web.sh
```

复查 Linux 集成测试时，从仓库根目录进入 `internal/host` 执行测试程序，保证能读取同题输入。另用真实解包的 Agent 执行两轮竞态检查。`$worker` 为 `package/dist/worker.js` 的绝对路径，`CGO_ENABLED=1` 仅用于竞态检测。

```bash
CGO_ENABLED=0 go test -c -trimpath -tags complete -o out/host-complete.test ./internal/host
(cd internal/host && MATRESTRA_TEST_AGENT="$worker" ../../out/host-complete.test -test.run '^TestAssistant' -test.v)
CGO_ENABLED=1 MATRESTRA_TEST_AGENT="$worker" go test -race -tags complete -count=2 -run '^TestAssistant' -timeout 18m ./internal/host
```

## 可复核证据

下表为功能 PR 的实际分支提交和主干合并提交。核对了每个合并提交的第二父提交均为被测试的分支提交，且均可从主干追溯。验收脚本与本记录所在 PR 的结果另见 [#46](https://github.com/Yui100901/matrestra/issues/46)。

| PR | 内容 | 分支提交 | 合并提交 | host 与 web |
| --- | --- | --- | --- | --- |
| [#132](https://github.com/Yui100901/matrestra/pull/132) | 独立 Agent | [`c127ef78`](https://github.com/Yui100901/matrestra/commit/c127ef78f7fbfafb80173818df5e75ce7334e834) | [`597e1cc7`](https://github.com/Yui100901/matrestra/commit/597e1cc72aad22e09211b0889eb84f4d30cac08a) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51528629374) |
| [#133](https://github.com/Yui100901/matrestra/pull/133) | 进程约束与协议 | [`a6da8b77`](https://github.com/Yui100901/matrestra/commit/a6da8b773d5dd9e5fe6a9123da53d0bf1bdd0084) | [`c066f1bd`](https://github.com/Yui100901/matrestra/commit/c066f1bdf93f8911d7ac3ab17139c9c8129ad28d) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51530183904) |
| [#134](https://github.com/Yui100901/matrestra/pull/134) | 安装与启停 | [`a5e21449`](https://github.com/Yui100901/matrestra/commit/a5e214498bfa988338ea575a7e763c38ef8462e1) | [`d56faf88`](https://github.com/Yui100901/matrestra/commit/d56faf880c80ecc6a1089dbc839e72299482ec42) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51536221147) |
| [#139](https://github.com/Yui100901/matrestra/pull/139) | 候选与优先级 | [`3e1675b5`](https://github.com/Yui100901/matrestra/commit/3e1675b5ff800f13d2e663122e364fae18fc395b) | [`9882014d`](https://github.com/Yui100901/matrestra/commit/9882014d39070778c503c12418c4c35d0c97e09c) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51537694309) |
| [#140](https://github.com/Yui100901/matrestra/pull/140) | 问答与租约 | [`a2a8da02`](https://github.com/Yui100901/matrestra/commit/a2a8da020fdbe5879162b67e7e71ed4551e4a0e1) | [`36172e94`](https://github.com/Yui100901/matrestra/commit/36172e946492e13205b3eb0f1a78cf197cc41c82) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51539305012) |
| [#142](https://github.com/Yui100901/matrestra/pull/142) | 只读诊断 | [`f0c1cc0a`](https://github.com/Yui100901/matrestra/commit/f0c1cc0a2a81811988575a5bb3827193bfb1d0ef) | [`a4840718`](https://github.com/Yui100901/matrestra/commit/a48407187ff5733cc5f54011b62377e33bc175a1) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51540967283) |
| [#144](https://github.com/Yui100901/matrestra/pull/144) | 离线同题核查 | [`418d3e5c`](https://github.com/Yui100901/matrestra/commit/418d3e5c84995abe6fd061e9919d11692e72f74d) | [`0e7e480a`](https://github.com/Yui100901/matrestra/commit/0e7e480a5f4ef92dc10b3e715497ade5481499ab) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51542754270) |
| [#146](https://github.com/Yui100901/matrestra/pull/146) | 草稿预览 | [`a35829ac`](https://github.com/Yui100901/matrestra/commit/a35829ac910e3429843d6f072e410017ebf90736) | [`d3559fde`](https://github.com/Yui100901/matrestra/commit/d3559fde7f52c97843f5d7e2a35db8309a4d26a7) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51544650087) |
| [#148](https://github.com/Yui100901/matrestra/pull/148) | 工具策略与草稿取回 | [`e013ffcc`](https://github.com/Yui100901/matrestra/commit/e013ffccfb783f75beeafce996b98e1ca5261b2e) | [`f097eddf`](https://github.com/Yui100901/matrestra/commit/f097eddf1803307b4db361b0f5b39f23cf482a4a) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51546609608) |
| [#150](https://github.com/Yui100901/matrestra/pull/150) | 独立审批与回执 | [`aa1dc50c`](https://github.com/Yui100901/matrestra/commit/aa1dc50c85aba9135134aa1d9e8f831f9a31c04c) | [`0a6ec212`](https://github.com/Yui100901/matrestra/commit/0a6ec21284eb5cdb2f4522ec7ac3c8277bc74cbe) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51548412665) |
| [#151](https://github.com/Yui100901/matrestra/pull/151) | 审批界面与断线恢复 | [`cd832e44`](https://github.com/Yui100901/matrestra/commit/cd832e449fa74b5d4ee3dca852c3de465c40e05e) | [`be354f7b`](https://github.com/Yui100901/matrestra/commit/be354f7baf5d33138e87c6bbfba3e3e5e63e4a5d) | [通过](https://github.com/Yui100901/matrestra/actions/runs/51550141195) |

## 清理与未测

隔离进程均已退出，临时数据库、密钥、备份和浏览器配置由测试清理。没有替换常驻服务或变更生产流量。临时构建目录的最终清理结果与验收 PR 一起记在 [#46](https://github.com/Yui100901/matrestra/issues/46)。

初次使用 Chrome Headless Shell 跑全站用例时，图编辑器的 125% 缩放检查失败。改用同版本完整 Chrome，保留原断言，全站用例通过。Windows 默认编码读取验收表失败，显式按 UTF-8 读取后通过 6 项脚本测试。Windows 的首次竞态压力检查超时，缩小并发后重跑两轮通过。Linux 完整包的两轮助手竞态检查也通过。

本次没有使用任何旧实例上的数据。未连接真实第三方模型，未取得真实同题样本，不给出模型准确率或真实服务延迟与费用结论。模拟故障和未定回执用于核对拒绝与恢复路径。没有执行真实生产写入，没有开放发布、触发、权限修改、任意命令或远程执行工具。该记录不覆盖 P7 的组合推广与长稳容量验收。
