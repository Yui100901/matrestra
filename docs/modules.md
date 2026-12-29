# 安装包与能力边界

在项目根运行 `go generate ./internal/host`。该命令会为包含交付或 SSH 运维模块的安装包准备[预编译执行器](executors.md)，默认包含 Linux amd64 和 arm64。生成器同时生成互斥的 Go 装配文件和 `web/assemblies` 下的前端、迁移索引。每个模块独立嵌入迁移和可选页面描述。仅选入的包进入主程序，服务器只从当前装配获取模块。`matrestra modules` 供离线查看依赖、提供能力、设置和端口，不代表当前使用者的授权。

| 组合 | 编译标记 | 实际内容 |
| --- | --- | --- |
| core | 无 | platform、iam |
| directory | `-tags directory` | 基础包和 catalog |
| inventory | `-tags inventory` | directory 加 nodes |
| resources | `-tags resources` | inventory 加 identity、https 和 vault |
| license | `-tags license` | inventory 加 identity、https、products 和 licenses |
| projects | `-tags projects` | 基础包、目录与项目 |
| engine | `-tags engine` | 基础包和纯计算执行图，无项目、设备或主机依赖 |
| ssh | `-tags ssh` | inventory 加 vault、ssh |
| services | `-tags services` | directory 加服务目录与地址探测 |
| logs | `-tags logs` | services 加共享日志，不含 SSH 采集器 |
| ops | `-tags ops` | ssh 与 logs 的全部模块，加分批运维 |
| delivery | `-tags delivery` | ssh 加 projects、engine、delivery |
| containers | `-tags containers` | delivery 加[镜像交付与应用迁移](containers.md) |
| notifications | `-tags notifications` | 基础包、vault 与[邮件通知](notifications.md)，完整包可对接设备与服务告警 |
| ai | `-tags ai` | 基础包、vault、engine 与[选装 AI 助手](assistant.md) |
| complete | `-tags complete` | 包含 license、ops、containers、notifications 和 ai 的全部模块 |
| notes | `-tags lab_notes` | 基础包和 notes |
| full | `-tags lab_full` | 基础包、notes 和依赖它的 reports |

P1 的 notes 和 full 用于合成样例。complete 随交付阶段扩展，最终组合在 #47 独立复验。编译时只选一个标记。换包重启才能增加未编译模块，首次安装只为已编入的模块迁移。停用不卸载，不删除业务数据，不接受借换小包清表。

在 Linux 上运行 `python3 -B tools/packages.py`，检查上表各实际二进制的 SHA-256、Go 依赖、页面描述字节、命令行清单、全新 SQLite 表和迁移台账。每个程序在独立临时目录启动，子进程使用空 PATH。基础包检查样例路由缺失，两个合成样包各自只启用 notes，创建管理员与普通成员，改密后复制角色并分配不同目标。对比可见对象、部署范围、实际作业效果和停用后的拒绝。样例只写本地测试库，结束后关闭服务并回收目录。

## 只安装授权中心

在项目根运行以下命令。构建环境使用 Go 1.27.5 和 Node.js 24，另需 npm。将 `license` 同时替换为 `complete` 可生成全量版。

```sh
mkdir -p out
CGO_ENABLED=0 go build -trimpath -tags license -o out/matrestra-license ./cmd/matrestra
(cd web && npm ci && npm run check && npm run build:license)
out/matrestra-license modules
```

把主程序和对应的 `web/dist-license` 或 `web/dist-complete` 分开部署。按[首次启动](host.md)创建实例密钥和初始化码，按[设备接入](device-v1.md)配置独立 HTTPS 监听。依次启用 catalog、nodes、identity、https、products、licenses。两种安装只开启相同的八个模块，含基础平台和 IAM。complete 中的其他模块均保持停用。license 的主程序、迁移和前端均不含 vault 或实验样包，授权中心运行时不连接旧系统。

## 项目构建与文件发布

从仓库根目录构建 `delivery`。也可将下列组合名和输出名中的 `delivery` 一并替换为 `complete`。构建完成后，运行环境无需 Node.js。

