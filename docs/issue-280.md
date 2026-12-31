# 控制台功能补齐与验收

[总览 #280](https://github.com/Yui100901/matrestra/issues/280) 以 `a27598d` 为基线。以下入口均在当前空间使用。可选模块要先编入安装包并启用，账号也要取得相应权限。演示样包的 `objects` 接口不属于正式业务入口。

## 按问题复查

| 工单 | 操作入口与核对要点 | 主要浏览器用例 |
| --- | --- | --- |
| [#269](https://github.com/Yui100901/matrestra/issues/269) | 在[授权组](roles.md)（`/console/grant-groups`）选角色、多人、具体资源和期限。预览增减影响后提交。从授权明细返回原组，在权限试算核对组来源与独立绑定。 | `grant-groups.mjs`、`installation-root.mjs` |
| [#270](https://github.com/Yui100901/matrestra/issues/270) | 从角色管理进入 `/console/delegation`，按成员或权限查版本、范围、期限和来源。分配后换接收人尝试授权，撤回后原绑定保留，依赖该上限的新授权被拒绝。 | `grant-groups.mjs`、`authorization.mjs` |
| [#271](https://github.com/Yui100901/matrestra/issues/271) | 在 `/console/delivery` 的跨机部署记录打开详情，刷新深链并比较前后基线。在 `/console/engine` 打开已发布的图，进入「运行与规则 → 触发规则」（窄屏先打开「更多工具」）。选择已启用的 API 规则，核对输入和幂等键后调用。相同请求返回原运行，键冲突不创建新运行。 | `release.mjs`、`engine.mjs` |
| [#272](https://github.com/Yui100901/matrestra/issues/272) | `/console/devices` 直达类型、登记和导入。`/console/ssh` 引导登记服务器、添加端点、分配凭据和核验指纹。`/console/batches` 引导新建节点分组与冻结快照。 | `devices.mjs`、`ssh.mjs`、`batches.mjs` |
| [#273](https://github.com/Yui100901/matrestra/issues/273) | 在 `/console/delivery` 八个页签、`/console/containers` 和 `/console/ops` 核对项目环境、可用主机、锁定来源、构建产物和目标等前置条件。只读成员可查看缺失条件和权限说明。 | `installation-root.mjs`、`delivery.mjs`、`containers.mjs`、`ops.mjs` |
| [#274](https://github.com/Yui100901/matrestra/issues/274) | 在 `/console/vault` 的复核窗口输入密文，选择端点、模型或[按模板生成引用目标](vault.md#生命周期)，并核对手填回退。在 `/console/logs` 从有权读取的服务、主机或任务选目标。在 `/console/ai` 核对管理员配置指引和普通成员的离线工作台。 | `vault.mjs`、`logs.mjs`、`ai.mjs` |
| [#275](https://github.com/Yui100901/matrestra/issues/275) | `/console/inbox` 汇总本人的可见通知和订阅告警，可筛选未读、标为已读、跳到 `/console/telemetry` 对应节点。`/console/scenes` 指向项目环境、模板、实例与发布操作。 | `telemetry.mjs`、`scenes.mjs` |
| [#276](https://github.com/Yui100901/matrestra/issues/276) | 在 `/console/members` 改显示名、经二次验证签发一次性密码。旧会话立即失效，首次登录必须改密。在 `/console/spaces` 修改空间名后核对顶栏与审计。 | `accounts.mjs` |
| [#277](https://github.com/Yui100901/matrestra/issues/277) | 在 `/console/notifications` 依次完成 [SMTP 凭据引用、邮箱验证、测试投递、偏好和回执核对](notifications.md)。设备与服务联动使用完整包。 | `notifications.mjs`、`mail-receipt.mjs` |
| [#278](https://github.com/Yui100901/matrestra/issues/278) | 在 `/console/ai` 查看[受限工具评审](assistant-controls.md)。由三名不同人员分别配置策略、发起提案、独立复核。执行后返回原业务运行核对结果。 | `ai-controls.mjs`、`ai-approval.mjs` |
| [#279](https://github.com/Yui100901/matrestra/issues/279) | 在 `/console/modules` 打开[宿主配置自检](host-checks.md)，按安装组合核对十类配置、运行条件和当前空间待核对数量。按变量名定位共享 TLS 监听和 MQTT 代理，复查权限、跳转与原位返回。 | `module-checks.mjs`、`module-device-checks.mjs` |

## 验收边界

- **成员与空间**　安装账号、跨空间身份、管理或独立复核等受保护人员不能通过普通成员密码恢复流程接管。空间归档须先具备逐空间停止写入与排空在途工作的能力，本次开放改名。
- **邮件通知**　未编入的包不包含邮件路由、表或调度。已安装模块停用后，接口返回 404，调度移除，队列停止。依照[模块生命周期](modules.md)保留表、加密资料与历史回执。恢复后须重新启用通道与收件偏好。收件箱中实际送达情况须由所用邮件服务确认。
- **助手工具**　接入受限的纯计算执行图、单台服务器巡检和固定诊断命令，默认关闭。禁止代发布分支。组件初始化、创建拉取请求与镜像管理退出本轮助手接入。见[逐项授权、回执和恢复评审](assistant-controls.md)。
- **平台运维**　安装超级管理员可在「模块管理 → 实例备份」按编号创建、校验和下载在线备份。恢复、离线对账、模块历史归档和追加委派仍由 CLI 处理。#504–#515 的控制台入口、启动预置与生效范围见[宿主自检](host-checks.md)。[后续里程碑取舍](host-checks.md#后续里程碑取舍)按 #47、#48 隔离验收、#49 受限和 #50 未测逐项记录。节点代理另按 #580 试点，其余四项继续延期。#280 的复查范围止于上述入口和规划评审。规模、长稳及现场验收分别由原工单跟踪。

## 隔离环境复查

跨机交付分两层验证。浏览器用例通过真实登录会话核对详情、直接链接和权限拒绝。传输用例使用四台一次性 Linux 容器，分别充当构建机、测试目标和两台受保护目标。两台受保护目标用于验证执行图的分批发布、健康检查及回退，全程没有连接实际生产系统。

- **交付**　`TestOptInP4Deploy`、`TestOptInP4Upstream` 和 `TestOptInP4Release` 通过 SSH 传输真实测试产物。首轮发布成功后，第二轮在第一台目标健康检查失败，第二台保留原版本。回滚后再次按部署编号查询三次操作，核对各自的发布号、构建号、指纹、策略修订、前后基线和结果。交付包及完整包都覆盖了回滚后的单条查询。
- **助手**　[可选 SSH 验证](assistant-controls.md#可选-ssh-验证)分别执行运行时长、内核和磁盘诊断。每项回执都能关联到唯一的运维任务。生产保护新增、连接凭据变化和失联不重发另用可控适配器复现。
- **邮件**　使用本地 TLS 测试服务核对协议，使用测试收件箱完成浏览器验证和发送结果核对。没有向外部邮箱投递。

## 回归入口

2026-12-31 在 Linux 隔离库复核 `f0c3e9d5`。完整包按下方宿主命令复查了 Gitea 回执及轮询、项目变量、实例备份、只读自检和并发审批测试，54 项通过。基础包专用检查和需单独启动浏览器的邮件检查不在这 54 项内。基础包另跑 `TestNotificationCorePackage`、`TestNotificationAssemblyBoundary` 均通过。通知传输测试使用本地夹具。

在 `web` 目录构建 `sensors` 和 `complete` 后运行 `node tests/module-checks.mjs`，两种安装均通过。核对了设备配置跳转、只读摘要、窄屏、自检状态变化、过时结果和撤权。未调用客户系统，也未运行正式规模长稳。

2026-12-29 在 Windows 桌面 1440 × 900 使用独立空库复查设备接入。在 `web` 目录构建对应管理端后，依次执行 `node tests/module-device-checks.mjs complete`，以及相同命令的 `mqtt`、`wss`、`sensors` 组合。四组均核对已安装与缺少的通道、搜索、原位重查、设置入口和返回。完整包另核对普通成员不能靠直链读取受限设置，取得 MQTT 读取权限后仅能查看连接状态。该测试只读取配置，没有触发试连或切换。

在仓库根目录按[构建要求](host.md)准备工具，浏览器验证环境见[管理端说明](web.md)。用例位于 `web/tests`。完整流程包括各安装包裁剪、安装账号、独立 Agent、跨机部署及容器控制台。

```sh
bash tools/check.sh
bash tools/check-web.sh
```

下列检查可单独复验授权预览、密码恢复、跨节点过滤、邮件投递、助手复核和宿主摘要。`TestRestorePendingAuthority` 在同一事务中执行恢复前的安全检查，验证临时密码、邮箱验证码、排队邮件和待执行的助手审批全部失效，原有回执仍可查询。邮件传输测试使用本地测试服务，投递场景使用可控替身，不需要提供真实邮箱密码。

```sh
go test -count=1 ./internal/modules/notifications/transport
go test -count=1 -tags complete ./internal/host -run '^Test(ConfirmedGroup|GroupPreview|ManualLimit|R3|MemberRecovery|EventInboxUpgrade|HTTPSObservation|Notification|AssistantControl|HostConfigurationSummary|ReconciliationSummary|RestorePendingAuthority|Gitea|DeliveryVariables|ProjectVariableSets|InstanceBackup|ModuleChecksAreReadOnly|CapacityApproval)'
```
