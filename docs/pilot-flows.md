# 执行图能接替哪些旧流程（#303）

**可以先试用纯计算分支，以及接受人工复核和独立审批的文件交付。** 温度联动需先确定持续时间和恢复阈值。此次为隔离模拟，未连接客户服务、硬件或线上数据库。

首轮脚本保留原行为。[#347 的补充演练](https://github.com/Yui100901/matrestra/blob/ee8419734644c869691d38b80aa46780762fbda4/docs/pilot-completion.md)另行验证了构建退避、属性质量和日志窗口。[#303 已按模拟验收结项](https://github.com/Yui100901/matrestra/issues/303#issuecomment-8090237768)。在 [#337](https://github.com/Yui100901/matrestra/issues/337#issuecomment-8089715146) 逐作业追加现场对照和切换结果，切换前保留旧链唯一执行权。

## 样本与复跑

旧 veyops 固定为 `82c347cb7f2eb77c7ed391a3223523b17ea15567`。用源码中的模板和控制测试复现 4 条路径，没有导入客户配置。实际查询 `flowsteps.Catalog(nil)` 得到 33 个类型版本，其中 7 个标记为历史项。Matrestra 在 #319 的 `9d2ecd8` 上用 `engine/steps` 读到 11 个内置步骤，启用交付和容器后另有 2 个交付和 6 个容器步骤，共 19 个。版本数量不能直接换算为业务覆盖率。

在仓库根目录使用 Go、Node.js 24.13 以上的 24.x 及 Chromium 复跑。浏览器不在默认路径时设置 `CHROME`。

```sh
(cd web && npm ci && npm run build:engine && npm run build:complete)
bash tools/pilot-flows.sh /path/to/veyops
```

[脚本](../tools/pilot-flows.sh)从旧仓库归档指定提交至临时目录，停用外部 PostgreSQL 测试入口，在 SQLite 上运行旧用例。省略路径时仅运行新侧的 8 项主机测试与两套浏览器演练。发布、故障与回滚另见 [#302](https://github.com/Yui100901/matrestra/issues/302)，其中的临时 SSH 环境与本页的纯决策图相互独立。

## 1　构建、发布与原件恢复

旧样本为 `internal/graphdraft/testdata/COMPLETE_CI_CD.json` 的“构建并部署”。`TestTemplatesMatchTypeScript` 核对完整与最小模板。新侧用 #302 的模拟计价表完成一次端到端文件交付，旧侧只校验模板结构。

| 旧步骤 | 处置 | 新路径及核验 |
| --- | --- | --- |
| START | 可直接替代 | `engine.start` 选择入口。保留“仅构建”和“仅部署”的职责分离，后者只接收已有原件引用。 |
| CHECKOUT | 需改写 | 在项目中先锁定仓库、提交和源码体积，向构建传 `repository` 引用。检查原件来源仍为该提交。 |
| CHECK → BUILD | 需改写 | 固定版本的 [构建方案](builds.md) 经 `delivery.shell` 验证 JSON 并产出价表。核验字节数、条目、摘要与来源运行。失败路径见第 2 条。 |
| SHELL 部署命令 | 需改写 | 测试环境可使用 `delivery.deploy`。模拟使用测试部署接口。受保护主机必须从[独立发布](production-releases.md)申请，审批人不能代执行。 |
| SHELL 发布健康检查 | 需改写 | 交给主机策略探针。模拟首台 B 切换后健康和报价均 503，次台仍为 A 并跳过。新审批引用首发记录，用原件恢复至 A/A，3 件报价均为 21。全程只有两次成功构建。 |
| END | 可直接替代 | `engine.end` 输出原件引用。发布成败以部署记录和业务响应判断，不能由图成功推断。 |

核对运行、构建、发布和部署号，按部署号复查指纹、策略及磁盘基线。构建日志脱敏。回执不明时锁住目标，人工读回后对账，未发生第二次切换。用审批记录和任务状态交接，外部消息送达不在本轮证据内。有状态恢复、负载摘除和二进制替换需另演练。

## 2　质量门禁、环境分流与失败重试

`internal/graphadvance/select_test.go` 的 `TestFrozenBranches` 覆盖 ENV 命名分支、默认分支、缺值、索引分支及冻结事实。`internal/taskworker/graph_retry_test.go` 的 `TestGraphRetryPolicy` 检查安全步骤的重试资格和延迟。新侧[测试图](../web/tests/pilot-flows.mjs)只在授权账号下得出决策，外部传入的 `passed` 不能作为生产质量凭证。

| 旧步骤 | 处置 | 新路径及核验 |
| --- | --- | --- |
| 入口参数 | 需改写 | 明确传入布尔 `passed` 与文本 `env`。旧 ENV 缺值会报错，此图默认值为 false 和 dev。需保持旧语义时取消默认值并要求显式输入。 |
| CONDITION | 可直接替代 | `engine.branch` 为 false 时输出 `stop`。没有选择的结束节点均为 `skipped`。 |
| SWITCH 或命名 CASE | 可直接替代 | `engine.switch` 将 prod 路由到 `request_approval`，其余路由到 `test_only`。只验证此处两种环境，不依赖分支序号。 |
| CHECK 失败、BUILD 重试 | 需改写 | 旧样本只给安全构建的明确退出码 75 配置 1、2、4 秒退避。#302 的独立失败用例中，检查返回 75，尝试 1 次，日志为 `[已脱敏]`，后续打包跳过，原件 0。该用例与 A、B 两次成功构建分库。 |
| 外部操作结果未知 | 转交场景或分批运维 | 设备动作交给场景或群控，非生产主机交给[分批运维](operations.md)，保护主机仍走发布。先核对每个回执，再决定后续动作。 |

以运行摘要、步骤状态、尝试次数、退出码和审计为准。`TestGraphLostLeaseNoSecondSend` 和 `TestGraphWaitRestartAndCancel` 验证失租、等待、重启和取消。纯决策没有通知或回滚副作用。#347 在固定的安全 Shell 构建配置与图节点都启用重试时，验证了明确退出码 75 对应的 1、2、4 秒退避。默认只尝试一次。超时、失租或回执不明时先核对，不能用重复节点或脚本循环重发。

## 3　设备温度越限与恢复

旧 `internal/control/graph_observations_test.go` 的 `TestGraphTemperatureAlerts`、`TestGraphRecipientRevalidation` 和 `TestGraphQueryLimits` 校验数据质量、接收人和查询边界。

| 旧步骤 | 处置 | 新路径及核验 |
| --- | --- | --- |
| READ_PROPERTY | 需改写 | 旧图读取最多 60 秒前的 temperature。新侧从[可信遥测](telemetry.md)接收样本。保留的历史值 32 未触发规则。 |
| CONDITION → OPEN_ALERT | 需改写 | 旧值大于 30 即进入高温分支。新样本 31 持续 60 秒后产生 `sustained`，项目授权的 `RESOURCE_EVENT` 入口只运行一次。样本时效和持续时长含义不同。 |
| RESOLVE_ALERT | 需改写 | 旧图正常分支关闭告警。新策略低于 28 才恢复，样本 27 验证恢复。投递前已恢复或订阅被撤权均未多启动一次。 |
| LOG 缺失、过旧、错误 | 需改写 | 首轮查事件、观测时刻与通知。#347 用 `telemetry.quality@1` 对正常、缺失、过旧和异常分别路由。 |
| 通知与后续控制 | 转交场景或分批运维 | [通知](notifications.md)按订阅和当前权限投递。需控制设备时另走[场景](scenes.md)或群控。该事件图只连接开始与结束，未直接操控设备。 |

[告警周期](../internal/host/events_test.go)、[联动测试](../internal/host/events_automation_test.go)及 [设备通知](../internal/host/notifications_complete_test.go)分别核对事件、通知、未读与图历史。撤权后禁止新投递。回退时先停规则与新订阅，核对存量告警和最后一次事件，再恢复旧订阅，保留审计和处置历史。

## 4　日志窗口与通知

旧 `TestGraphLogSignal` 针对指定节点的 ERROR 级别和 `overheat` 关键字，窗口 90 秒，最多 3 条。输入含过期样本与需脱敏的正文。

| 旧步骤 | 处置 | 新路径及核验 |
| --- | --- | --- |
| QUERY_LOGS | 需改写 | 首轮 [日志订阅](logs.md) 验证脱敏和导出。#347 用 `logs.window@1` 固定设备日志源修订并按上述窗口筛选。无法确认窗口完整性时失败。任意文件查询保留旧入口。 |
| NOTIFY → END | 需改写 | #347 投递前复核接收权，同一事件三次并发只产生一条站内通知。外部通知仍使用原有受控通道。不向图转发日志原文，不用交付脚本查询生产日志。 |

保留旧链唯一发送权和既有重试上限。试点只对照脱敏结果、计数与告警时间，不重复通知。若对照失败，关闭影子订阅并撤销试点权限。旧链保持运行。

## #271 规则试算与实调记录

在 390 × 844 控制台发布图 v1，再分两步发布和启用 API 来源规则。完整包一次记录为图 `2LKGONWZGXB4FJD4MKO3RQJB6A`、规则 `4ZVQ5BDTDUSVQGRKGC25QOSM2E`。编号仅在当轮临时库有效，复跑按每轮新编号断言。

| 操作 | 预期与实测 | 累计运行数 |
| --- | --- | --- |
| 规则试算、发布未启用 | 试算通过，尚无调用入口 | 0 |
| 键含空格、已勾选参数但为空 | 页面不可确认，不发送 | 0 |
| API 传入 `passed=yes` | `input`，记一次拒绝 | 0 |
| `pilot-pass`，true，prod | `started`，`AORX27VRTJ3CLW5GFH2DXJZZPV`，申请审批 | 1 |
| 同键同参 | `duplicate`，查看链接返回同一运行 | 1 |
| 同键改为 dev | `key_conflict`，无新运行 | 1 |
| `pilot-dev`，true，dev | `started`，`2YRHMNRK2LFCH3ESVW2EBEOSAA`，仅测试 | 2 |
| `pilot-stop`，false，prod | `started`，`GLG5TQCIHT7AZXAQTQ4JTW6ZHP`，停止 | 3 |

触发历史合计 6 条，3 次启动、1 次参数拒绝、1 次重放、1 次键冲突。每次运行有 6 个节点记录和 0 次外部操作尝试。复核人用运行号作为审计目标，能查到 `engine.start` 和 `engine.success`。设备回执专用的关联查询不会返回图审计。流程账号查审计和仅审计账号调用 API 均返回 403。`TestRuleInvocationRevocationAndRepublish` 另覆盖撤权与重新发布。切换回旧入口前须先停用新规则，按运行号消除重复请求。
