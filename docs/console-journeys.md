# 控制台入口、表单与返回位置

用于 #385 的逐页迁移与回归。旧入口均保留 `/console/<路径>`。无实例参数时从列表进入，有明确参数就定位原对象。对象不存在、参数重复或读权丢失时提示重新选择，不代选相邻对象。切换空间后丢弃上一个空间的记录。

**如何读表**　“入口与首屏”到“返回”列是各工单应交付的交互。每行的路径也是 [浏览器用例](../web/tests/navigation-cases.mjs) 的唯一编号。[原始测试记录](navigation.md#逐项记录) 按相同编号列出书签参数、三种宽度、接口、停用与撤权结果。下表给出复跑该路径的一组授权，其他可用组合仍由模块和对象权限决定。业务操作的写入权限另验。

| 路径 | 原入口 | 入口与首屏 | 详情或操作目标 | 新增和编辑方式 | 返回 | 用例授权 | 跟踪 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| home | 工作台 | 工作台摘要 | 待办或资源 | 直接打开 | 原摘要 | 登录 | #385 |
| tasks | 任务中心 | 待办与审批 | 来源、状态、目标记录 | 业务页预览确认 | 原筛选与游标 | actions.read | #385 |
| calendar | 计划周历 | 当前周计划 | 日期、时区、页码和计划 | 来源页编辑 | 原周与冲突筛选 | services.read | #385 |
| catalog | 资源目录 | 分类与搜索结果 | 资源、属性、文档与历史 | 简单标签弹窗，批量或附件配置整页 | 视图与原行 | catalog.read | #379 |
| nodes | 节点清单 | 节点管理 · 节点列表 | node 指定的节点 | 登记与导入整页，改名弹窗 | 原分组与节点行 | nodes.read | #360 |
| node-types | 节点类型 | 节点管理 · 类型 | 类型版本或 kind 预填 | 字段定义整页 | 登记草稿或类型列表 | nodes.types | #360 |
| node-groups | 节点分组 | 节点管理 · 分组 | 组成员或 snapshot 审批 | 名称弹窗，成员与范围整页 | 原分组或群控草稿 | nodes.groups nodes.read | #360 |
| devices | 设备接入 | 设备管理 · 接入 | node 指定的设备 | 接入整页，身份变更按影响确认 | 原设备 | identity.read | #380 |
| vault | 凭据管理 | 凭据列表 | 版本或 node、endpoint 引用 | 分配与轮换整页 | 原凭据或连接 | vault.manage | #379 |
| telemetry | 设备观测 | 设备管理 · 观测 | node、panel、field 或对比 | 告警窗口弹窗 | 原字段与时间 | telemetry.read | #380 |
| actions | 设备动作 | 设备管理 · 动作 | node 的动作记录 | 参数与预览整页 | 原设备与动作 | actions.read | #380 |
| batches | 群组控制 | 批次列表 | view 历史、冻结目标 | 批次编排整页 | 原批次或分组 | batches.read | #380 |
| scenes | 场景与操作 | 项目下的实例与模板 | project 下的实例 | 命名弹窗，绑定与发布整页 | 原项目与实例 | scenes.read projects.read | #381 |
| projects | 项目工作台 | 项目管理 · 项目集合 | project 指定的项目 | 名称弹窗，初始化整页 | 原项目行或业务引导 | projects.read | #377 |
| settings | 分层配置 | 项目管理 · 配置 | project、环境或空间默认值 | 配置与影响预览整页 | 原作用域与项目 | projects.defaults | #378 |
| engine | 执行图 | 流程列表 | graph 与运行版本 | 画布整页，运行参数弹窗 | 流程与版本 | engine.read | #381 |
| services | 服务监控 | 服务健康列表 | service 的健康历史 | 策略整页 | 筛选与服务行 | services.read | #382 |
| containers | 容器与应用迁移 | 项目容器 | project、operation | 迁移整页 | 原容器与项目 | containers.read projects.read delivery.read delivery.artifacts | #378 |
| delivery | 项目交付 | 项目交付摘要 | project、panel、运行编号 | 向导及构建配置整页 | 原项目与页签 | delivery.read projects.read | #378 |
| ops | 分批运维 | 计划列表 | plan 固定的版本与批次 | 运维计划整页 | 原计划，失效时可重选 | ops.read | #382 |
| logs | 统一日志 | 来源列表与跨源检索 | 来源和原运行 | 来源配置整页 | 原来源与时间段 | logs.read | #382 |
| ai | AI 助手 | 会话与草稿 | section 提案或诊断 | 会话内输入，配置整页 | 原问题与焦点 | ai.use | #385 |
| clients | 控制端应用 | 应用列表 | 应用与授权范围 | 应用配置整页，密钥一次性展示 | 原应用行 | clients.read | #383 |
| references | 我的引用 | 账号菜单 · 我的凭据引用 | 获准的用途与版本 | 查看与复制 | 原引用 | vault.use | #385 |
| products | 产品与版本 | 产品列表 | product、版本与安装 | 新建弹窗，版本发布整页 | 原产品与版本 | products.read | #383 |
| licenses | 商业许可 | 许可列表 | product 下的许可与席位 | 许可与迁移整页 | 原产品与页码 | licenses.read | #383 |
| members | 成员管理 | 成员与空间 · 成员 | 成员与授权 | 改名弹窗，授权整页 | 原成员 | iam.members | #384 |
| roles | 角色管理 | 角色与权限 · 角色 | 角色与权限树 | 角色配置整页 | 原角色或授予草稿 | iam.roles | #384 |
| grants | 授权记录 | 角色与权限 · 授权 | member 的授权范围 | 授予整页，撤销确认 | 原成员 | iam.roles iam.bindings | #384 |
| effective | 权限试算 | 角色与权限 · 试算 | member 的权限来源 | 当前页面试算 | 原成员与资源 | iam.roles iam.bindings iam.members | #384 |
| audit | 空间审计 | 审计查询 | target 与精确关联记录 | 直接检索 | 原检索与页码 | platform.audit | #357 |
| spaces | 空间管理 | 成员与空间 · 空间 | 当前管理对象 | 新建和改名弹窗 | 原空间行 | platform.spaces | #384 |
| modules | 模块管理 | 模块列表 | module、check 诊断项 | 影响预览确认 | 原诊断项或业务入口 | platform.modules | #384 |
| security | 个人安全 | 账号菜单 · 安全 | 本人账号与会话 | 当前页改密，撤销确认 | 原会话列表 | 登录 | #385 |
| capabilities | 我的权限 | 账号菜单 · 权限 | 当前对象能力 | 直接查看 | 原筛选 | 登录 | #385 |
| ssh | SSH 主机连接 | 节点管理 · SSH | 服务器与端点 | 接入整页 | 原主机或节点 | ssh.read nodes.read | #362 |
| grant-groups | 授权组 | 角色与权限 · 授权组 | group 指定的范围 | 成员和范围整页 | 原组或角色草稿 | iam.roles iam.bindings | #384 |
| delegation | 委派上限 | 角色与权限 · 委派 | 委派来源与范围 | 分配整页，撤回确认 | 原筛选与成员 | iam.roles iam.bindings iam.delegation | #384 |
| inbox | 通知与告警 | 收件箱 | 消息、告警与订阅 | 查看和退订确认 | 原事件与筛选 | notices.read | #356 |
| notifications | 邮件通知 | 账号菜单 · 邮件 | 本人地址与偏好 | 当前页验证邮箱 | 原偏好 | notifications.receive | #385 |
| device-overview | 设备总览 | 设备管理 · 总览 | 状态摘要与设备 | 按设备进入接入 | 原状态与设备行 | identity.read | #380 |

## 表单选择与返回

- **名称、改名**　用 `NameEditor`，由调用方持有输入和 `useAction`，请求未结束时禁止重复提交。输入法组合时回车只选字，空白不可提交，失败保留名称，Esc 或取消后焦点回到原入口。分组转到成员配置时只传递当前输入，不把名称写入地址。后续预览和权限核验由对应业务接口决定，同一时间只出现一层对话框。
- **登记、初始化、导入**　使用可刷新的整页地址。节点登记 `nodes?register=1` 选择已发布版本，按需增加端点和字段。导入 `nodes?import=1` 先预览再写入，回到原筛选，刷新后重新选择文件。分组的 `node-groups?create=1` 可选择成员与场景角色。编辑期间 `useDraft` 保护尚未保存的改动，敏感数据不进入历史记录。
- **分步保存**　`projects?create=setup` 先创建项目，成功后地址增加已保存的项目编号。随后逐个添加环境，允许跳过。刷新重新验证该项目，失败后保留当前输入，已完成步骤无需重做。完成进入该项目，取消或返回不主动删除已保存的数据。
- **领域表单**　复制时只带允许复用的字段并生成新对象，批量导入和跨对象选择在整页完成。危险操作另行展示影响及确认。上表按入口列出迁移目标，各领域验收时核对详情、列表位置和动作权限。上面的公共用例见 `projects.mjs`、`inventory.mjs`（含 `node-intake.mjs`）和 `node-table.mjs`。

## 每行如何复验

1. 在 `web` 下执行 `npm run build` 和 `npm run build:complete`，再运行 `npm run test:navigation`。清单检查对齐路径、旧名、用例权限及菜单集合。路径测试按 1440、390、320 像素逐项输出结果，单独复跑可用 `node tests/navigation-paths.mjs nodes projects`。
2. `navigation-access.mjs` 分别验证精简包、停用、专项授权、撤权及未登录直达。对仅获同组一个入口的用户核对可达页和实际请求。切换空间后不得带入原实例、列表搜索内容或草稿。
3. 每次迁移额外检查鼠标和键盘进入、取消和失败后保留输入、保存后定位、浏览器返回与刷新、无权和失效链接。只在当前会话记住筛选和焦点。复制链接只携带允许公开的目标参数。登录密码、验证码、业务密钥和私人搜索词不得写入地址或持久草稿。
4. 旧路径基线和新业务验收分开记录。基线通过只说明旧入口仍能访问。新表单、实例操作和跨页面返回须在对应工单提供实测结果。

## 独立入口

登录与初始化按 `tests/accounts.mjs`、`tests/console.mjs` 检查登录、首次密码要求和账号菜单。匿名服务状态由 `navigation-paths.mjs` 在三个视口核对。OAuth 授权及回调按 `tests/oauth.mjs` 检查。这些入口不计入上表的 41 条。
