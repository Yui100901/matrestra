# 生产发布和原件回滚

文件和目录在「项目管理 → 选择项目 → 执行图」中部署。`delivery`、`containers`、`complete` 三种安装组合都包含此能力，需启用交付及其依赖模块。[#508](https://github.com/Yui100901/matrestra/issues/508) 已移除独立生产审批和直接部署入口。任务中心不再受理生产发布或回滚，旧申请、批准和链接不能启动部署。若现场要求双人审批，请先按现场流程完成审批，执行图本身不提供这项保证。

## 当前操作

1. 由具备 `platform.modules` 和相应服务器授权的管理员在「服务器管理 → 选择服务器 → 构建与部署」确认[服务器用途](deployment.md)为生产部署，核实 SSH 指纹、执行账号、专用根目录和管理员控制的健康检查程序。生产指纹不能同时用于构建或测试。打开项目的「服务」核对环境、服务和绑定实例。部署阶段取决于目标主机策略，不能只看环境名称。
2. 在已发布的执行图上点「运行与记录」，启动前核对版本、入口、目标修订、产物及实际部署范围。首次配置可选「新建执行链 → 构建并部署」或「部署已有产物」。保存草稿后需预检并发布版本。发布版本和启动运行是不同操作。
3. 从运行步骤打开「查看部署详情」，按部署编号核对执行人、目标、切换前后版本和健康检查。多目标部署逐台核实，检查失败时新版本可能已生效。回执不明时先按[中断与恢复](deployment.md#中断与恢复)核对原操作，避免重复切换。

| 操作 | 所需权限与条件 |
| --- | --- |
| 查看并手动运行 | 对项目具备 `projects.read`、`delivery.read`、`delivery.artifacts`，对执行图具备 `engine.read`、`engine.run`。每一步按运行人实际授权复核 |
| 部署文件 | 生产目标要求 `delivery.execute` 和健康检查，测试目标要求 `delivery.deploy`。另需对应引用的 `projects.automate`、目标的 `nodes.read`、`ssh.read`、`ssh.use`、空间的 `vault.use` 和本人有效连接凭据引用 |
| 新建或维护 | 新建项目执行图需要 `projects.manage` 和 `engine.create`，修改和发布分别需要 `engine.edit`、`engine.publish`。维护目标另需 `delivery.targets`。运行构建步骤另需[构建授权](builds.md) |
| 核对不明回执 | 原作业退出后，具备 `delivery.reconcile` 和对应项目、原件及目标访问权的人员在部署详情中选择「核对目标」 |

## 用已验证原件恢复

先暂停相关发布，分别核对受影响实例的实际槽位、摘要和业务状态。在「服务」中选择对应实例的「用历史产物建链」，或运行已有的「部署已有产物」入口。选择同一项目中[仍可读取且核验通过的原件](artifacts.md#保留与恢复)，检查本次目标及[部署变量](deployment.md#让服务读取部署变量)，只向需要恢复的实例启动新运行。当前生产权限、主机策略和健康检查仍然生效。缺少原件或摘要不匹配时停止，不用重新构建的文件冒充原件。

这次运行会产生新的部署记录。核对原件编号、原始构建、恢复后的版本和业务响应。文件切换不会恢复旧环境变量、自动重载进程或撤销数据库、队列及其他外部写入。相关恢复和补偿需单独执行并验收。

当前实现可查[部署权限和目标检查](../internal/modules/delivery/app/plan.go)、[图任务和传输复核](../internal/modules/delivery/app/transfer.go)、[项目执行图用例](../internal/host/delivery_project_chain_test.go)和[已移除入口的回归检查](../internal/host/task_reviews_test.go)。[容器操作](containers.md)另有执行权限与身份验证要求。

<details>
<summary>历史资料 · 2026-12-24 旧版双人审批流程与隔离验收</summary>

下列角色、接口、票据时限、回滚申请及回归命令只供查阅当时的构建和审计记录。当前版本已移除这些生产决策接口，请按上文操作。

## 准备与授权

1. 在控制端的 `MATRESTRA_DEPLOY_HOSTS` 中登记 `stage` 为 `production` 的主机，并为它设置专用根目录和必填的 `probe`。每次变更都递增策略修订。主机指纹不能同时用于构建或测试。所有空间的别名共享保护，即使只装运维模块，仍须分发同一份生产策略。生产机器的通用命令、文件写入、重启、下线均被阻止。只读文件查询仍须单独授权。
2. 为各账号分别授权。基础权限为 `projects.read`、`delivery.read` 和 `delivery.artifacts`。各权限必须覆盖实际项目，角色修订内还需满足清单中的依赖。管理员无默认代办权。
3. 申请人需要 `delivery.request` 和 `delivery.execute`，以及所选资源的 `projects.automate`、`nodes.read`、`ssh.read`、`ssh.use`、空间 `vault.use` 和对应的个人凭据引用。回滚另需 `delivery.rollback`。目标维护、操作核对权限分别为 `delivery.targets` 和 `delivery.reconcile`。
4. 独立审批人需要 `delivery.approve`，可以在申请中查看目的、风险、原件、主机指纹与路径、策略修订、凭据版本、基线和检查结果，无需获得 SSH 凭据。人员、账号与成员必须分别不同。禁止共用账号。通用图、自动化规则、子流程都只能使用测试部署步骤。

## 流程与接口

所有路径均在 `/api/v1/delivery/releases` 下使用登录会话 POST。字段见 [B1 构建中的 api/releases.go](https://github.com/Yui100901/matrestra/blob/2278d593ce93fded39efb618a4a6b52b1dc99dec/api/releases.go)。

| 路径 | 输入 | 结果 |
| --- | --- | --- |
| 根路径 | ReleaseQuery | 按项目分页，每页最多 50 条，未提交预览仅本人可见 |
| `/preview` | ReleaseInput | 读取实际基线，固定原件元数据、主机、服务、策略、顺序与授权。只读预览不部署 |
| `/detail` | ReleaseRef | 返回最新修订、可用操作、目标结果、最近 20 条原件核验和审计索引 |
| `/check` | ReleaseCommand | 预检指定修订、权限和操作条件，不签发票据 |
| `/review` | ReleaseReview | 批准与执行验证身份，拒绝与撤回仅确认影响。票据绑定本次操作、修订、意见、账号与服务端快照 |
| `/apply` | ReleaseApply | 提交申请时直接写入，其余操作原子消费对应的一次性票据。返回新修订。只有执行会预占目标并入队 |

- 只有预览人可直接「提交申请」（`request`）。此时仅送独立审批，无需再次验证身份，也不会开始部署。
- 审批人必须写明依据。批准 `approve` 会授权后续切换，须核对目标顺序、原件、风险和意见，验证当前登录密码和已绑定的动态码。驳回 `reject` 只需确认一次。原申请人可在执行前选择「撤回申请」（`withdraw`），确认后原批准随之失效。
- 批准后只有原申请人可 `execute`，生产发布和原件回滚都要单独验证身份。不能换部署内容。变更用途、目标、输入或原件需新申请。
- 从预览开始 30 分钟内完成。执行前再读实际基线，在取得目标锁后和每次发送、切换前后重新核对。撤权再授、策略变化、超时或基线变化时旧批准失效。不可将服务端拒绝当成权限配置完成。
- 每次按指定顺序最多 10 个不同的物理目标，每批一台。健康检查未通过会暂停，后续批次释放预占并记为跳过。暂停是本次申请的终态，不能重放批准。回执不明时先去「跨机部署」核对，严禁猜测实际状态。按申请标识、事件标识组成的审计索引关联执行和回执。

## 恢复到历史原件

1. 冻结新写入，核对当前实际槽位和摘要，确定受影响目标。健康检查失败也可能已切换成功。
2. 在历史发布中选择已验证目标的「用此原件申请回滚」。`restoreId` 指向历史申请，项目、实际路径、指纹、原件标识和摘要必须匹配。仅选择要恢复的目标，仍在原版本的机器无需切换。缺件、内容异常、平台不同须停止，先按原件恢复流程校验，禁止重构替代。
3. 说明理由、影响和数据变更，重新申请、独立审批并由原申请人执行。检查新部署记录中的被替换版本、恢复后的实际版本、原始构建编号及业务检查。单独记录补偿结论。
4. **文件切换无法撤销数据库、消息队列或其他外部写入。** 涉及不可逆变更时，按专项方案冻结相关入口、检查数据兼容性，由对应负责人恢复或补偿并验收。文件检查通过不能证明数据已恢复。

## 隔离验证记录

2026-12-24 使用构建 `774277e` 的 complete 测试程序，在 Linux amd64 上用独立非 root SSH 账号、四台隔离 SSH 端点、独立临时 SQLite 库执行 `TestOptInP4Release`。两台受保护目标使用运维侧固定的只读检查，接受 A，拒绝 B。测试账号与提交均为合成数据。应用测试时钟固定，按审计插入顺序复核。

| 步骤 | 预期与实测 | 申请与批准事件索引 |
| --- | --- | --- |
| 发布 A | 两台均为 A，检查通过 | `K2KR7CTYWBWPVBU7WOZBXRWF23.4U6FHX4MR2KWCDDK6HK7ZH46HY` |
| 发布 B | 首台实际切换到 B 后检查失败，次台跳过仍为 A | `ZQQNWUIABIM6TNV6WWHS3GRAKD.NGEBBOLKHRE6EAEEDPGW4M7KNY` |
| 仅恢复首台 | 独立批准，替换 `EGBTCC3R5SXD7P5GOUGWJ4OAKE` 为 `A5XRYACAM3J6QM6IMDB4CSSRBU`，两台均为 A | `IYXFZJ5DRYV3BGVFPRZH5Y6HEL.XDMQA7D3JIIVLDWWEDWWFRY2UJ` |

- A 从 `db6914c38842ba2099a691e1de9db1710b33c26f` 构建。恢复前后原件 `LZOSISK67GHUAHQT37QFJ2FJJU`、构建 `22THQODQILXAC6VKDCUUWTUDEU`、SHA-256 `559aead08264d5795d3909718cdd05abd49572e84fe55590eef31a88a08fdffd` 一致。
- B 对应 `e6d566c221fdbc2f7a8785198fa56ac75993338c`，构建 `EZPL2NUMLWKILCFTJVKPVWYQC7`，暂停索引 `ZQQNWUIABIM6TNV6WWHS3GRAKD.5Y6BLMLRBQXCGWJLCWKSEL3Z6U`。未执行数据库恢复、生产切换、容器应用或 AI 写操作。

## 控制台和服务端回归

- `TestReleaseConsole` 在 delivery 与 complete 页面上使用独立浏览器会话、实际权限和 SQL 状态机，SSH 边界使用测试替身。子测试 `definition_saves` 验证普通授权成员和安装管理员各自在绑定动态码前后保存定义、取消和确认影响。子测试 `production_releases` 验证独立申请、审批和执行。先构建相应前端，再从仓库根目录运行 `MATRESTRA_TEST_RELEASE_WEB=delivery go test -count=1 -run '^TestReleaseConsole$' ./internal/host`，完整装配将变量设为 `complete`。
- `TestProductionRelease` 系列覆盖并发、身份、撤权、过期、凭据与目标修订、原件损坏或丢失、实际基线漂移、丢回执与重启。`TestOpsProductionBlockAtPreviewAndDispatch` 覆盖通用运维入口和排队后重验。

</details>