```sh
mkdir -p out
go generate ./internal/host
CGO_ENABLED=0 go build -trimpath -tags delivery -o out/matrestra-delivery ./cmd/matrestra
(cd web && npm ci && npm run check && npm run build:delivery)
out/matrestra-delivery modules
```

1. 按[首次启动](host.md)准备实例密钥、数据目录和引导码。用刚构建的主程序启动，增加 `--web-dir web/dist-delivery`。新实例先启用 catalog、nodes、vault、ssh、projects、engine，再启用 delivery。使用 complete 验证同一子集时保持其他可选模块停用。
2. 为主服务准备 Git，需要大文件时加 Git LFS。用 `MATRESTRA_GIT_SOURCES` 指定[可信来源](repositories.md)。管理员在进程环境中按空间、指纹和非 root 用户分别声明 `MATRESTRA_BUILD_HOSTS` 与 `MATRESTRA_DEPLOY_HOSTS`。配置变更后重启并复核绑定，连接秘密只通过[凭据模块](vault.md)管理。
3. [核实主机指纹](ssh.md)，在[项目](projects.md)内建立环境和主机引用。先用[手动构建](builds.md)和[测试部署](deployment.md)核实原件、实际路径和回执，再显式启用[仓库触发](gitea.md)。受保护目标通过[项目执行图](production-releases.md)部署，另需 `delivery.execute` 和生产健康检查。隔离复跑见[逐作业清单](jenkins-migration.md)。
4. 独立监控与运维场景按需选择 [services](services.md)、[logs](logs.md) 或 [ops](operations.md)。文件交付不依赖商业许可、设备协议、容器或 AI 模块。

## 在控制台定位未就绪的功能

具有 `platform.modules` 权限的成员从 `/console/modules` 进入列表。选择「查看自检」打开模块详情，核对修订、直接依赖、仍在使用本模块的依赖方、运行条件和启停影响。进入依赖模块后，返回可恢复原来的筛选和模块。详情地址例如 `/console/modules?module=delivery&view=detail`。原有的 `/console/modules?module=delivery&check=git_sources` 仍直接定位到可信 Git 来源。

搜索结果会标明匹配的功能、权限标识、模块说明或关联菜单。直接命中的功能排在只通过菜单匹配的模块之前。例如「导入」能找到节点管理的表格导入功能。SSH 主机连接也关联「节点清单」，菜单关键词中含有「导入」，所以一并列出。

可以在「查找模块」输入当前安装包的菜单名。例如输入「设备观测」可找到遥测与读数及同一页面的相关模块。输入「群控」可定位群组控制需要的批量设备动作。看到相关菜单名只表示功能有关联，展开「查看自检」后，才能看到本人有权打开的入口。

模块支持按中文用途、标识或状态查找。例如搜索「短连接」，在 HTTPS 设备通道展开「查看自检」，再点「设备身份」检查它依赖的上游和可选通道。未安装的模块只有用途说明，不能在线启用。已安装模块的检查分开回答以下问题。

1. **是否已启用**。停用、排空和缺少依赖分别查看。即使运行环境已准备好，模块也不会自动启用。
2. **当前进程能做什么**。HTTPS 和 WSS 核对设备 TLS 监听，MQTT 只检查代理配置。AI 助手核对本地运行环境、适配器文件和模型目录，仍可从有权限的入口手动编辑执行图。服务监控显示直接采集器和额外允许网段的配置状态。有读取权限时，仅在展开已启用服务模块时汇总本人可见的目标。
3. **本人能否使用**。入口随权限和当前安装包变化。无业务授权时先核对「我的权限」。有入口也须在具体对象上通过授权。

从「宿主配置自检」可按安装组合总览十类配置与运行条件及当前空间的待核对数量，详见[宿主配置与离线运维边界](host-checks.md)。自检只读，不启动适配器、不探测目标、不连接外部服务。检查结果只传递固定检查项标识、布尔状态和适用的数量，不带路径、凭据、地址或原始错误。终端在线、代理连接、模型响应和采集成功须在对应功能中另行核实。

## 在线生命周期

