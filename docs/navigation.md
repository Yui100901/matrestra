# 导航布局与旧入口回归

各路径对应的首屏、详情、编辑方式与返回位置见[控制台迁移清单](console-journeys.md)。

[#301](https://github.com/Yui100901/matrestra/issues/301) 的验收以 [66eb4da 的页面注册](https://github.com/Yui100901/matrestra/blob/66eb4da/web/src/features/account/Home.tsx) 和[补充清单](https://github.com/Yui100901/matrestra/issues/301#issuecomment-8086094915)为准。收起旧入口前，逐项核对以下议题已完成、合并提交已进入主分支且 `host` 和 `web` 校验通过。

| 依赖 | 替代入口 | 已合入的 PR | 合并提交 |
| --- | --- | --- | --- |
| [#297](https://github.com/Yui100901/matrestra/issues/297) | 节点主详情、建组回跳群控 | [#334](https://github.com/Yui100901/matrestra/pull/334) | `fc46a08c` |
| [#298](https://github.com/Yui100901/matrestra/issues/298) | 项目概览与交付页签、旧深链 | [#330](https://github.com/Yui100901/matrestra/pull/330) | `6cd74cbb` |
| [#300](https://github.com/Yui100901/matrestra/issues/300) | 按授权聚合的设备总览 | [#318](https://github.com/Yui100901/matrestra/pull/318) | `8873af5b` |

任务审批入口 [#309](https://github.com/Yui100901/matrestra/issues/309) 已由 [#324](https://github.com/Yui100901/matrestra/pull/324) 合入。跨会话停用检查沿用 [#338](https://github.com/Yui100901/matrestra/pull/338) 的模块事件。

## 在哪里打开

侧栏统一使用一套布局。完整安装、全部启用且有全部权限时，共显示 24 项。工作台、任务中心、计划周历常驻，下方七组共 21 项。分组标题、页内导航和账号菜单不计入总数。

| 分组 | 侧栏入口 | 页内导航 |
| --- | --- | --- |
| 资源 | 服务器管理、节点管理、资源目录、凭据管理 | 节点管理 → 节点清单、节点类型、节点分组。SSH 接入在服务器详情中 |
| 设备运行 | 设备管理、群组控制 | 设备管理 → 设备总览、设备接入、设备观测、设备动作 |
| 项目与交付 | 项目管理、容器与镜像 | 容器与镜像 → 容器管理、镜像管理。项目管理 → 项目卡片 → 仓库、执行链、服务器、项目服务、构建、产物与部署、环境变量等 |
| 自动化 | 执行图、场景与操作、AI 助手 | 各自独立 |
| 监控与运维 | 服务监控、统一日志、分批运维、通知与告警 | 通知与告警 → 设备通知、运维消息、我的邮箱、投递记录、发信通道 |
| 应用与许可 | 控制端应用、产品与许可 | 产品与许可 → 产品与版本、商业许可 |
| 空间管理 | 成员与空间、角色与权限、空间审计、系统设置 | 系统设置 → 全局变量、模块管理。成员与空间 → 成员管理、空间管理。角色与权限 → 角色管理、授权记录、授权组、委派上限、权限试算 |

- 单击整行或按 Enter 打开该领域第一个有权页面。切换页内导航，侧栏的入口、名称和选中状态不变。页内链接可用键盘激活或在新标签页中打开。支持单独折叠或一键收起所有分组，搜索命中后自动展开目标分组。
- 按当前空间、安装包及成员授权决定候选页。只有一页时省略页内导航，整组不可见时隐藏入口。业务权限和对象范围仍由服务端校验。
- 在账号菜单打开个人安全、我的权限、我的凭据引用或我的邮箱。查找菜单支持「我的引用」「我的凭据引用」、新领域名称、原页面与分组名。输入「设备观测」可直达观测页。仅能管理成员的账号搜「空间管理」不会误入成员页。
- 通知与告警按实际授权展示。「设备通知」沿用 `/console/inbox`。「通知中心」旧链接 `/console/notifications` 优先显示可读的运维消息，只有收件权时进入我的邮箱。输入「我的邮箱」或「投递记录」直达对应页，管理员可搜索「SMTP」打开发信通道。每次只加载当前页需要的数据。
- “我的引用”支持按目标、用途、版本、状态和编号在已有授权结果中筛选。复制按钮只复制引用编号。轮换、暂停或撤回的引用仍可核对历史状态，不能继续检查。
- 通过领域入口回到列表时不携带之前的节点参数。设备观测与设备动作之间沿用已选节点，容器与镜像之间沿用项目，产品与许可之间沿用产品。仅页内切换传递对应编号，目标页重新校验读权。浏览器后退恢复上个访问记录。未保存时取消跳转保留编辑内容和焦点。
- 工作台先展示有权查看的运行概览，常用入口最多六个，自动略过已列入最近访问的工具。顶栏的助手按钮按模块和权限出现，打开抽屉时保留当前页的编辑内容。
- 顶栏全局搜索支持 Ctrl / ⌘ K。相同名称按类型、编号和所属对象区分。关闭搜索后焦点回到原控件。进入结果并返回时恢复来源页的筛选与位置，切换空间会清空之前的结果和筛选。
- 历史书签、查询参数继续有效。无需清理浏览器数据。站内通知与告警不依赖邮件模块。

## 逐项记录

2026-12-27 在临时主机和独立 Chromium 会话中复核。项目交付已纳入项目管理，原交付书签会打开对应项目，独立入口共 41 个。以下权限是本次专项账号实际持有的组合。支持多种授权方式的页面只列其中一组，附加边界见表后。

- 路径均在 `/console/` 下，接口均在 `/api/v1/` 下。三列宽度分别对应 1440×900、390×844、320×844，检查真实页面标题、主体和横向溢出。按原中文名找到实际链接，按 Enter 打开并检查目标。每个尺寸都验证直达、复制到另一标签页、刷新、后退和前进。
- 「参数」列为主用例中的查询键。`bookmark` 是保留中文和转义字符的兼容性标记，只检查原样保留。节点、冻结审批、执行图、项目等业务链接使用临时主机生成的真实标识，并核查目标内容。
- 「停用 / 撤权」为接口预期状态码。完整包先启用全部模块，再按依赖逆序停用 26 个可选模块。精简包另测全部 41 条，标为「内置」的页面仍按权限可用，其他页面不可见，直达被拒，接口返回 404。撤权时先确认当前页自动失效，再用原链接重新打开，断言拒绝页没有业务请求。登录即用的三项改验退出登录和 401。
- 表中 ✓ 表示通过。专项账号先核对权限集合、菜单与直达页，接口应返回 200。空间管理用重名创建请求探测授权，已授权得到 409，撤权得到 403，不新增空间。

| # | 查找旧名 | 路径 | 参数 | 1440 | 390 | 320 | 专项权限 | 接口 | 停用 / 撤权 | 键盘 |
| --: | --- | --- | --- | :-: | :-: | :-: | --- | --- | --- | :-: |
| 1 | 工作台 | `home` | bookmark | ✓ | ✓ | ✓ | ✓ 已登录 | `GET me` | 内置 / 401 | ✓ |
| 2 | 任务中心 | `tasks` | source、state | ✓ | ✓ | ✓ | ✓ `actions.read` | `POST actions/tasks` | 403 / 403 | ✓ |
| 3 | 计划周历 | `calendar` | day、zone、conflicts、inactive、page | ✓ | ✓ | ✓ | ✓ `services.read` | `POST services/week` | 403 / 403 | ✓ |
| 4 | 资源目录 | `catalog` | bookmark | ✓ | ✓ | ✓ | ✓ `catalog.read` | `POST catalog/search` | 403 / 403 | ✓ |
| 5 | 节点清单 | `nodes` | node | ✓ | ✓ | ✓ | ✓ `nodes.read` | `GET nodes` | 403 / 403 | ✓ |
| 6 | 节点类型 | `node-types` | kind | ✓ | ✓ | ✓ | ✓ `nodes.types` | `GET nodes/types` | 403 / 403 | ✓ |
| 7 | 节点分组 | `node-groups` | snapshot | ✓ | ✓ | ✓ | ✓ `nodes.groups` `nodes.read` | `GET nodes/groups` | 403 / 403 | ✓ |
| 8 | 设备接入 | `devices` | node | ✓ | ✓ | ✓ | ✓ `identity.read` | `GET devices` | 403 / 403 | ✓ |
| 9 | 凭据管理 | `vault` | node、endpoint | ✓ | ✓ | ✓ | ✓ `vault.manage` | `GET vault` | 403 / 403 | ✓ |
| 10 | 设备观测 | `telemetry` | node、panel、field | ✓ | ✓ | ✓ | ✓ `telemetry.read` | `GET telemetry/nodes` | 403 / 403 | ✓ |
| 11 | 设备动作 | `actions` | node | ✓ | ✓ | ✓ | ✓ `actions.read` | `GET actions/nodes` | 403 / 403 | ✓ |
| 12 | 群组控制 | `batches` | view | ✓ | ✓ | ✓ | ✓ `batches.read` | `POST batches/list` | 403 / 403 | ✓ |
| 13 | 场景与操作 | `scenes` | project | ✓ | ✓ | ✓ | ✓ `scenes.read` `projects.read` | `POST scenes/catalog` | 403 / 403 | ✓ |
| 14 | 项目管理 | `projects` | project | ✓ | ✓ | ✓ | ✓ `projects.read` | `POST projects/search` | 403 / 403 | ✓ |
| 15 | 全局变量 | `settings` | bookmark | ✓ | ✓ | ✓ | ✓ `projects.defaults` | `POST projects/settings` | 403 / 403 | ✓ |
| 16 | 执行图 | `engine` | graph | ✓ | ✓ | ✓ | ✓ `engine.read` | `GET engine` | 403 / 403 | ✓ |
| 17 | 服务监控 | `services` | service | ✓ | ✓ | ✓ | ✓ `services.read` | `GET services` | 403 / 403 | ✓ |
| 18 | 容器管理 | `containers` | project | ✓ | ✓ | ✓ | ✓ `containers.read` `projects.read` `delivery.read` `delivery.artifacts` | `POST containers` | 403 / 403 | ✓ |
| 19 | 分批运维 | `ops` | plan | ✓ | ✓ | ✓ | ✓ `ops.read` | `GET ops` | 403 / 403 | ✓ |
| 20 | 统一日志 | `logs` | bookmark | ✓ | ✓ | ✓ | ✓ `logs.read` | `GET logs` | 403 / 403 | ✓ |
| 21 | AI 助手 | `ai` | section | ✓ | ✓ | ✓ | ✓ `ai.use` | `GET ai/status` | 403 / 403 | ✓ |
| 22 | 控制端应用 | `clients` | bookmark | ✓ | ✓ | ✓ | ✓ `clients.read` | `POST clients/list` | 403 / 403 | ✓ |
| 23 | 我的引用 | `references` | bookmark | ✓ | ✓ | ✓ | ✓ `vault.use` | `GET vault/references` | 403 / 403 | ✓ |
| 24 | 产品与版本 | `products` | product | ✓ | ✓ | ✓ | ✓ `products.read` | `GET products` | 403 / 403 | ✓ |
| 25 | 商业许可 | `licenses` | product | ✓ | ✓ | ✓ | ✓ `licenses.read` | `POST licenses/search` | 403 / 403 | ✓ |
| 26 | 成员管理 | `members` | bookmark | ✓ | ✓ | ✓ | ✓ `iam.members` | `GET iam/members` | 内置 / 403 | ✓ |
| 27 | 角色管理 | `roles` | bookmark | ✓ | ✓ | ✓ | ✓ `iam.roles` | `GET iam/authorization` | 内置 / 403 | ✓ |
| 28 | 授权记录 | `grants` | member | ✓ | ✓ | ✓ | ✓ `iam.roles` `iam.bindings` | `GET iam/authorization` | 内置 / 403 | ✓ |
| 29 | 权限试算 | `effective` | member | ✓ | ✓ | ✓ | ✓ `iam.roles` `iam.bindings` `iam.members` | `POST iam/effective-permissions/preview` | 内置 / 403 | ✓ |
| 30 | 空间审计 | `audit` | target | ✓ | ✓ | ✓ | ✓ `platform.audit` | `POST iam/audit/search` | 内置 / 403 | ✓ |
| 31 | 空间管理 | `spaces` | bookmark | ✓ | ✓ | ✓ | ✓ `platform.spaces` | `POST spaces` | 内置 / 403 | ✓ |
| 32 | 模块管理 | `modules` | module、check | ✓ | ✓ | ✓ | ✓ `platform.modules` | `GET modules` | 内置 / 403 | ✓ |
| 33 | 个人安全 | `security` | bookmark | ✓ | ✓ | ✓ | ✓ 已登录 | `GET me/sessions` | 内置 / 401 | ✓ |
| 34 | 我的权限 | `capabilities` | bookmark | ✓ | ✓ | ✓ | ✓ 已登录 | `GET me/capabilities` | 内置 / 401 | ✓ |
| 35 | 服务器管理 | `servers` | view | ✓ | ✓ | ✓ | ✓ `nodes.read` | `GET nodes/servers` | 403 / 403 | ✓ |
| 36 | 授权组 | `grant-groups` | group | ✓ | ✓ | ✓ | ✓ `iam.roles` `iam.bindings` | `GET iam/authorization` | 内置 / 403 | ✓ |
| 37 | 委派上限 | `delegation` | bookmark | ✓ | ✓ | ✓ | ✓ `iam.roles` `iam.bindings` `iam.delegation` | `GET iam/authorization` | 内置 / 403 | ✓ |
| 38 | 通知与告警 | `inbox` | bookmark | ✓ | ✓ | ✓ | ✓ `notices.read` | `POST notices/list` | 403 / 403 | ✓ |
| 39 | 通知中心 | `notifications` | bookmark | ✓ | ✓ | ✓ | ✓ `notifications.receive` | `GET notifications/email` | 404 / 403 | ✓ |
| 40 | 设备总览 | `device-overview` | bookmark | ✓ | ✓ | ✓ | ✓ `identity.read` | `POST devices/overview` | 403 / 403 | ✓ |
| 41 | 镜像管理 | `images` | project | ✓ | ✓ | ✓ | ✓ `containers.read` `projects.read` `delivery.read` `delivery.artifacts` | `POST containers` | 403 / 403 | ✓ |

## 额外边界

- 按七个分组的 128 种授权组合、行内各入口的授权子集和四个账号入口的 16 种组合核对可达地址。浏览器带着旧版及混合布局偏好刷新后仍显示相同的 24 项，另验原分组名、七个领域的整行入口与页内链接、Esc 焦点、抽屉转横屏及取消离开时的角色草稿。
- 仅有成员管理权限时，搜「空间与权限」只显示成员管理，搜「空间管理」无结果。在成员页撤掉空间管理权限，空间管理链接和只剩一项的页内导航应立即消失，接口返回 403，成员管理仍可用。
- `iam.bindings` 依赖 `iam.roles`，`iam.delegation` 又依赖 `iam.bindings`。后端拒绝省略依赖的角色创建请求（400）。实际专项账号不授予 `iam.members` 仍可核对授权组、委派上限，不能读取成员名单。仅提供单个菜单候选的情况另用纯函数测试，未放宽服务端约束。
- 只有分组维护权而无节点读取权时，显示申请权限的提示，不加载节点或分组列表。仅能查看单个节点的账号不能读取其他主机。只有 SSH 权限不能绕过节点授权。撤掉设备接入后仍可查看已授权的遥测总览。
- 仅事件权限不读取邮件、站内通知或无权查看的订阅记录。增加事件订阅与遥测读取权后，仅请求可读订阅。
- 在另一标签页停用模块，不刷新当前页面，逐个确认 22 次入口失效。停用邮件后站内通知仍可用，停用站内通知后仍可刷新获准的事件订阅。工作台和设备总览同步移除未读统计并保留读数，两处各补一次聚合查询。停掉所有执行来源后，有冻结审批权限的账号仍能查看任务中心，直至最后的审批来源也停用。
- 容器清单要求同一项目范围的项目、交付、产物、容器读取权。仅授权一个项目时，其他项目的链接不能加载清单、显示项目名称或自动打开已授权项目，直接请求其他项目的容器清单返回 403。撤掉产物权限会关闭容器入口，已获准的交付页仍可访问。执行图、服务监控、统一日志与分批运维用没有项目权限的账号分别验证。周历指向已失效的运维方案时提示当前不可见，保留回到全部方案的入口。
- 公开状态页 `/console/status` 用未登录浏览器在三个尺寸检查就绪状态。`/console/authorize` 独立检查 320px 授权范围、同意与拒绝回调、兑换和撤销，不显示工作区菜单。在另一个会话停用应用模块，已打开的确认页和复制的有效链接都收回同意与拒绝操作，授权详情和提交接口均拒绝（403）。未安装应用模块的基础包也无法进入确认页。

## 复跑

在仓库根目录运行 `bash tools/check-navigation.sh`，使用与 Verify 的 `navigation` 任务相同的精简包与完整包。脚本会在 `web` 下按锁文件安装依赖和构建。无需正在运行的实例。已有本次构建时，在 `web` 下运行 `npm run test:navigation` 即可。

| 复查内容 | 在 `web` 下执行 |
| --- | --- |
| 固定布局、旧偏好兼容和键盘焦点 | `node tests/menu-layout.test.mjs && node tests/experience.mjs` |
| 指定路径的三种尺寸，例如授权组和设备总览 | `node tests/navigation-paths.mjs grant-groups device-overview` |
| 同名项目、服务、服务器、应用、产品、版本、许可和空间切换 | `node tests/navigation-search.mjs` |
| 专项权限、部分撤权和对象范围 | `node tests/navigation-access.mjs permissions` |
| 精简包、模块停用、不可用的确认页 | `node tests/navigation-access.mjs installation` |
| 跨会话停用、重新启用和延迟统计 | `node tests/module-sync.mjs` |
| 独立 OAuth 实际回调、停用后的授权确认 | `npm run build:flows && npm run test:oauth` |

测试在逐项断言后打印路径结果。任一项失败会使任务失败。浏览器用例不接入生产设备、客户数据库或外部通知服务。