**启停影响当前安装的所有空间。** 在模块行或详情中预检，确认前核对模块、依赖和所有空间的在途与等待数量。「宿主配置自检」里的待核对数量只统计当前空间。有阻塞项或预览过期时不能确认。关闭预览不会改变模块状态。启用后，已有授权可能恢复可用。停用后，其他会话也会重新核对入口，权限失效后不能继续操作。

新装时只开启 platform 和 iam，两者都不能停用。每次访问必须同时通过包、运行状态和权限检查。前端可查询 `GET /api/v1/modules/entries` 获取当前身份的入口。HTTP 页面、提交和回执走同一注册清单。服务端的监听、订阅、工具、权限和调度适配器也须使用 Invoke 或相应的事务准入检查。IAM 判定器缺失时没有可用业务入口，禁止读取请求头自行模拟身份。

1. 管理员读取 `GET /api/v1/modules` 后，调用 `POST /api/v1/modules/{id}/preview`，正文为 `{"enable":true}` 或 `{"enable":false}`。核对依赖、端口、设置、修订、在途数和阻塞项。未处理的队列和事件先处理，硬依赖从消费者开始停用。
2. 只有无阻塞项时才返回一次性确认值。60 秒内将其作为 `{"token":"…"}` 提交至 `POST /api/v1/modules/apply`，服务端在写事务中再次检查权限、成员修订、全部提供方状态及影响。收到 409 后重新预览。不要把确认值放进 URL 或日志。
3. 有在途任务时转入 draining，立即阻止新工作。仅允许已接纳操作的原主体在原空间提交 `POST /api/v1/modules/{id}/receipts`，正文为 `{"id":"…"}`。重启与每轮后台工作后复核剩余数量。失租的重试任务转人工核对，不会在停用期重新派发。排空后自动停用，重启用只安排下一周期。
4. 失联时停服后用 `matrestra reconcile list` 配合同一数据目录和密钥核查。作业按[作业对账说明](work.md)处理。回执永久遗失且已从外部独立核实放弃时，允许对排空中的请求显式执行 `matrestra reconcile request ID abandoned --data 目录 --key-file 密钥文件`。该决定留痕，不能伪造成功。重启后自动继续排空。停用不删除记录，当前没有在线卸载或清理接口。

## 保留节点历史后缩小安装包

仅已声明支持离线保留的节点模块开放此操作。数据和人员权限保存在原库，目录仍按当前授权过滤。操作前另存一份可验证的全量备份。

1. 在 inventory 中先停用节点，确认已排空，停止服务。存在未处理的作业、订阅投递、定时器或请求时先处理完毕。
2. 用原程序执行 `matrestra archive-module nodes --data 目录 --key-file 密钥文件`。独占锁、实例密钥和正常的迁移校验均通过后，记录停用修订、依赖、表名、迁移校验值和实例绑定的认证码，审计与记录一起提交。不会执行或保存任何外部迁移脚本。
3. 换用 directory 包及对应管理端重新启动。未明确保留、记录篡改、仍有待处理工作、表或迁移缺失、目录依赖缺失都会拒绝启动。保留记录不能满足运行时依赖，也不会注册路由、任务或权限。目录搜索和导出将其标记为历史，引用建议排除离线资源。
4. 重新安装 inventory 时用编入的迁移校验原库。模块保持停用，需显式启用。启用过一次后再缩小安装包，必须重新停用并执行保留操作。备份验证与恢复须使用创建备份时同一组模块。该机制不清除数据，也不会把其他已安装模块自动打包成历史。

精简包可能已恢复过历史备份，无法执行节点模块的恢复检查。因此每个归档修订首次启用时，旧的冻结目标一律作废，分组、节点和审批历史保留。核对成员后[重新冻结目标](resources.md#分组与冻结目标)，高风险目标重新申请独立审批。启用、作废和审计一起提交或回滚。之后普通停启或同库重启不会因这条归档再次作废新目标。

`tools/retention.py` 由包检查调用，以两个独立程序和同一临时数据库核验完整往返、权限、备份、被篡改的记录和待处理工作。
