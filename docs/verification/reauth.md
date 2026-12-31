# 再次验证逐项核对表

#365 按动作的实际影响决定是否再次验证，#370 覆盖账号和独立输入。下表对照 `761679a` 的 40 处前端 `Sensitive` 与 40 处后端 `Confirm`，记录逐项复核结果。每条条件按主要交互计一次。部分动作在特定条件下会提高风险等级，执行时以该行的具体条件和服务端实时判断为准。

| 领域 | 基线入口对数 | 直接 | 预览 | 确认 | 重验 | 阻止 | 条件合计 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| #366 产品、项目和许可 | 5 | 11 | 0 | 33 | 5 | 2 | 51 |
| #367 节点、设备与凭据 | 8 | 10 | 4 | 17 | 7 | 4 | 42 |
| #368 交付与运维 | 13 | 17 | 5 | 35 | 9 | 1 | 67 |
| #369 自动化、通知和 AI | 13 | 15 | 3 | 37 | 9 | 0 | 64 |
| #370 成员密码 | 1 | 0 | 0 | 0 | 1 | 0 | 1 |
| 本轮合计 | 40 | 53 | 12 | 122 | 31 | 7 | 225 |

第五批复核时，将下表的原始页面、复核接口、签发和消费函数逐一与 `761679a` 源码对照，40 组均能定位。本次 #585 复验的 356 个调用和输入标记与有效登记逐项相符。重复出现的同一标记按出现次数计数，动作和条件另按上表统计。

一次确认和身份重验共用前端组件。截至 #585，服务端有 21 处身份票据签发和 21 处消费，另有 54 处影响确认签发和 54 处消费。单个调用点可能处理多种动作。保留重验的具体条件和理由见各表的「现行交互和理由」列。登录、改密、验证器及其他独立入口见[账号专项](../auth-account.md)。

## 哪些操作还会要求验证本人

下表汇总保留重验的条件。每项的调用位置、具体后果和回归证据可按工单在下方查找。表单能否直接保存取决于实际效果。

| 领域与工单 | 要求验证本人的动作 | 主要风险 |
| --- | --- | --- |
| 产品与商业许可 #366 | 放宽产品策略或改变能力，签发许可或按旧许可剩余期限换发密钥 | 已有安装可能获得新权益，密钥可用于激活 |
| 应用 #366 | 轮换机器密钥、授予第三方代操作权限 | 交出可用身份或开放代操作 |
| 节点与设备 #367 | 批准高风险快照，签发或重发设备注册码、轮换身份、批准接入 | 放行高风险目标或新的设备身份 |
| SSH 与凭据 #367 | 信任与原记录不符的主机指纹，轮换或绑定凭据 | 可能向另一台主机发送凭据，或改变连接使用的身份 |
| 自动触发与生产发布 #368 | 新建、修改或恢复启用仓库自动触发器，批准、执行生产发布或回滚 | 外部事件可以触发作业，生产切换可能中断服务 |
| 容器与运维 #368 | 批准容器生产操作、打包卷数据、恢复到生产，执行整机重启或下线 | 可能导出数据、停写或中断同一主机上的多个服务 |
| 设备与规则 #369 | 高风险单台或批次动作，开放应用或资源事件触发场景，启用能触达子图、外部步骤或下游派发的非 API 规则 | 可能不可逆地操作设备，或授权自动执行和跨图派发 |
| 通知与智能助手 #369 | 启用或替换 SMTP 配置，新增可用外部模型主机，启用或变更受限工具、批准受限执行、通过工具查服务器或执行命令 | 可能改变邮件和上下文的外发目标，或开放远程执行权限 |
| 账号 #370 | 管理员重置他人密码 | 能够接管另一成员的账号，已有会话立即失效 |

运维重试和恢复按原操作判断。两行在统计中归入确认，涉及整机重启或下线时仍须重验。另有[本人改密](../auth-account.md#登录本人安全和会话)与[验证器变更](../auth-account.md#验证器)使用独立校验。首次登录、会话过期后重新登录、填写新业务密钥和验证收件邮箱各有自己的用途，均不计入上表的身份重验。

## 调用位置

按复核接口关联下方动作、页面、服务端和工单。接口名是 [API 客户端](../../web/src/api/generated.ts) 中可直接查到请求方法与路径的 operationId。页面相对 `web/src/features/`，Go 位置相对 `internal/modules/`，`#` 后为调用者函数。预览栏的“—”指无独立预览接口，页面可能先取详情、做本地检查或展示已有计划。表内顺序不表示每个分支都调用全部接口。

删除线保留原位置作历史对照，表示该位置已不再调用列出的记号。一个函数可能仍在原处处理影响确认。新调用位置在后面的增量表单独登记。例如项目核对从 `Projects.tsx` 迁至 `ProjectReview.tsx`，部署核对迁至 `DeploymentDetail.tsx`，运维签发迁至 `ops/app/impact.go`，动态码校验集中到 `issueConfirmation` 的身份分支。

| 工单 | 页面 | 预览 | 复核接口 | 提交 | Confirm | Consume |
| --- | --- | --- | --- | --- | --- | --- |
| #366 | products/Confirmation.tsx | productPreview | productReview | productApply | products/app/change.go#Review | products/app/change.go#Apply |
| #366 | ~~projects/Projects.tsx~~ | projectPreview | projectReview | projectApply | ~~projects/app/change.go#Review~~ | ~~projects/app/change.go#Apply~~ |
| #366 | projects/Settings.tsx | settingPreview | settingReview | settingApply | ~~projects/app/setting_change.go#ReviewSetting~~ | ~~projects/app/setting_change.go#ApplySetting~~ |
| #366 | clients/Editor.tsx | clientPreview | clientReview | clientApply | clients/app/change.go#Review | clients/app/apply.go#Apply |
| #366 | licenses/Licenses.tsx | licensePreview | licenseReview | licenseApply | licenses/app/manage.go#Review | licenses/app/manage.go#Apply |
| #367 | inventory/Nodes.tsx | nodePreview | nodeReview | nodeSave | ~~nodes/app/write.go#Review~~ | ~~nodes/app/write.go#Save~~ |
| #367 | inventory/GroupChange.tsx | nodeGroupPreview | nodeGroupReview | nodeGroupSave | ~~nodes/app/groups.go#GroupReview~~ | ~~nodes/app/groups.go#GroupSave~~ |
| #367 | inventory/Groups.tsx | — | nodeApprovalReview | nodeApproval | nodes/app/snapshots.go#ApprovalReview | nodes/app/snapshots.go#Approve |
| #367 | inventory/NodeImport.tsx | nodeTablePreview | nodeTableReview | nodeTableApply | ~~nodes/app/import_apply.go#ReviewTable~~ | ~~nodes/app/import_apply.go#ApplyTable~~ |
| #367 | inventory/CatalogFields.tsx | catalogPreview | catalogReview | catalogApply | ~~catalog/app/profiles.go#Review~~ | ~~catalog/app/profiles.go#Apply~~ |
| #367 | devices/Devices.tsx | devicePreview | deviceReview | deviceApply | identity/app/manage.go#Review | identity/app/manage.go#Apply |
| #367 | ssh/Connections.tsx | — | sshReview | sshApply | ssh/app/bindings.go#Review | ssh/app/bindings.go#Apply |
| #367 | vault/Vault.tsx | vaultPreview | vaultReview | vaultApply | vault/app/change.go#Review | vault/app/change.go#Apply |
| #368 | delivery/Repositories.tsx | repoPreview | repoReview | repoApply | ~~delivery/app/repos.go#Review~~ | ~~delivery/app/repos.go#Apply~~ |
| #368 | delivery/ProjectChainsProfile.tsx | deliveryBuildPreview | deliveryBuildReview | deliveryBuildApply | ~~delivery/app/profiles.go#ReviewBuild~~ | ~~delivery/app/profiles.go#ApplyBuild~~ |
| #368 | delivery/ServiceTarget.tsx | targetPreview | targetReview | targetApply | ~~delivery/app/targets.go#ReviewTarget~~ | ~~delivery/app/targets.go#ApplyTarget~~ |
| #368 | delivery/Hooks.tsx | repoHookPreview | repoHookReview | repoHookApply | delivery/app/hooks.go#HookReview | delivery/app/hooks.go#HookApply |
| #368 | delivery/Migrations.tsx | — | migrationReview | migrationApply | ~~delivery/app/migration_change.go#ReviewMigration~~ | ~~delivery/app/migration_change.go#ApplyMigration~~ |
| #368 | ~~delivery/Deployments.tsx~~ | deployPreview | deployReview | deployApply | ~~delivery/app/plan.go#ReviewDeploy~~ | ~~delivery/app/plan.go#ApplyDeploy~~ |
| #368 | ~~delivery/Deployments.tsx~~ | — | deployCheckReview | deployCheck | ~~delivery/app/reconcile.go#ReviewReconcile~~ | ~~delivery/app/reconcile.go#Reconcile~~ |
| #368 | ~~delivery/ReleaseRecord.tsx~~ | releasePreview、releaseCheck | releaseReview | releaseApply | ~~delivery/app/release_actions.go#ReviewRelease~~ | ~~delivery/app/release_actions.go#ApplyRelease~~ |
| #368 | delivery/Artifacts.tsx | — | deliveryPruneReview | deliveryPrune | ~~delivery/app/artifacts.go#ReviewPrune~~ | ~~delivery/app/artifacts.go#Prune~~ |
| #368 | containers/Record.tsx | containerPreview、containerDecisionPreview | containerReview | containerApply | containers/app/decision.go#Review | containers/app/decision.go#Apply |
| #368 | services/Services.tsx | servicePreview | serviceReview | serviceApply | ~~services/app/policy.go#Review~~ | ~~services/app/policy.go#Apply~~ |
| #368 | logs/Logs.tsx | — | logReview | logApply | ~~logs/app/sources.go#Review~~ | ~~logs/app/sources.go#Apply~~ |
| #368 | ops/Ops.tsx | opsPreview | opsReview | opsApply | ~~ops/app/preview.go#Review~~ | ops/app/run.go#Apply |
| #369 | actions/Actions.tsx | actionPreview | actionReview | actionApply | actions/app/plan.go#Review | actions/app/store.go#Apply |
| #369 | actions/Actions.tsx | — | actionReviewCheck | actionCheck | ~~actions/app/confirmation.go#ReviewCheck~~ | ~~actions/app/confirmation.go#CheckResult~~ |
| #369 | batches/Composer.tsx | batchPreview | batchReview | batchApply | batches/app/preview.go#Review | batches/app/store.go#Apply |
| #369 | scenes/Editor.tsx | scenePreview | sceneReview | sceneApply | scenes/app/change.go#Review | scenes/app/change.go#Apply |
| #369 | engine/Rules.tsx | graphRulePreview | graphRuleReview | graphRuleApply | engine/app/rules.go#RuleReview | engine/app/rules.go#RuleApply |
| #369 | notifications/Channel.tsx | smtpPreview | smtpReview | smtpApply | notifications/app/channel.go#Review | notifications/app/channel.go#Apply |
| #369 | notifications/Notifications.tsx | — | emailReview | emailRequest | ~~notifications/app/email.go#ReviewEmail~~ | ~~notifications/app/email.go#RequestEmail~~ |
| #369 | notifications/History.tsx | — | mailReview | mailApply | ~~notifications/app/history.go#ReviewDecision~~ | ~~notifications/app/history.go#ApplyDecision~~ |
| #369 | ai/Models.tsx | assistantOrderPreview | assistantOrderReview | assistantOrderApply | ai/app/order.go#ReviewOrder | ai/app/order.go#ApplyOrder |
| #369 | ai/Tools.tsx | — | assistantPolicyReview | assistantPolicyApply | ~~ai/app/tools.go#ReviewPolicy~~ | ~~ai/app/tools.go#ApplyPolicy~~ |
| #369 | ai/Proposal.tsx | — | assistantDecisionReview | assistantDecisionApply | ~~ai/app/decision.go#ReviewDecision~~ | ~~ai/app/decision.go#ApplyDecision~~ |
| #369 | ai/ControlPolicies.tsx | controlPolicyPreview | controlPolicyReview | controlPolicyApply | ai/app/controls.go#ControlPolicyReview | ai/app/controls.go#ControlPolicyApply |
| #369 | ai/Controls.tsx | controlDecisionPreview | controlDecisionReview | controlDecisionApply | ai/app/control_decision.go#ControlDecisionReview | ai/app/control_decision.go#ControlDecisionApply |
| #370 | account/Maintenance.tsx | memberPasswordPreview | memberPasswordReview | memberPasswordApply | iam/app/maintenance.go#ReviewMemberPassword | iam/app/maintenance.go#ApplyMemberPassword |

## 怎么核对每一行

基线列“重验”表示 `Sensitive` 读取 `authenticator`，提交当前密码和已绑定时的动态码。`Confirm` 核验身份并检查命令，签发与会话、主体、动作和命令绑定的短时票据。提交接口在事务中 `Consume` 匹配票据后才允许对应写入。取消走 `cancelConfirmation`。没有单独预览的入口尤其要检查错误是否拖到输入密码之后才出现。

每个分支从列出的页面和接口分别验收。四组身份为普通有权成员、安装管理员，各跑未绑定与已绑定验证器。记录保存或确认点击次数、身份请求次数、实际业务写入或派发次数、返回位置和审计。界面隐藏按钮仍要直调接口验证。目标栏采用以下共用断言，末列另记证据。

- **直接** 表示一次保存，零身份请求，零当前密码和动态码字段，成功只写一次并定位结果或返回来源。无效字段在原表单说明，双击与重试不重复写。
- **预览** 表示先看计划或检查结果，预览不派发。允许的批量新增一次提交，无身份输入。
- **确认** 表示列出对象、范围、依赖和后果。一次确认可执行，取消无业务写入，无登录密码或动态码。
- **重验** 表示仅对所列具体风险验证本人。错码、过期、撤销、已消费、改对象、改参数或换会话均拒绝。独立审批、外部凭据和归属证明按各自用途校验。
- **阻止** 表示先报告错误或依赖，不弹身份框，不写业务数据。所有分支都测会话失效、撤权、跨空间、陈旧版本、影响变化和绕过前端，服务端需按实时状态拒绝或要求重新预览。

### #366 产品、项目、配置、应用和许可

| 复核接口 | 动作和条件 | 基线 | 实际影响 | 现行交互和理由 | 分支断言 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| productReview | create | 重验 | 建产品，修订 0→1 | 直接，仅建档 | 连建三次分别定位，空名或重名拒写 | 1A 通过，见[产品证据](#产品证据) |
| productReview | rename | 重验 | 改名称和修订 | 直接，不改变安装准入 | 编号、安装与权益不变 | 1A 通过，见[产品证据](#产品证据) |
| productReview | draft | 重验 | 添加版本草稿 | 直接，尚不可安装 | 同标签冲突，未发布不能安装 | 1A 通过，见[产品证据](#产品证据) |
| productReview | schedule | 重验 | 定时发布 | 确认，未来自动生效 | 过去时间拒写，到期再查权限 | 1A 通过，见[产品证据](#产品证据) |
| productReview | cancel | 重验 | 撤销排期 | 确认，中断未来发布 | 已发布不能取消 | 1A 通过，见[产品证据](#产品证据) |
| productReview | publish | 重验 | 草稿或排期版本立即可用 | 确认，开放安装 | 预览展示指定版本，原排期不重发 | 1A 通过，见[产品证据](#产品证据) |
| productReview | disable | 重验 | 对应安装失去准入 | 确认，可能中断使用 | 列出该版本活动安装并核对失效 | 1A 通过，见[产品证据](#产品证据) |
| productReview | restore | 重验 | 版本重新发布 | 确认，恢复可用范围 | 仅停用版本可恢复 | 1A 通过，见[产品证据](#产品证据) |
| productReview | deprecate | 重验 | 版本废弃且不可恢复 | 确认，永久关闭版本准入 | 预览含安装，废弃后不能恢复 | 1A 通过，见[产品证据](#产品证据) |
| productReview | pause | 重验 | 产品下所有版本暂停准入 | 确认，影响全部安装 | 全部活动安装列入影响 | 1A 通过，见[产品证据](#产品证据) |
| productReview | resume | 重验 | 恢复产品级准入 | 确认，重新开放使用 | 仍检查版本和许可 | 1A 通过，见[产品证据](#产品证据) |
| productReview | minimum | 重验 | 设定或解除最低版本 | 确认，改变准入边界 | 按发布时间核对旧版本安装 | 1A 通过，见[产品证据](#产品证据) |
| productReview | policy，维持或收紧范围 | 重验 | 整体替换功能权益和宽限开关 | 确认，可能限制已有客户端可用功能 | 对照删改项和受影响安装，身份票据不能替代影响确认 | 1A 通过，见[产品证据](#产品证据) |
| productReview | policy，扩大权限或改变能力 | 重验 | 开放新能力、放宽准入或离线宽限 | 重验，现有安装可能直接获得新权益或绕过原许可和席位限制 | 核对新增功能、能力、允许本地执行、降低风险等级、许可条件和宽限变化，拒绝影响票据 | 1A 通过，见[产品证据](#产品证据) |
| productReview | install | 重验 | 把设备和已发布版本关联 | 确认，建立准入关系 | 不兼容、重复设备拒绝 | 1A 通过，见[产品证据](#产品证据) |
| productReview | upgrade | 重验 | 切换或恢复安装版本 | 确认，原安装状态或绑定会变 | 核对设备修订、旧新版本与失效项 | 1A 通过，见[产品证据](#产品证据) |
| productReview | uninstall | 重验 | 禁用安装并解除引用 | 确认，安装失效 | 取消保留绑定，确认只处理指定实例 | 1A 通过，见[产品证据](#产品证据) |
| projectReview | create，列表或交付、场景引导 | 直交 projectApply | 新建项目 | 直接，项目暂为空 | 分别返回项目、交付或场景来源 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | rename、edit | 直交 | 改项目名或说明 | 直接，引用未变 | 原编号和环境不变 | 5A 通过，[列表编辑](../../web/tests/project-collection.mjs)与[跨页目标](../../web/tests/project-target.mjs) |
| projectReview | environment，空 ID | 直交 | 添加空环境 | 直接，未增加执行目标 | 同项目重名拒写 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | environment，已有 ID | 直交 | 改环境名 | 直接，仅改资料 | 项目和环境任一修订过时均拒绝 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | link | 重验 | 引用资源并限定能力、入口和字段 | 确认，改变项目可选目标 | 复查资源权限、分组和能力版本 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | unlink | 重验 | 删除单条引用，关联授权受影响 | 确认，影响使用方 | 列授权，保留源资源 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | delete | 重验 | 退役项目，删除环境和引用 | 确认，影响所有关联 | 列可见场景，重查授权、引用、场景修订与生效操作 | 5A 通过，见[项目与配置证据](#项目与配置证据) |
| projectReview | unlink、delete 仍有场景使用待移除的引用 | 页面列出阻塞，服务端拒绝 | 阻塞依赖不能移除 | 阻止，先列场景 | 预览后零身份请求，直调也拒写 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| settingReview | 仅编辑草稿 | 表单本地，未单设草稿接口 | 不改变有效值 | 直接，保留草稿语义 | 无 settingApply，无继承变化 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| settingReview | 新增、覆盖或更新有效值 | 重验 | 发布新版本，未覆盖的子级继承 | 确认，立即改变生效配置 | 复查 base 和影响 stamp，固定引用不变 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| settingReview | 固定引用发布 | 重验 | 固定同范围源版本 | 确认，发布会改变取值 | 跨范围、过期源、循环均拒写 | 2A 通过，见[项目与配置证据](#项目与配置证据) |
| clientReview | register | 重验 | 登记停用的公共或机器应用 | 直接，不发密钥或授权 | 校验回调或机器，检查初态停用 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| clientReview | enable | 重验 | 开放应用使用 | 确认，准许后续授权 | 机器无密钥拒绝，未自动授予范围 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| clientReview | disable | 重验 | 清密钥，撤销授权、会话和同意记录 | 确认，中断全部接入 | 核对受影响授权，旧会话失效 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| clientReview | rotate | 重验 | 生成机器密钥，清理旧会话与同意 | 重验，可取得机器身份秘密 | 仅成功响应显示一次，旧钥无效 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| clientReview | grant | 重验 | 向应用授予成员和实例范围 | 重验，第三方可获得代操作权限 | 绑定应用、成员、实例、期限，复查委托范围 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| clientReview | revoke | 重验 | 撤销指定授权及关联会话 | 确认，收回授权 | 其他授权不变 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | 仅编辑条款 | 本地表单 | 未签发 | 直接，尚无可用许可 | 无密钥、无签发记录 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | issue，单份或批量 | 重验 | 发可激活的密钥 | 重验，暴露可兑换商业权益的秘密 | 数量、权益、产品修订绑定，明文一次 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | issue，cutover | 重验 | 以旧期限剩余量签发 | 重验，生成可激活的新密钥 | 提交重算余期，重复迁移拒绝 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | renew | 重验 | 延长期限或恢复已过期许可 | 确认，改变商业期限 | 过期续费不继承原占位 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | shorten | 重验 | 缩期，可提前到期 | 确认，可能中断现有会话 | 展示到期时间与实际占用 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | revoke | 重验 | 吊销并结束所有绑定 | 确认，收回准入 | 旧绑定无法复用 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | restore | 重验 | 吊销后恢复许可状态 | 确认，重新允许激活 | 旧绑定不自动恢复 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | ban | 重验 | 封禁并结束绑定 | 确认，全量阻断 | 核对所有受影响安装 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | unban | 重验 | 封禁转吊销 | 确认，改变后续恢复条件 | 解除后仍不能直接激活 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | archive | 重验 | 归档已过期、吊销或封禁项，结束绑定 | 确认，移出可用列表 | 活动许可不可归档 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | unarchive | 重验 | 从归档移回 | 确认，恢复可管理状态 | 保持原许可状态 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | cleanup | 重验 | 清理归档内容与权益 | 确认，无法复原 | 检查截止时间、归档状态和清理结果 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | transfer | 重验 | 结束旧绑定，转至另一安装 | 确认，实际使用者改变 | 同产品、目标设备、占用状态逐项检查 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | unbind | 重验 | 结束指定绑定并收回占位 | 确认，原安装失去授权 | 不恢复或平移旧占位 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | limits | 重验 | 调整绑定、并发数或改为不限 | 确认，可能挤出已有安装 | 列出挤出项，零上限按不限解释 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | overLimit | 阻塞，不复核 | 绑定数超过新限制 | 阻止，须先逐一解绑 | 预览列冲突，直调提交失败 | 2A 通过，见[应用与许可证据](#应用与许可证据) |
| licenseReview | repeated | 取回执，不消费 | 原请求相同，无新操作 | 直接，仅核对公开回执 | 撤权或同 ID 换参数拒绝，密钥不重显 | 2A 通过，见[应用与许可证据](#应用与许可证据) |

### #367 节点、目录、设备、SSH 和凭据

| 复核接口 | 动作和条件 | 基线 | 实际影响 | 现行交互和理由 | 分支断言 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| nodeReview | create，RegisterNode.tsx | 预览再确认，免验 | 建节点和端点，不连接设备 | 直接，资料登记 | 登记并继续只沿用类型版本，空 token，未签发身份 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeReview | update，仅名称且无依赖变化 | 重验 | 提升修订 | 直接，仅改资料 | 编号、端点和能力不变 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeReview | update，更换端点、升级类型或影响快照 | 重验 | 改变连接或能力，旧目标可能失效 | 确认，影响既有使用方 | 显示破坏性差异，升级另查类型权限 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeReview | retire，有目录引用或分组 | 阻塞 | 不能退役 | 阻止，先处理引用 | 后加引用也拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeReview | retire，无引用 | 重验 | 退役并清端点，保留历史 | 确认，详情将不可用 | 取消仍可访问，重复提交不重复退役 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | 新建空组 | 重验 | 写空成员列表 | 直接，无执行范围 | 连建后成员均为空 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | 纯改名 | 重验 | 组修订提升，不改成员 | 直接，无成员和角色变化 | 旧修订不得冒充新快照 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | 建组带成员或增加成员 | 重验 | 增加候选目标 | 确认，扩大范围 | 列新增、高风险目标，保存不等于批准 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | 移除成员 | 重验 | 新组缩小范围 | 确认，影响后续冻结 | 旧批次不改写，使用前复查修订 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | 调整场景角色 | 重验 | 成员角色映射变化 | 确认，角色指向会改变 | 核对 reassigned 列表 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeGroupReview | retired | 重验 | 退役组并清成员 | 确认，原组不可再用 | 仍带成员拒写，节点本体保留 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeApprovalReview | nodeFreeze | 普通确认 | 固定非空组和修订 | 确认，保留冻结步骤 | 冻结不执行，空组或目标漂移拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeApprovalReview | nodeValidate | 直接检查 | 仅查资格 | 预览，不授予执行权 | 高风险缺批准或批准者撤权即拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeApprovalReview | 高风险快照批准 | 重验 | 记录独立审批人 | 重验，开放高风险目标给后续操作 | 申请人自批、换快照或成员变化均拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeTableReview | 选中行全为 create | 重验 | 批量新增无端点资料 | 预览，不覆盖已有节点 | 一次提交，逐行报告，忽略未选更新行 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeTableReview | update 或混合选中 | 重验 | 覆盖既有名称并提升修订 | 确认，明确覆盖的行号 | 保留能力和端点，任一外部编号或修订漂移整批拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| nodeTableReview | skip、error、重复行或空选 | 选中无效行会被拒绝 | 不应产生导入 | 阻止，指出行与列 | 直调无部分写入 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| catalogReview | 单目标仅补属性或标签 | 普通确认 | 只写目录资料 | 直接，未覆盖已有值 | 无 token，未选字段不变 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| catalogReview | 多目标仅补字段 | 有变化即重验 | 按目标合并字段 | 预览，仅新增 | 多目标一次提交，未变项不增修订 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| catalogReview | 覆盖、清除值或移除标签 | 单项确认，多项重验 | 修改原资料 | 确认，有损差异按目标展示 | 多目标仅一项变动也要核对，字段或资源版本变化整批拒绝 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| catalogReview | 没有实际变化 | 界面禁提交，多目标后端仍按数量验票 | 跳过未变项 | 阻止，无差异不发验证请求 | 零资料写入 | 2A 通过，见[节点与目录证据](#节点与目录证据) |
| deviceReview | 设备资料登记 | 走 nodeSave | 仅创建节点 | 直接，无设备身份 | 不生成注册码 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | enroll，首次或重新签发 | 重验 | 登记公钥，产生一次性注册码 | 重验，持码及对应私钥可接入设备 | 绑定公钥、期限和人工审批选项，旧码失效 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | rotate | 重验 | 切换密钥，作废旧身份代次 | 重验，可接管设备身份 | 旧会话断开，旧公钥与注册码不能沿用 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | approve | 重验 | 人工准入激活设备 | 重验，允许真实设备取得通信身份 | 签发人自批、过期或能力变更拒绝 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | offline | 重验 | 断开会话，保留 active | 确认，连接中断 | 旧代次不可继续，允许重新接入 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | revoke | 重验 | 吊销身份并解除引用 | 确认，停止设备接入 | 在途会话失效 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | ban | 重验 | 封禁身份 | 确认，禁止重新签发 | 封禁后 enroll 拒绝 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | unban | 重验 | 封禁转吊销 | 确认，允许重新登记 | 不自动恢复会话 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| deviceReview | 连接或授权范围已变化 | 原预览失效 | 禁止旧计划继续执行 | 阻止，要求核实结果后重试 | 迟到预览和旧票据无效 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | configure，首次未信任接入 | 重验 | 存端点和获准的凭据版本 | 直接，只登记连接参数 | 未信任不得发送远端密码 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | configure，替换地址、用户或凭据 | 重验 | 旧绑定修订失效 | 确认，实际登录目标或身份会变 | 端点或节点失效须重新核验，撤销的引用拒绝 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | sshObserve | 无重验 | 连接并记录主机指纹 | 直接，观测不授信 | 未知指纹进入 pending，变化后停止认证 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | trust，首次核验 | 重验 | 信任已观测主机 | 确认，独立比对完整指纹 | 观测结果变化后拒绝原确认 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | trust，changed | 重验 | 替换已信任主机密钥 | 重验，换绑可能将认证信息发往冒名主机 | 独立核对新旧指纹，登录验证不能代替指纹核对 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| sshReview | sshProbe | 无重验 | 使用已授权版本做只读连通测试 | 直接，未修改远端配置 | 无授权、指纹不匹配或版本过期均拒绝 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | inspect 或 vaultProbe | 仅预览或本地检查 | 查引用和版本或本地验证可用性 | 预览，不暴露秘密 | 无外连，无明文回显，inspect 不能提交 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | create | 重验并输入新凭据 | 写入第一个加密版本，没有使用方 | 直接，只录入业务秘密 | 单独标明新值用途，预览和日志无明文 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | rotate | 重验并输入新凭据 | 替换秘密并激活新版本 | 重验，可能替换后续连接使用的身份 | 被改值拒绝，旧引用不得自动转版 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | attach | 重验 | 授予成员对指定目标和版本的使用权 | 重验，可借凭据访问受保护目标 | 校验成员资格、修订和引用范围 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | withdraw | 重验 | 撤回单一引用 | 确认，依赖作业可能失败 | 其他引用保持有效 | 2A 通过，见[设备和连接证据](#设备和连接证据) |
| vaultReview | pause | 重验 | 暂停凭据使用 | 确认，关联连接受阻 | 列出使用方，暂停后引用不可用 | 2A 通过，见[设备和连接证据](#设备和连接证据) |

### #368 交付、容器、服务、日志和运维

| 复核接口 | 动作和条件 | 基线 | 实际影响 | 现行交互和理由 | 分支断言 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| repoReview | 首次保存仓库集合 | 重验 | 记录来源、引用和子模块定义 | 直接，未拉取或执行 | 凭据按来源校验，无构建派发 | 3A 通过，见[交付证据](#交付证据) |
| repoReview | 向无使用方的集合追加来源 | 重验 | 不替换或移除旧来源 | 直接，仅新增定义 | 复核旧来源及服务端映射，旧修订拒写 | 3A 通过，见[交付证据](#交付证据) |
| repoReview | 删改旧来源、同别名实际地址变化或影响既有使用方 | 重验 | 整组换版，旧锁定来源可能失效 | 确认，列差异及需要重新锁定的使用方 | 重新核对来源、凭据与下游引用 | 3A 通过，见[交付证据](#交付证据) |
| repoReview | repoLock | 无重验 | 拉取并固定提交 | 直接，明确仅锁定 | 来源或凭据变化拒收结果，未启动构建 | 3A 通过，见[交付证据](#交付证据) |
| deliveryBuildReview | 新建构建定义 | 重验 | 保存主机、脚本与输出约束 | 直接，不启动构建 | 成功后任务队列不变 | 3A 通过，见[交付证据](#交付证据) |
| deliveryBuildReview | 修改定义 | 重验 | 原修订失效 | 确认，影响已固定脚本或执行图 | 列主机和脚本差异，禁止静默替换运行版本 | 3A 通过，见[交付证据](#交付证据) |
| targetReview | 新建部署目标 | 重验 | 登记服务器、服务与策略快照 | 直接，未切换任何版本 | 校验主机授权，无远端写入 | 3A 通过，见[交付证据](#交付证据) |
| targetReview | 更新已用目标 | 重验 | 旧计划指向过时修订 | 确认，改变部署落点 | 旧计划不能转向新主机 | 3A 通过，见[交付证据](#交付证据) |
| repoHookReview | 保存未启用的触发器草稿 | 本地，新建要求 enabled | 仅记录停用定义 | 直接，草稿不产生运行资格 | 不要求激活用签名，无投递 | 3A 通过，见[交付证据](#交付证据) |
| repoHookReview | hook，新建、修改或恢复启用 | 重验 | 外部推送可触发已发布版本 | 重验，允许外部事件借当前身份执行 | 绑定来源、签名凭据、规则版本，重复事件单次运行 | 3A 通过，见[交付证据](#交付证据) |
| repoHookReview | poll，新建、修改或恢复启用 | 重验 | 周期拉取变化，可能触发执行 | 重验，允许无人值守触发远端作业 | 绑定间隔和版本，撤权后不运行 | 3A 通过，见[交付证据](#交付证据) |
| repoHookReview | 停用 | 重验 | 阻止尚未开始的投递 | 确认，中止自动化 | 停用与投递并发不再新增运行 | 3A 通过，见[交付证据](#交付证据) |
| repoHookReview | repoPoll，action=poll | 无重验 | 立即轮询，变化时可能触发 | 确认，可能启动真实流程 | 匹配与不匹配各测一次，重试去重 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | save，登记或编辑盘点 | 重验 | 写盘点版本 | 直接，仅登记作业资料 | 同名拒绝，未执行旧系统脚本 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | save，已有对照 | 重验 | 清除本版比较与见证 | 确认，失去交接依据 | 重新比较前拒绝交接 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | graphSave，生成迁移草稿 | 无重验 | 存可编辑节点和公开参数 | 直接，未发布 | 不复制旧秘密、自动授权或触发源 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | compare | 重验 | 记录对照证据和阻塞项 | 直接，仅比对既有结果 | 校验输入、提交、摘要，差异阻塞交接 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | freeze_old | 重验 | 登记旧入口已停并隔离 | 确认，改变演练限制 | 核验停写证据、队列和锁，未操作外部 Jenkins | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | enable_new | 重验 | 允许验证过的图进入新阶段 | 确认，放行指定测试目标 | 原件或目标变化拒绝，不自动启用 Hook | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | freeze_new | 重验 | 立即冻结新入口 | 确认，阻止后续执行 | 不等待外部状态恢复，不重发在途操作 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | restore_old | 重验 | 允许在外部恢复旧作业 | 确认，变更写入方安排 | 从隔离或撤回状态恢复，核实排空 | 3A 通过，见[交付证据](#交付证据) |
| migrationReview | finish | 重验 | 结束隔离演练 | 确认，解除限制 | 双方停止且证据有效才能完成 | 3A 通过，见[交付证据](#交付证据) |
| deployReview | deployPreview | 无重验 | 读取基线并生成有期限的计划 | 预览，不切换版本 | 零派发，主机、原件和修订可核对 | 3A 通过，见[交付证据](#交付证据) |
| deployReview | 执行测试部署 | 重验 | 占用目标并排队传输、切换 | 确认，远端生效 | 仅 test，基线改变或二次执行拒绝 | 3A 通过，见[交付证据](#交付证据) |
| deployCheckReview | 核对不明部署 | 重验 | 未切换则封住旧槽位，已切换则核实记录 | 确认，对账可能作废未完成版本 | 工作进程未退出拒绝，不重新切换或重跑健康检查 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | releasePreview，发布或原件回滚 | 无重验 | 冻结生产基线与申请 | 预览，不部署 | 回滚校验历史原件及路径，拒绝重构替代 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | request | 重验 | 送独立审批 | 直接，仅提交申请 | 申请人本人提交，未入执行队列 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | approve | 重验 | 批准一组生产目标 | 重验，授权后续生产切换 | 不得自批，绑定申请版本、目标顺序、摘要和意见 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | reject | 重验 | 终止申请 | 确认，申请无法再执行 | 需独立审批资格和理由 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | withdraw | 重验 | 撤回待审或已批申请 | 确认，批准失效 | 限申请人，不能撤回已开始的执行 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | execute，生产发布 | 重验 | 预占全部目标并逐台切换 | 重验，生产版本可能中断服务或改变数据 | 批准失效、基线变化拒绝，失败停止后续批次 | 3A 通过，见[交付证据](#交付证据) |
| releaseReview | execute，restoreId 回滚 | 重验 | 恢复指定目标的历史原件 | 重验，替换线上版本且不能撤销数据变更 | 另查回滚权限和新审批，未选主机不改 | 3A 通过，见[交付证据](#交付证据) |
| deliveryPruneReview | deliveryVerify | 无重验 | 检查原件并记核验结果 | 预览，保留原件 | 损坏时明确提示，未删除 | 3A 通过，见[交付证据](#交付证据) |
| deliveryPruneReview | 清理受保护原件 | 服务端拒绝 | 仍有依赖 | 阻止，先说明保留原因 | 提交前新增引用仍拒绝 | 3A 通过，见[交付证据](#交付证据) |
| deliveryPruneReview | 清理可删原件 | 重验 | 删除指定项目与摘要的原件 | 确认，失去该版本恢复材料 | 取消保留，确认只删除指定项 | 3A 通过，见[交付证据](#交付证据) |
| containerReview | containerPreview | 无重验 | 读取主机和打包或恢复范围 | 预览，不停写、不启动 | 镜像、卷和平台可核对 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | request | 重验 | 生产打包或恢复送审 | 直接，仅发起审批 | 两类申请分开，测试环境不冒充生产 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | approve | 重验 | 独立批准生产操作 | 重验，授权生产停写、导出或启动 | 审批权限或主机策略变化即失效 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | reject | 重验 | 驳回申请 | 确认，终止申请 | 留意见且零派发 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | withdraw | 重验 | 撤回待审或批准状态 | 确认，批准作废 | 旧批准不得执行 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | execute，capture | 重验 | 必要时停止源容器并打包卷数据 | 重验，可导出应用数据并中断源服务 | 列卷、停写窗口和恢复安排，生产需批准 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | execute，restore 到测试目标 | 重验 | 导入包、建卷并启动容器 | 确认，实际启动远端负载 | 生产包禁止恢复到测试环境 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | execute，restore 到生产目标 | 重验 | 在生产主机恢复应用 | 重验，生产数据恢复并启动真实服务 | 核对包摘要、目标卷及独立批准 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | inspect | 重验 | 对恢复或部署做只读核对并更新记录 | 直接，未重发执行 | 旧作业仍活跃拒绝，保留现场数据 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| containerReview | abandon | 重验 | 结束跟踪，释放主机锁 | 确认，后续可再次操作该主机 | 核实旧任务已停，保留处置说明 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| serviceReview | 新增或修改手动策略，没有改变存量告警 | 重验 | 保存地址及探测规则 | 直接，无定时访问 | 目标不可越权，后台不发请求 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| serviceReview | 手动策略修改影响未闭合事件或有效静默时段 | 重验 | 升级、结束或改变静默，可能通知有权订阅者 | 确认，告警及通知状态可能变化 | 核对地址、事件编号、变更前后状态和通知范围，状态漂移不得沿用 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| serviceReview | 启用或修改定时策略 | 重验 | 按当前成员授权定时访问目标 | 确认，真实网络请求 | 核对身份、地址、周期，撤权后停止 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| serviceReview | 关闭定时策略 | 重验 | 转为手动 | 确认，中止原定时任务 | 旧任务不再派发 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| serviceReview | serviceProbe | 无重验 | 立即发起一次探测 | 直接，显式单次检查 | 仅访问已授权地址，未启用定时 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| logReview | 新建或修改未启用日志源 | 重验 | 登记来源和选择器 | 直接，不能实时读取 | 未启用时无订阅内容 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| logReview | 启用或更新采集 | 重验 | 授权查看者经采集身份读取脱敏日志 | 确认，明确可见范围与采集人 | 拒绝改目标和选择器，校验采集权限 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| logReview | notifyCollector | 随启用重验 | 同意接收设备事件站内通知 | 确认，合并展示通知去向 | 每次显式勾选，非设备来源拒绝 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| logReview | 停用 | 重验 | 现有订阅失效 | 确认，中断读取 | 旧订阅不可续用 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | opsExpand、opsPreview | 无重验 | 展开分组，save 和 run 会只读预检主机 | 预览，未派发执行作业 | 核对排除原因、主机去重和批次 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | save，无新旧定时和受影响运行 | 重验 | 仅存手动方案 | 直接，不自动执行 | 检查角色和目标修订，未入执行队列 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | save，修改仍有关联运行的手动方案 | 重验 | 旧修订可能无法继续或重试 | 确认，核对受影响的运行及目标 | 无可见权限则拒绝，保留未决记录与调度阻断 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | save，新增或更改 cron | 重验 | 定时按冻结清单执行 | 确认，启用后台读、写或固定命令 | 另查计划权限，生命周期动作禁止定时 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | save，移除原 cron | 重验 | 关闭旧计划 | 确认，中止自动化 | 校验旧目标调度权，旧计划失效 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | run，read | 重验 | 读取受限目录普通文本 | 直接，只读检查 | 校验路径、范围和脱敏限制 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | run，command | 重验 | 向目标派发允许的固定命令 | 确认，显式列出命令效果与批次 | 禁止追加参数和生产目标 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | run，write | 重验 | 替换远端受控文件 | 确认，展示路径和覆盖影响 | 预检后内容变化阻断替换 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | run，restart 或 offline | 重验 | 整机重启或关机 | 重验，可能同时中断多个服务和调度 | 核对依赖、启停开关、生产保护与实际目标 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | retry | 重验 | 重新派发明确可重试的失败项 | 确认，整机启停沿用重验以防大范围中断 | 不含未开始、成功或未知项 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | resume | 重验 | 继续未开始的目标 | 确认，整机启停沿用重验以防大范围中断 | 未核对结果先阻止，不重跑失败项 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | retire，结束已换版暂停运行的未派发项 | 新增 | 终止尚未执行的目标，后续定时重新按当前规则判断 | 确认，展示旧目标、已有结果、新计划和定时点 | 仅原执行人且新旧全部目标授权齐全，未核对或在途时禁止，不补发操作 | 3A 通过，见[容器和运维证据](#容器和运维证据) |
| opsReview | resolve | 重验 | 按证据将指定未知项记为成功或失败 | 确认，改变后续处置依据 | 只改记录，不重发命令 | 3A 通过，见[容器和运维证据](#容器和运维证据) |

### #369 动作、批次、场景、规则、通知与 AI

| 复核接口 | 动作和条件 | 基线 | 实际影响 | 现行交互和理由 | 分支断言 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| actionReview | 编辑参数、actionPreview | 无重验 | 固定节点、能力、通道和输入 | 预览，不投递 | 校验权限、许可与待核对记录 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| actionReview | normal | 普通确认 | 真实单机动作 | 确认，设备可能立即执行 | 不消费票据，非空 token 拒绝，回执与结果分开 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| actionReview | high | 重验 | 执行类型定义标为高风险的设备动作 | 重验，可能触发不可撤回的物理操作 | 按实时能力判定，绑定端点、输入和设备代次 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| actionReview | 已执行的 previewId | 原成员查回执，不再消费 | 无新动作 | 直接，只恢复结果 | 另查读取权，不重复派发 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| actionReviewCheck | executed | 重验 | 对未知结果记录已执行 | 确认，影响后续重试判断 | 限一次，不覆盖设备结果，不重发 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| actionReviewCheck | not_executed | 重验 | 记录未执行的现场判断 | 确认，错误结论可能造成重复操作 | 迟到结果变化须重看，不能自动重发 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | batchPreview、batchRetry 预检 | 无重验 | 按冻结组生成批次和排除项 | 预览，不发动作 | 所有目标均不合格就阻止提交 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | 通过项全为普通动作 | 重验 | 按批次派发 | 确认，实际控制多台设备 | 列明排除项，改批次或换目标后重新计算 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | 通过项含高风险动作 | 重验 | 批量下发高风险控制 | 重验，多个现场设备可能同时受影响 | 独立快照审批仍有效才允许，绑定顺序及排除清单 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | 重新提交可安全重试的失败项 | 重验 | 重新预检并生成新批次 | 确认，防重复下发 | 排除非 normal、不可重试和未知结果 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | 同一 previewId 再提交 | 查原批次，不再消费 | 无新派发 | 直接，恢复回执 | 核查本人、读取权与相同排除项 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | batchControl，pause | 无重验 | 当前批排空后暂停 | 直接，阻止新派发 | 已发任务继续核对 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | batchControl，continue | 普通确认 | 按原清单继续 | 确认，列下一批后恢复 | 核验原授权和批次修订，禁止增加目标 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| batchReview | batchControl，stop | 普通确认 | 停止未发任务 | 确认，余下任务不会继续 | 已发动作不撤回 | 3A 通过，见[设备动作和批次证据](#设备动作和批次证据) |
| sceneReview | template，新建或增加版本 | 重验 | 保存模板版本 | 直接，不改变已绑定实例 | 原版本可查，无动作或外发 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | bind，首次创建实例 | 重验 | 绑定环境、角色和项目引用 | 直接，尚无已发布操作 | 核对项目、授权及字段能力，未自动发布 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | bind，原修订无生效操作，仅改名称 | 重验 | 同一模板和设备的新修订 | 直接，没有已发布入口失效 | 绑定不变，原修订并发提交拒绝 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | bind，替换绑定或使发布失效 | 重验 | 旧修订操作失效 | 确认，影响已发布目标 | 列增减角色和受影响操作 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | retire | 重验 | 停用实例，清空绑定 | 确认，关联操作不可用 | 使用方和在途任务可核实 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | publish，API 或 FLOW_CALL | 重验 | 发布可调用的单台动作或流程 | 确认，对控制台或指定上游开放入口 | 固定实例修订、调用方和子操作，禁止高风险设备能力 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | publish，APP 或 RESOURCE_EVENT | 重验 | 允许外部应用或事件触发动作 | 重验，第三方或自动事件可触发物理执行 | 应用授权、事件游标和实际设备须匹配，禁止回放旧事件 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | disable | 重验 | 停止新调用和未派发项 | 确认，中断活动入口 | 已派发动作继续核对 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| sceneReview | sceneInvoke | 免验调用 | 执行已发布操作 | 确认，实际动作或子流程可能触发设备 | 强制检查调用权、绑定与幂等键 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | graphTrial | 无重验 | 校验来源、映射与规则 | 预览，无真实触发 | 错误直接显示，运行队列不变 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | publish，新建或编辑未启用规则 | 重验 | 生成未启用修订 | 直接，保存定义 | 各来源保存后 enabled 为假，无投递 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | publish，替换已启用规则 | 重验 | 新修订停用，旧投递失效 | 确认，现有自动化中断 | 展示旧修订和排队影响 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | enable，API | 重验 | 开放受权调用 | 确认，规则开始接收请求 | 核对图版本及入口，非法输入拒绝 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | enable，非 API 来源且入口仅做本地计算 | 重验 | 由启用人授权执行固定图版本的计算 | 确认，无外部步骤和下游派发 | 其他入口不可达的步骤不影响本次判断，用途变化后拒绝旧票 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | enable，CRON、UPSTREAM、FLOW_CALL、RESOURCE_EVENT、APP、WEBHOOK 可达子图、外部步骤或下游 | 重验 | 允许定时、上游或外部事件投递 | 重验，允许自动以业务身份调用外部步骤或跨图派发 | 触发前再查来源、策略、授权与版本，调用者不能自报来源降级 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | disable | 重验 | 关闭规则并使旧修订失效 | 确认，停止未来投递 | 旧排队项不能沿用 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| graphRuleReview | graphInvoke | 普通确认 | 手动调用 API 规则 | 确认，真实执行 | 限已启用规则，同键重试无重复运行 | 3A 通过，见[场景与规则证据](#场景与规则证据) |
| smtpReview | 仅填通道资料 | 表单本地，不接受新增停用通道 | 尚未建立发送路径 | 直接，草稿不生效 | 无发信、无凭据调用 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| smtpReview | 启用或更换 SMTP 配置 | 重验 | 改变外发主机和凭据，取消旧待发及待验证项 | 重验，错误路由可能向外部暴露邮件和认证信息 | 绑定主机、发件方、凭据版本，复查旧队列失效 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| smtpReview | 停用 | 重验 | 关闭发送，取消待发和验证 | 确认，阻断通知 | 旧使用者撤权后仍能停用 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | smtpTest，action=test | 无重验 | 向本人邮箱排入测试邮件 | 确认，明确收件人并外发 | 一分钟频限，未验证地址拒绝 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | emailRequest，初次或重发 | 重验 | 仅向待验证地址发送归属码 | 确认，展示接收地址，另验邮箱归属 | 频限、旧码和待验证地址变更分别测试 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | emailVerify | 独立邮箱码 | 替换已验证地址并重置订阅 | 直接，保留归属验证 | 过期或五次错误失效，新邮箱须重新订阅 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | emailPreferences，偏好 | 无重验 | 订阅或退出设备、服务告警 | 直接，仅限本人有权范围 | 无读取权、未验证或旧修订拒写 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | 仅有待验证地址，action=remove | 无独立入口 | 取消待验证申请 | 确认，旧码立即失效 | 仅本人可操作，取消弹窗时申请不变 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| emailReview | emailPreferences，action=remove | 普通确认 | 解绑并使待用验证码失效 | 确认，告警停止 | 取消保留，解绑后旧码无效 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| mailReview | confirmed | 重验 | 将未知状态记为已确认 | 确认，改变历史结论 | 无重发，非 unknown 拒绝 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| mailReview | abandoned | 重验 | 放弃未知投递核对 | 确认，终止后续处理 | 无外发，原记录保留 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| mailReview | retry | 重验 | 原编号重新排队 | 确认，可能再次送达 | 限失败且尝试少于六次的非验证邮件，地址、授权或凭据变更时取消 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantOrderReview | 编辑模型选择 | 表单本地 | 未改变生效路由 | 直接，只更新草稿 | 无外发、未改变工具权限 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantOrderReview | 新增可用外部主机 | 重验 | 后续问答可送至新服务 | 重验，脱敏上下文改变外发目的地 | 列主机和顺序，目录修订漂移拒绝 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantOrderReview | 仅调预算、排序或移除部分模型 | 重验 | 调整已获准的路由与回退 | 确认，改变后续问答路径 | 比对新旧主机，无额外发信或工具授权 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantOrderReview | 清空顺序 | 重验 | 停止使用全部外部模型 | 确认，影响全空间问答 | 无隐式默认回退 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantPolicyReview | 启用或更新 graph.save_draft | 重验 | 允许成员就指定图提交写草稿提案 | 确认，仅能提案且须独立审批 | 无 engine.edit 不得保存，不能发布或运行 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantPolicyReview | 关闭草稿工具 | 重验 | 撤销尚未执行的相关提案 | 确认，旧批准失效 | 保留已提交回执 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | assistantNominate | 无重验 | 提交候选草稿 | 直接，仅申请审批 | 目标图未改 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | approve | 重验 | 独立批准一次保存 | 确认，限未发布草稿 | 自批拒绝，绑定编译摘要、策略和修订 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | reject | 重验 | 驳回待审提案 | 确认，提案终止 | 无实际写图 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | withdraw | 重验 | 撤回待审或已批提案 | 确认，批准随之撤销 | 限本人，旧批准不可执行 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | execute | 重验 | DraftWorkspace.tsx 提交并覆盖目标草稿 | 确认，有损替换但无发布 | 限原会话和有效独立批准，过期、改图或改提案拒绝 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| assistantDecisionReview | execute，已 committed | 原所有者取回执，不消费 | 已写入 | 直接，不重复保存 | 仅一次修订增加 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlPolicyReview | 启用或变更受限工具 | 重验 | 授予成员固定目标和选项的提案资格 | 重验，开放受限执行路径，涉及运行或远端主机身份 | 绑定工具、目标、策略和成员修订，不替代原业务权限 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlPolicyReview | 停用 | 重验 | 撤回未执行提案 | 确认，取消已有批准 | 已受理作业仍由原模块管理 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | controlRequest | 普通确认 | 提交固定操作提案 | 直接，仅提交审批 | 尚无运行，不能输入自由命令 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | approve | 重验 | 独立批准受限业务操作 | 重验，为指定受限执行放行 | 自批或换工具、换参数均拒绝 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | reject | 重验 | 驳回待审提案 | 确认，申请终止 | 拒绝后无作业 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | withdraw | 重验 | 本人撤回提案 | 确认，批准失效 | 旧批准和旧版本不能提交 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | execute，run_execution_flow | 重验 | 使用默认输入运行纯计算图一次 | 确认，仅生成计算记录 | 保留原会话和独立审批，不触发下游 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | execute，inspect_servers 或 execute_command | 重验 | 用主机身份派发单机巡检或固定只读命令 | 重验，经 AI 受限工具使用真实 SSH 执行身份 | 限 uptime、kernel、disk 对应选项，核验会话、批准和连接版本 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |
| controlDecisionReview | 已 admitted 的 execute 或 controlReceipt | 原所有者取回执，无新消费 | 仅核对原业务状态 | 直接，无新运行 | 同编号只受理一次，结果未知回业务侧核对 | 3A 通过，见[通知与 AI证据](#通知与智能助手证据) |

### #370 成员密码

| 复核接口 | 动作和条件 | 基线 | 实际影响 | 现行交互和理由 | 分支断言 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| memberPasswordReview | 重置他人密码 | 重验 | 签发一次性临时密码，撤销旧会话，保留原验证器 | 重验，可接管另一成员账号 | 绑定目标、修订、临时值，拒绝跨对象、撤权、过期或已用票据 | 5A 通过，见[成员恢复](../auth-account.md)和下方复验 |

## 1A 相对基线的调用变化

以下记录代码路径，运行结果仍按动作行填报。产品页面的 create、rename、draft 直接调 productApply。后端对无受影响安装的这三种动作允许空票据，兼容旧客户端时仍验证并消费其主动提供的身份票据。其余动作依实时检查决定分支。policy 放宽权限或改变能力时要求身份重验，其余有影响的操作走普通确认。两类票据不能互换。

页面仍有一处 Sensitive，按服务端预览选择身份或影响分支，分别调用 productReview。增量表只补记新增的一次调用。IAM 将动态码核查从 Confirm 移入 issueConfirmation 的身份分支。首表仍保留原调用关系，独立表同时登记新旧核验位置。

### 产品证据

在本地合成数据库、Linux 主机和 Chromium 执行。四组身份矩阵覆盖普通保存、发布确认和准入扩展的身份输入。下列服务端专项使用独立的授权成员或安装管理员，覆盖完整事务、拒绝及回滚。实测范围逐项列出，未把一种身份的接口测试计作四组界面实测。

| 动作 | 通过的用例和观察 |
| --- | --- |
| 建档、改名、版本草稿 | [浏览器](../../web/tests/product-saves.mjs)逐组连续新建 3 个，各 1 次保存、0 次身份或复核请求、1 条新记录。共 12 次。有权读时回到新产品，仅建档时显示编号。改名与草稿同样直存。空白、同名、双击、旧修订、撤权、越空间访问及会话过期无重复或越权写入。[并发和审计](../../internal/host/product_saves_test.go)核对重复请求、旧票据、审计失败回滚和版本草稿未生效 |
| 立即发布、定时和取消 | [浏览器](../../web/tests/products.mjs)及 [TestProductScheduleRestartAndRevoke、TestProductCancellationBeforeDisable、TestProductConcurrentRevisionAndAtomicAudit](../../internal/host/products_test.go)覆盖一次确认、取消未写、到期复查授权、重启、撤权、并发只发布一次、审计失败无部分写入。[TestProductReleaseStateBlocksBeforeReview](../../internal/host/product_saves_test.go)拒绝已过期排期、取消已发布版本、重复发布及恢复已废弃版本 |
| 停用、恢复、废弃版本，暂停、恢复产品，最低版本 | [TestProductReleaseAdmissionAndIsolation](../../internal/host/products_test.go)核对变更前后的设备准入和跨产品隔离。[TestProductMinimumShowsLostAndRestoredInstallations](../../internal/host/product_saves_test.go)核对提高和撤回门槛时受影响的实例 |
| 功能策略 | [TestExpandsAccess](../../internal/modules/products/domain/policy_test.go)覆盖新增、放宽和收紧边界。[TestProductImpactDoesNotGrantFeatures](../../internal/host/product_saves_test.go)核对放宽权限时拒绝免验签发、移用普通票据或重放，删除权益确认一次。同文件的 TestProductEnrollmentSeparatesPublicationFromGrant 验证绑定动态码后发布、暂停和恢复均不消耗验证码。扩权拒绝缺码、复用、改参数和重放。[票据隔离](../../internal/host/impact_confirmation_test.go)核对同一会话内完全相同指令也不能混用两类票据 |
| 安装、升级和卸载 | [浏览器](../../web/tests/products.mjs)在 320px 下查看指定安装、取消、拒绝无票据直调。模拟再次读取的设备修订变化时撤销票据且未写入。确认一次只产生 1 次卸载写入。服务端核对安装归属、版本和设备权限 |

## 独立输入、服务端核验和增量调用

账号各分支、会话、初次改密、角色授权和安装流程另见[账号专项](../auth-account.md)。下表登记静态检查对象。`Password` 代表一个遮掩控件，`code` 代表引导码、动态码或邮箱码字段绑定，自动填充属性另计。相同记号出现多次表示多个位置。只读显示、业务秘密、首次认证、重新登录、邮箱归属和已登录会话重验需要分别归类。后端 `password` 在 IAM 中表示写新密码的处理函数，`Verify` 才是校验当前密码。

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/account/Access.tsx | Password Password one-time-code code new-password current-password bootstrap login | #370 首次安装码及新密码，登录或会话过期后重新登录。验证两种模式互斥 |
| web/src/features/account/Security.tsx | Password Password Password current-password new-password new-password password skipPasswordPrompt | #370 改本人密码，旧密码验证与新值、确认值分开。建议可跳过，强制改密不可跳过 |
| web/src/features/account/Authenticator.tsx | Password current-password one-time-code code beginAuthenticator enableAuthenticator disableAuthenticator cancelAuthenticator | #370 启停验证器会改变第二因素。开始绑定验本人，启用验新码，停用验本人和原码，取消只清待绑定 |
| web/src/features/account/Members.tsx | Password new-password addMember | #370 仅个人新成员输入临时值，首次登录强制修改 |
| web/src/features/account/Maintenance.tsx | Password | #370 重置他人密码时只读显示新临时值，操作者重验另走上表 |
| web/src/features/clients/Clients.tsx | Password | #366 只读显示新机器密钥，仅轮换成功返回 |
| web/src/features/notifications/Notifications.tsx | one-time-code code emailVerify | #369 收件邮箱归属码，不能替代登录动态码 |
| web/src/patterns/Sensitive.tsx | Password Password new-password current-password one-time-code code | #365 共用业务秘密新值、本人密码和动态码。测试取消、过期、卸载清理及禁存储 |
| internal/modules/iam/app/login.go#Login | hash | #370 登录比对，过期会话重新认证 |
| internal/modules/iam/app/login.go#ChangePassword | Verify password | #370 验证旧密码后写新值，防止会话持有者擅改密码 |
| internal/modules/iam/app/setup.go#Bootstrap | password | #370 初始安装设置密码，检查一次性安装授权 |
| internal/modules/iam/app/installation.go#InstallRoot | password | #370 安装管理员初始密码，禁止重复安装或接管已有成员 |
| internal/modules/iam/app/members.go#AddMember | password | #370 新成员临时密码，机器成员不接收密码 |
| internal/modules/iam/app/maintenance.go#ApplyMemberPassword | password | #370 处理重置临时值，提交时另消费目标绑定票据 |
| internal/modules/iam/app/service.go#password | hash | #370 新值校验后处理，仅写入密码派生值 |
| internal/modules/iam/app/service.go#Verify | hash | #370 在当前会话下核验本人密码 |
| internal/modules/iam/app/authenticator.go#BeginAuthenticator | Verify | #370 验本人后签发本会话短时绑定材料，防止另绑他人设备 |
| internal/modules/iam/app/authenticator.go#EnableAuthenticator | setFactor | #370 绑定必须持有本会话生成的验证器 |
| internal/modules/iam/app/authenticator.go#DisableAuthenticator | Verify setFactor | #370 停用会降低账号保护，须验证原有因素 |
| internal/modules/iam/app/authenticator.go#setFactor | claimFactor | #370 分开检查启用与停用，变更后旧票据失效 |
| internal/modules/iam/app/authenticator.go#matchingStep | ValidateCustom | #370 动态码时间窗校验，拒绝重复使用 |
| internal/modules/iam/app/confirmations.go#Confirm | Verify ~~claimFactor~~ | #365 验证当前密码，动态码迁至签发事务 |
| internal/modules/iam/app/confirmations.go#issueConfirmation | claimFactor | #365 1A 抽取后的核验位置，仅身份重验分支核查动态码 |

## 3A 交付、容器、服务、日志与运维增量登记

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| internal/modules/containers/app/decision.go#Apply | ConsumeImpact | #368 复查审批人、操作、目标环境与运行状态 |
| internal/modules/containers/app/decision.go#Review | Acknowledge | #368 复核撤回、驳回、测试恢复或解除占用 |
| internal/modules/delivery/app/artifacts.go#Prune | ConsumeImpact | #368 绑定本次受保护和可清理的产物及数量 |
| internal/modules/delivery/app/artifacts.go#ReviewPrune | Acknowledge | #368 核对可回收范围，不影响已发布或仍被引用的产物 |
| internal/modules/delivery/app/dispatch.go#Poll | ConsumeImpact | #368 手工轮询只消费指定触发器的轮询确认 |
| internal/modules/delivery/app/hooks.go#HookApply | ConsumeImpact | #368 停用确认不能用于轮询、恢复或更换执行授权 |
| internal/modules/delivery/app/hooks.go#HookReview | Acknowledge Acknowledge | #368 手动轮询和停用各自核对当前配置 |
| internal/modules/delivery/app/migration_change.go#ApplyMigration | ConsumeImpact | #368 交接及作废已有对照证据须匹配当前计划修订 |
| internal/modules/delivery/app/migration_change.go#ReviewMigration | Acknowledge | #368 核对迁移影响，盘点不执行远端操作 |
| internal/modules/delivery/app/plan.go#ApplyDeploy | ConsumeImpact | #368 复查测试部署方案、主机和目标状态 |
| internal/modules/delivery/app/plan.go#ReviewDeploy | Acknowledge | #368 确认本次测试部署，生产分支仍独立审批 |
| internal/modules/delivery/app/profiles.go#ApplyBuild | ConsumeImpact | #368 修改生效定义时核对当前构建主机 |
| internal/modules/delivery/app/profiles.go#ReviewBuild | Acknowledge | #368 确认构建所在主机和修订的变动 |
| internal/modules/delivery/app/reconcile.go#Reconcile | ConsumeImpact | #368 登记后不补发部署，不覆盖已知结果 |
| internal/modules/delivery/app/reconcile.go#ReviewReconcile | Acknowledge | #368 核对操作编号及未知回执的处置结论 |
| internal/modules/delivery/app/repos.go#Apply | ConsumeImpact | #368 复查仓库修订、关联锁定、启用中的触发器和来源 |
| internal/modules/delivery/app/repos.go#Review | Acknowledge | #368 显示受影响仓库及重新锁定范围 |
| internal/modules/delivery/app/targets.go#ApplyTarget | ConsumeImpact | #368 复查原主机、部署路径及使用方修订 |
| internal/modules/delivery/app/targets.go#ReviewTarget | Acknowledge | #368 修改目标时展示实际绑定变化 |
| internal/modules/logs/app/sources.go#Apply | ConsumeImpact | #368 保存采集范围并复核通知接收权 |
| internal/modules/logs/app/sources.go#Review | Acknowledge | #368 启停及改变采集目标时核对来源和投递 |
| internal/modules/ops/app/impact.go#Review | Acknowledge Confirm | #368 按冻结动作区分影响确认与整机重启、关机的身份重验 |
| internal/modules/ops/app/run.go#Apply | ConsumeImpact | #368 匹配预览版本、真实目标、运行身份及本次处置 |
| internal/modules/services/app/policy.go#Apply | ConsumeImpact | #368 复查策略、采集器版本和未闭合事件 |
| internal/modules/services/app/policy.go#Review | Acknowledge | #368 确认调度与告警状态影响 |
| web/src/features/containers/Record.tsx | containerReview | #368 只对需要确认而不重验的容器操作取票 |
| web/src/features/delivery/DeploymentDetail.tsx | Sensitive | #368 将部署回执核对移入列表和详情共用组件 |
| web/src/features/delivery/DeploymentDetail.tsx | deployCheckReview | #368 展示原操作与本次核对结果 |
| web/src/features/delivery/Hooks.tsx | repoHookReview | #368 停用和手工轮询使用各自的确认 |
| web/src/features/ops/Ops.tsx | opsReview | #368 仅影响确认使用免密码复核，整机启停核验身份 |

### 交付证据

- [配置复核](../../internal/host/delivery_confirmations_test.go)验证新建、换版、仅追加来源、引用变化、测试计划和触发器授权。[执行图创建](../../internal/host/engine_creation_test.go)核对过期重试、丢回执、并发建图、撤权、换人、切空间和兼容不带请求编号的旧版本。
- [交付控制台](../../web/tests/delivery.mjs)核对仓库、触发器、交付向导、迁移和历史流程。[定义保存](../../web/tests/delivery-saves.mjs)对照角色和动态码状态，覆盖双击、构建响应丢失、详情取消、列表核对与产物清理。只保存不执行，向导和迁移新建同一草稿只写一次。
- [生产流程](../../internal/host/production_release_test.go)核对独立批准、驳回、撤回、切换、恢复和回滚需另行授权。[端到端控制台](../../internal/host/release_console_test.go)使用本地模拟主机，不接生产网络。清理、核对及恢复保留原始编号和保护范围。

### 容器和运维证据

- [容器](../../internal/host/containers_test.go)核对独立生产审批、测试恢复、生产包隔离、结果不明和解除占用。[容器控制台](../../web/tests/containers.mjs)核对主机、卷、执行风险及取消。
- [服务](../../internal/host/services_test.go)和[日志源](../../internal/host/logs_test.go)配合[浏览器矩阵](../../web/tests/monitor-saves.mjs)，验证手动与自动分界、事件和静默、采集者版本变化及停用。手动探测保持单次。
- [运行编号格式](../../internal/modules/logs/domain/source_test.go)及[日志控制台](../../web/tests/logs.mjs)覆盖 #315 的 R06。非法值不能点击或回车提交。格式正确仍由服务端核验读取权，旧响应不能恢复错误目标。
- [运维计划与运行](../../internal/host/ops_policy_test.go)和[运维控制台](../../web/tests/ops-saves.mjs)核对计划影响、调度权限、只读预检、命令、覆写、启停、重试、继续与结果核对。停机和重启在恢复入口仍需重验。
- [结束旧暂停项](../../internal/host/ops_retire_test.go)与[窄屏控制台](../../web/tests/ops-paused.mjs)核对 #426 的换版、凭据轮换、超过百条历史、权限升级、未知结果、并发恢复及到点竞争。原有对账授权不能替代单独的 `ops.retire`。

## 2A 节点和接入回归

### 节点与目录证据

| 动作 | 通过的用例和观察 |
| --- | --- |
| 节点、空组、纯新增导入、补齐目录字段 | [成员和安装管理员](../../web/tests/node-saves.mjs)各在绑定验证器前后操作。登记和补资料无需登录密码或动态码，单次写入，返回原资源。批量新增保留选行预览。取消删除不写入，变更成员使旧票据失效，确认退役分组时保留节点。[节点事务](../../internal/host/node_saves_test.go)核对同请求重试、无端点节点、依赖变更、隐藏引用、跨空间和失效会话。 |
| 退役、分组、角色和冻结 | [节点与分组](../../web/tests/inventory.mjs)及[审批](../../internal/host/node_groups_test.go)区分创建空组、纯改名、改变成员和角色。退役先检查引用。冻结和校验不授予执行权，高风险目标由其他有权成员独立批准。[多组快照](../../internal/host/node_saves_test.go)中，同组其他节点的修订改变后，仅仍有效的快照会给后续改名增加确认步骤。[群控](../../web/tests/batches.mjs)核对冻结后变化、旧批次和重试。 |
| 导入 | [表格界面](../../web/tests/node-table.mjs)和[导入服务](../../internal/host/node_import_test.go)只按选中的写入行判定影响。100 行中新增 60、更新 25、跳过 10、错误 5，合计 85 行只落库一次。覆盖选中项变化、撤权、重复提交和冲突。 |
| 资源目录 | [目录](../../web/tests/catalog.mjs)、[范围](../../web/tests/catalog-range.mjs)及[字段判定](../../internal/host/catalog_fields_test.go)核对规范化后的净变化。新增属性或标签直存，覆盖、清空或移除先展示目标。检查混合选择、无变化、迟到的查询结果、取消及旧修订。 |

### 设备和连接证据

| 动作 | 通过的用例和观察 |
| --- | --- |
| 登记、签发、轮换与准入 | [设备管理](../../web/tests/devices.mjs)与[设备会话](../../internal/host/device_sessions_test.go)区分只登记节点和签发真实设备身份。签发、轮换和人工批准保留身份验证，校验公钥、过期、代次和审批者。离线、吊销、封禁和解除封禁核对当前状态及连接，不能用旧预览断开新会话。[异常恢复](../../web/tests/recovery.mjs)检查断网、响应丢失、会话过期和撤权。 |
| SSH 登记、观测、信任与测试 | [浏览器](../../web/tests/ssh.mjs)和[服务端](../../internal/host/ssh_test.go)使用本机回环服务。首次登记只保存参数，观测不发送登录密码。首次信任须核对完整指纹，不能夹带配置。替换已信任的密钥还要验证本人，改端点或重配也不能跳过。仅有探测授权不能执行命令。 |
| 新增凭据、轮换、授权及收回 | [凭据](../../web/tests/vault.mjs)、[版本隔离](../../internal/host/vault_test.go)核对新秘密与登录密码的区别。轮换和授权验证当前成员，暂停与撤回只确认影响。[多行输入](../../web/tests/vault-files.mjs)和[SSH 解析](../../internal/host/vault_ssh_test.go)验证合成密钥的原始字节、超限、取消、迟到读取和更换输入方式。客户端持久存储与审计不记录密钥。 |

## 2A 节点和接入增量登记

普通保存由服务端从本次写入的对象、字段差异和实际依赖判定。旧客户端若提交票据，仍须按该动作的用途、会话和当前影响消费。下表按相对基线新增的入口登记。

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| internal/modules/nodes/app/write.go#Review | Acknowledge | #367 核对端点、能力、外部引用、冻结目标或退役 |
| internal/modules/nodes/app/write.go#save | ConsumeImpact | #367 写入时比较引用、成员和仍有效的快照集合 |
| internal/modules/nodes/app/groups.go#GroupReview | Acknowledge | #367 核对成员增减、角色变化和退役 |
| internal/modules/nodes/app/groups.go#GroupSave | ConsumeImpact | #367 保留空组和纯改名直存 |
| internal/modules/nodes/app/import_apply.go#ReviewTable | Acknowledge | #367 依照用户实际选中的覆盖行确认 |
| internal/modules/nodes/app/import_apply.go#ApplyTable | ConsumeImpact | #367 按选中记录复查动作和修订 |
| internal/modules/catalog/app/profiles.go#Review | Acknowledge | #367 只覆盖、清除和移除需要一次影响确认 |
| internal/modules/catalog/app/profiles.go#Apply | ConsumeImpact | #367 混合变更逐目标复查 |
| web/src/features/devices/Devices.tsx | deviceReview | #367 中断或撤销接入单独确认，签发、轮换和准入仍核验身份 |
| internal/modules/identity/app/manage.go#Review | Acknowledge | #367 断开、撤销、封禁与解封，解封不恢复原身份 |
| internal/modules/identity/app/manage.go#Apply | ConsumeImpact | #367 绑定实际会话代次与连接影响 |
| web/src/features/ssh/Connections.tsx | sshReview | #367 #395 核对原有配置或独立比对首次指纹，主机换钥仍核验身份 |
| internal/modules/ssh/app/bindings.go#Review | Acknowledge | #367 配置替换和首次或相同指纹 |
| internal/modules/ssh/app/bindings.go#Apply | ConsumeImpact | #367 核对节点、主机、引用和配置修订 |
| web/src/features/vault/Vault.tsx | Password new-password vaultReview | #367 新凭据输入框只接收业务秘密，暂停与撤回单独确认，轮换和授权仍核验身份 |
| internal/modules/vault/app/change.go#Review | Acknowledge | #367 暂停、撤回使用引用 |
| internal/modules/vault/app/change.go#Apply | ConsumeImpact | #367 实时校验引用和使用影响 |

## 1A 增量登记

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/products/Confirmation.tsx | productReview | #366 普通影响确认，不提交身份字段 |
| web/src/patterns/Sensitive.tsx | IdentityReview ImpactReview | #365 公共组件分流，普通确认不加载验证器 |
| internal/modules/products/app/change.go#Review | Acknowledge | #366 依据当前影响签发普通确认票据 |
| internal/modules/products/app/change.go#Apply | ConsumeImpact | #366 在业务事务中校验并消费普通影响票据 |
| internal/modules/iam/app/confirmations.go#Confirm | issueConfirmation | #365 核验本人后签发身份票据 |
| internal/modules/iam/app/confirmations.go#Acknowledge | issueConfirmation | #365 签发仅限本次命令的影响票据 |
| internal/modules/iam/app/confirmations.go#Consume | consumeConfirmation | #365 只接受身份票据 |
| internal/modules/iam/app/confirmations.go#ConsumeImpact | consumeConfirmation | #365 只接受影响票据 |
| web/src/features/ops/HostCommands.tsx | Sensitive opsHostReview | #364 已声明只读的命令直接运行，其他固定命令展示一台目标、参数组和执行身份，确认影响一次 |
| internal/modules/ops/app/host.go#HostReview | Acknowledge | #364 根据服务端配置签发单机影响票据，预览不连接主机 |
| internal/modules/ops/app/host.go#HostApply | ConsumeImpact | #364 核对配置、授权及绑定，重复的同一请求返回原编号，调度前再次核对 |

## 2A 项目与配置增量登记

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/projects/ProjectReview.tsx | Sensitive projectReview | #366 项目和环境核对从 Projects.tsx 迁入，仅在实际影响需要时确认 |
| internal/modules/projects/app/change.go#Review | Acknowledge | #366 限关联、解绑和删除，核对项目事实与预览 |
| internal/modules/projects/app/change.go#Apply | ConsumeImpact | #366 同一事务复查目标、绑定、权限、版本与票据 |
| internal/modules/projects/app/setting_change.go#ReviewSetting | Acknowledge | #366 生效配置确认继承关系和固定来源 |
| internal/modules/projects/app/setting_change.go#ApplySetting | ConsumeImpact | #366 写入前再次解析当前有效值并消费票据 |
| web/src/features/delivery/RuntimeLogs.tsx | Sensitive logReview | 项目服务按部署目标指定运行名，确认一次后开启后台读取，可单独停用 |
| internal/modules/containers/app/registries.go#RegistryReview | Acknowledge | #509 预览单台测试引擎的仓库、地址和凭据引用变化 |
| internal/modules/containers/app/registries.go#RegistryApply | ConsumeImpact | #509 复核引擎和策略版本，消费一次确认 |
| web/src/features/containers/ImageTools.tsx | containerReview | #509 批量导入、导出和回收按已预览目标逐项确认，生产与测试共用服务器权限校验 |
| web/src/features/containers/RegistrySettings.tsx | Sensitive registryReview | #509 设置或移除仓库前确认目标、用途和变更 |
| internal/modules/containers/app/server.go#ServerDockerReview | Acknowledge | #509 检测已核验服务器的引擎，绑定目标和实际身份 |
| internal/modules/containers/app/server.go#ServerDockerApply | ConsumeImpact | #509 在服务器授权和核验结果未变时接入 |
| internal/modules/ssh/app/system_services.go#ServiceReview | Acknowledge | #510 核对服务器、单元和动作，并排除生产主机 |
| internal/modules/ssh/app/system_services.go#ServiceControl | ConsumeImpact | #510 核对 SSH、服务授权和单次确认票据 |
| web/src/features/ssh/UnitControl.tsx | Sensitive sshServiceReview | #510、#507 服务器与项目服务共用单个 systemd 单元的启停确认，项目入口附带来源和部署修订 |
| web/src/features/projects/VariableBatch.tsx | Sensitive variableReview | #519 批量导入、编辑与移除会影响继承值。预览新增、覆盖和恢复继承后确认一次，无需重复登录 |
| internal/modules/projects/app/variables.go#ReviewVariables | Acknowledge | #519 复查变量范围、版本、有效值和继承影响，将确认票据绑定到整批变更 |
| internal/modules/projects/app/variables.go#ApplyVariables | ConsumeImpact | #519 在写入事务中复核权限和预览，消费一次性票据，出现冲突时整批回滚 |

### 项目与配置证据

| 动作 | 通过的用例和观察 |
| --- | --- |
| 创建、改名、说明和环境 | [项目保存](../../web/tests/project-saves.mjs)以授权成员、安装管理员分别在绑定验证器前后新建项目和空环境。每次连点仅一条写请求，停留在新项目，无身份、复核请求或密码字段。取消删除后环境和修订不变，确认后列表清空。没有资源引用的活动场景会因删除失去所属环境。仅列出可读实例，提示影响并允许确认。[删除测试](../../internal/host/scenes_project_impact_test.go)中的 TestSceneProjectDeletionWithoutResourceLinks 和[发布测试](../../internal/host/scenes_flow_test.go)中的 TestSceneProjectDeletionFollowsPublishedOperations 校验新增、改绑、停用和发布后旧预览与票据失效。[项目集合](../../web/tests/project-collection.mjs)与[事务测试](../../internal/host/project_confirmation_test.go)覆盖重名选择、相同创建编号、旧会话、重复写入、撤权和审计回滚。 |
| 业务引导和关联 | [从交付返回](../../web/tests/project-target.mjs)和[场景工作区](../../web/tests/scenes.mjs)核对项目定位和旧链接。[项目引用](../../internal/host/projects_test.go)和[场景依赖](../../internal/host/scenes_action_test.go)分别核对目标与授权变化、解绑及删除。场景仍使用该引用时，即使无权查看场景也不能移除引用。依赖明细按读取范围过滤。仅有改名权限不能借保存替换引用。 |
| 草稿和发布 | [项目控制台](../../web/tests/projects.mjs)暂存和取回表单，取消发布后有效值不变。实际发布须一次影响确认。[配置服务](../../internal/host/project_settings_test.go)覆盖继承、覆盖、固定来源、循环引用和预览后修订变化，写入重查当前作用域。 |

### 应用与许可证据

| 动作 | 通过的用例和观察 |
| --- | --- |
| 控制端登记和启停 | [应用保存](../../web/tests/client-saves.mjs)以成员和安装管理员分别在绑定前后登记停用应用。每个一次保存，列表定位新应用，登记不签发密钥。启停仅确认影响。[服务端](../../internal/host/clients_changes_test.go)核对旧请求、权限、初态和提交审计。 |
| 授权、撤销和轮换 | [应用详情](../../web/tests/clients.mjs)、[动态码和范围](../../internal/host/clients_flow_test.go)与[授权会话](../../internal/host/clients_oauth_test.go)核对公共应用与机器应用的不同权限。授予范围与轮换仍需本人验证，撤销只确认实际影响。旧密钥、授权码或会话不得因重新启用恢复。 |
| 条款与签发 | [条款暂存](../../web/tests/licenses.mjs)覆盖两类账号和两种验证器状态，未签发时无密钥。[签发流程](../../web/tests/license-approvals.mjs)和[服务端](../../internal/host/license_approvals_test.go)核对产品修订在验证前后变化、旧票据、跨空间、签发和其他操作的动态码边界。[批量](../../internal/host/licenses_test.go)和[迁移](../../internal/host/license_cutover_test.go)核对整批原子性、密钥仅显示一次、重启重试和剩余期限。 |
| 有效期、状态、绑定、限额和清理 | [许可](../../web/tests/licenses.mjs)、[席位](../../web/tests/seats.mjs)和[影响确认](../../internal/host/license_approvals_test.go)核对当前占用、挤出项、换机、过期、禁用与恢复、归档和清理。超出绑定限制时阻止提交，影响变化时原票据失效。 |

## 2A 应用与许可增量登记

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/clients/Editor.tsx | clientReview | #366 应用启停、撤销只核对影响，机器密钥轮换及新增授权保留身份复核 |
| internal/modules/clients/app/change.go#Review | Acknowledge | #366 在用会话、授权码和同意记录按集合校验 |
| internal/modules/clients/app/apply.go#Apply | ConsumeImpact | #366 状态和撤销操作在写事务内核对票据 |
| web/src/features/licenses/Licenses.tsx | licenseReview | #366 续期、调限、换机和撤销等不签发新密钥的动作单独确认 |
| internal/modules/licenses/app/manage.go#Review | Acknowledge | #366 按实时产品、绑定和占位核对影响 |
| internal/modules/licenses/app/manage.go#Apply | ConsumeImpact | #366 重试仅允许查询同一请求的公开回执，不能重复取得密钥 |

## 3A 设备控制与自动化

### 设备动作和批次证据

- [单台动作](../../web/tests/actions.mjs)使用本地 HTTPS 设备，核对普通动作、只读权限、高风险验证、迟到回执和取消后的人工结论。人工登记不改变设备事实或重发动作。[宿主用例](../../internal/host/actions_test.go)还覆盖迟到证据变化、缺票、换结论和重放。
- [群控浏览器](../../web/tests/batches.mjs)检查冻结后排除、取消零请求、无密码确认、重启前后不重发和安全重试。[群控宿主](../../internal/host/batches_test.go)核对消息、版本、撤回审批、暂停继续、停止和高风险动作。确认仅绑定服务端重新生成的同一预检和排除清单。
- [批内授权读取](../../internal/host/grant_stamp_test.go)覆盖 #419。仅在同一写事务内的本次预检和首波入队，或后续独立派发循环内复用授权来源。每台均重新核对人员、对象、许可和有效期。下一轮和传输阶段重新读取。[固定语句](../../internal/platform/store/statements_test.go)在事务结束时关闭，逐次执行且不保存结果。34 台样例保留原时限和派发上限。
- [三灯练习](../../web/tests/practice.mjs)覆盖 #438。练习员在本轮登录后无需复制口令。普通调光的群控确认可取消，现场判断只记录对迟到结果的核对结论。[练习面板](../lamp-practice.md)不保存或提供登录口令。

### 场景与规则证据

- [成员与安装管理员四种组合](../../web/tests/definition-saves.mjs)真实登录，覆盖绑定与未绑定动态码。双击模板、首次实例及未启用规则分别只写一次，无验证、发布或执行。重试创建编号不能覆盖旧数据。撤权后重试拒绝。
- [改绑和固定流程](../../web/tests/scenes.mjs)覆盖不完整输入、慢网修改、两次选择的返回乱序、绑定前后设备、失效操作、停用和调用进度。[设备角色](../../web/tests/scene-roles.mjs)验证设备类型停用、失权及原版本读取。[宿主测试](../../internal/host/scenes_test.go)核对旧版复核、无票的强制确认分支、并发、审计和撤权。
- [规则组合](../../internal/host/engine_rule_impacts_test.go)验证纯计算入口、自动子图、下游订阅变化、无效来源、旧修订、撤权和审计。判定以固定入口可达的步骤和有效下游为准。后端不会把调用方自述的来源当作启用依据。[引擎控制台](../../web/tests/engine.mjs)区分保存、启停、替换、取消、试算及 API 调用。

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| internal/modules/actions/app/confirmation.go#ReviewCheck | Acknowledge | #369 核对未知结果的现场证据和结论 |
| internal/modules/actions/app/confirmation.go#CheckResult | ConsumeImpact | #369 不允许在核对期间替换结论或忽略迟到回执 |
| internal/modules/batches/app/preview.go#Review | Acknowledge | #369 可下发的目标均为普通风险时确认 |
| internal/modules/batches/app/store.go#Apply | ConsumeImpact | #369 核对实际预检、排除和重试 |
| internal/modules/scenes/app/change.go#Review | Acknowledge | #369 替换绑定、停用、发布内部操作和兼容旧版预览 |
| internal/modules/scenes/app/change.go#Apply | ConsumeImpact | #369 复查实例修订、目标与授权 |
| internal/modules/engine/app/rules.go#RuleReview | Acknowledge | #369 停用、替换、API 及纯计算启用 |
| internal/modules/engine/app/rules.go#RuleApply | ConsumeImpact | #369 绑定图版本、修订、来源与下游投递 |
| internal/modules/engine/app/retry.go#RetryReview | Acknowledge | #369 核对手动发布批次、原失败部署、目标与产物 |
| internal/modules/engine/app/retry.go#RetryDeploy | ConsumeImpact | #369 限定同一失败尝试只产生一次单机补发 |
| web/src/features/engine/RetryDeployment.tsx | Sensitive | #369 展示原机器、版本、提交和服务切换影响 |
| web/src/features/engine/RetryDeployment.tsx | graphRetryReview | #369 仅在确认时签发单机补发凭证 |
| web/src/features/batches/Composer.tsx | batchReview | #369 确认普通目标与排除项 |
| web/src/features/scenes/Editor.tsx | sceneReview | #369 确认受影响实例和操作 |
| web/src/features/engine/Rules.tsx | graphRuleReview | #369 依据只读预检确认启停及修订变化 |

### 通知与智能助手证据

- [通知宿主回归](../../internal/host/notifications_impact_test.go)核对 SMTP 启用和停用、本人测试、地址归属验证、撤销与异常回执。只有在创建或切换真实外发通道时才需要再次核实账号。邮箱验证码用来证明对地址的控制权。
- [本地收件箱](../../web/tests/mail-receipt.mjs)与[通知控制台](../../web/tests/notifications.mjs)用合成收件人核对只取消待验证申请、偏好权限、撤权后退出、同一编号失败重发及未知结果处置。登记未知结果不触发外发。
- [模型和工具宿主回归](../../internal/host/assistant_impact_test.go)核对新外发目的地、排序预算、工具授权、提案、批准与执行各自的确认类型及审计。[独立审批](../../internal/host/assistant_approval_guards_test.go)覆盖原策略配置人、提案人、审批人、目标换版、撤权、撤回和不确定回执。缺少原配置人证据的旧策略需要重新配置。
- [模型与提案保存](../../web/tests/ai-saves.mjs)覆盖普通成员及安装管理员各自开启和关闭动态码的情况。[草稿审批](../../web/tests/ai-approval.mjs)和[受限控制](../../web/tests/ai-controls.mjs)核对拒绝、撤回、替换未发布草稿、计算图及主机操作，不展开高风险工具集合。

## 3A 通知与 AI 增量登记

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| internal/modules/ai/app/control_decision.go#ControlDecisionApply | ConsumeImpact | #369 按提案、执行入口和当前授权核对决策 |
| internal/modules/ai/app/control_decision.go#ControlDecisionReview | Acknowledge | #369 核对审批影响和纯计算执行，受限派发另验 |
| internal/modules/ai/app/controls.go#ControlPolicyApply | ConsumeImpact | #369 只接受同一目标、当前策略和执行边界 |
| internal/modules/ai/app/controls.go#ControlPolicyReview | Acknowledge | #369 核对流程授权范围和停用，受限授权另验 |
| internal/modules/ai/app/decision.go#ApplyDecision | ConsumeImpact | #369 重查提案版本、审批独立性与历史回执 |
| internal/modules/ai/app/decision.go#ReviewDecision | Acknowledge | #369 核对草稿审批、撤回及获准的保存 |
| internal/modules/ai/app/order.go#ApplyOrder | ConsumeImpact | #369 复查模型清单修订及目标集合 |
| internal/modules/ai/app/order.go#ReviewOrder | Acknowledge | #369 确认现有主机排序、预算、移除及清空 |
| internal/modules/ai/app/tools.go#ApplyPolicy | ConsumeImpact | #369 配置人不得用授权变更绕过独立审批 |
| internal/modules/ai/app/tools.go#ReviewPolicy | Acknowledge | #369 只授予提交草稿提案的资格 |
| internal/modules/notifications/app/channel.go#Apply | ConsumeImpact | #369 核对当前队列、凭据引用及通道修订 |
| internal/modules/notifications/app/channel.go#Review | Acknowledge | #369 停用通道先展示受影响投递 |
| internal/modules/notifications/app/email.go#Preferences | ConsumeImpact | #369 仅本人可移除地址和停止接收 |
| internal/modules/notifications/app/email.go#RequestEmail | ConsumeImpact | #369 对指定地址申请归属码，不能代替账号身份验证 |
| internal/modules/notifications/app/email.go#ReviewEmail | Acknowledge Acknowledge Acknowledge | #369 分别核对测试发送、移除和申请验证码 |
| internal/modules/notifications/app/history.go#ApplyDecision | ConsumeImpact | #369 绑定原邮件及处置，重复确认不得再次发送 |
| internal/modules/notifications/app/history.go#ReviewDecision | Acknowledge | #369 核对接收范围、历史重发与结果登记 |
| internal/modules/notifications/app/queue.go#Test | ConsumeImpact | #369 只允许向当前已核实的本人地址投递测试 |
| web/src/features/ai/ControlPolicies.tsx | controlPolicyReview | #369 核对受限授权以外的策略变更 |
| web/src/features/ai/Controls.tsx | controlDecisionReview | #369 按本次提案实际执行范围确认 |
| web/src/features/ai/Models.tsx | assistantOrderReview | #369 旧外发目标集合内调整时确认 |
| web/src/features/notifications/Channel.tsx | smtpReview | #369 停用前核对待发及待验证项 |

## 5A 账号与独立入口复验

[成员建档](../../web/tests/member-saves.mjs)在仅有 `iam.members` 的普通成员和安装管理员各自启用动态码前后，分别添加人员和自动化账号。8 次均为一次保存、一次写入，返回原列表和筛选。只有人员带新成员临时密码，自动化账号无临时密码输入。未请求操作者密码、动态码或验证器状态。目录维护员不能重置他人密码，撤权和退出后再提交分别返回 403 和 401。

成员重置资格预检返回成功后，先暂缓页面处理这次响应。分别在操作者取消、另一会话停用目标后恢复响应，两次都没有弹出口令框、查询验证器或写入重置。停用后预检返回 403。重新启用只恢复操作入口。

[账号流程](../../web/tests/accounts.mjs)复验本人改密与会话撤销、禁用取消及一次写入。重置他人密码先按目标编号和修订预检，预检和确认都展示当前空间、姓名、账号和成员编号。等待和冲突时不显示口令框，重查通过后才生成临时值。验证后取消撤销本次票据，重新打开生成新值。提交后旧会话失效，目标必须先改密。[主机用例](../../internal/host/account_verification_test.go)覆盖身份和会话绑定、过期和消费、验证器保留、跨空间及已受保护目标。预检不发票据，调用复核时再次校验权限、参数与修订，旧修订不记为密码失败。

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/account/Maintenance.tsx | memberPasswordPreview memberPasswordApply | #370 资格预检与一次性票据消费各自独立 |
| web/src/features/account/Authenticator.tsx | authenticator | #370 本人查询验证器状态 |
| web/src/features/account/Members.tsx | updateMember | #370 启停确认与会话撤销 |
| web/src/features/account/Security.tsx | sessions revoke | #370 仅列本人会话，按会话标识撤销 |
| web/src/features/account/Workspace.tsx | switchSpace logout | #370 切换后轮换会话，退出清理访问上下文 |
| web/src/patterns/Sensitive.tsx | authenticator cancelConfirmation cancelConfirmation cancelConfirmation cancelConfirmation | #365 仅重验读取因素，取消、失败或卸载清理本次票据 |

## 服务器管理和项目执行图

项目的构建、部署和重用历史产物统一由执行图控制。旧版测试部署提交、生产申请和生产审批入口已删除。上面的 deployReview 与 releaseReview 表格仅记录历史行为。执行图运行检查实际服务器、产物、目标修订和每一步的权限，生产目标还要求执行生产部署的权限与健康检查。

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/delivery/ArtifactCleanup.tsx | Sensitive artifactCleanupReview | 本次勾选的构建原件和不可撤销影响，确认一次后提交 |
| internal/modules/delivery/app/artifact_cleanup.go#ReviewCleanup | Acknowledge | 仅对有清理权限且已过策略、无活动引用的原件生成确认票据 |
| internal/modules/delivery/app/artifact_cleanup.go#Cleanup | ConsumeImpact | 写入前逐项复核权限、原件、关联、固定状态和保留条件，整批提交后才回收文件 |
| internal/modules/delivery/app/git_networks.go#PreviewGitNetworks | Acknowledge | #504 预览本空间允许访问的 Git 内网范围与受影响仓库，不重输登录密码 |
| internal/modules/delivery/app/git_networks.go#ApplyGitNetworks | ConsumeImpact | #504 核对授权、网段与来源修订后保存 |
| internal/modules/delivery/app/git_setup.go#ObserveGit | Acknowledge | #504 仅读取 SSH 主机指纹与连接地址，确认前不授信、不发送仓库凭据 |
| internal/modules/delivery/app/settings.go#changeSource | ConsumeImpact | #504 按已核对的主机身份、地址和项目范围登记来源 |
| web/src/features/account/SpaceLifecycle.tsx | Sensitive spaceReview | #308 停止接收任务、归档或恢复空间前显示影响并重新验证身份 |
| internal/modules/iam/app/space_lifecycle.go#SpaceReview | Confirm | #308 核对管理员身份、目标空间和排空状态，受保护空间不可停用 |
| internal/modules/iam/app/space_lifecycle.go#SpaceApply | Consume | #308 限本次转换使用，过期或排空条件变化后重新检查 |
| web/src/features/ssh/MonitorPolicy.tsx | Sensitive sshMonitorReview | #509 核对采样频率、历史保留与清理影响，免输登录密码 |
| internal/modules/ssh/app/monitor_policy.go#MonitorReview | Acknowledge | #509 按当前空间预览采样策略修订与影响 |
| internal/modules/ssh/app/monitor_policy.go#MonitorApply | ConsumeImpact | #509 保存前重新验证采样管理权限和原修订 |
| web/src/features/delivery/ExternalJobEditor.tsx | Sensitive externalJobReview | #507 核对服务任务的上报周期与凭据变化，免输登录密码 |
| internal/modules/delivery/app/external_controls.go#ExternalJobReview | Acknowledge | #507 按服务与动作绑定回执任务计划 |
| internal/modules/delivery/app/external_controls.go#ExternalJobApply | ConsumeImpact | #507 校验目标修订，变更前消费一次性确认票据 |
| web/src/features/containers/imageTransferActions.ts | containerReview | #509 逐项核对选定的源和目标镜像、执行状态、审批时效与转移权限 |
| web/src/features/containers/ServerDocker.tsx | serverDockerReview | #509 在服务器详情核对 Docker 身份和接入范围 |
| web/src/features/servers/ServerEditor.tsx | Sensitive nodeReview | #505 核对端点或退役影响。登记和仅更新标签无需重复认证 |
| web/src/features/ops/Settings.tsx | Sensitive opsSettingsReview | #510 核对服务器运维权限、命令和文件目录变化 |
| internal/modules/ops/app/settings.go#SettingsReview | Acknowledge | #510 核对主机用途与目录、命令和生命周期 |
| internal/modules/ops/app/settings.go#SettingsApply | ConsumeImpact | #510 写入时重新核对授权和原修订 |

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| internal/modules/ai/app/catalog.go#ReviewCatalog | Acknowledge | #515 核对模型、上下文能力及计费显示变更 |
| internal/modules/ai/app/catalog.go#ApplyCatalog | ConsumeImpact | #515 核对模型目录修订并消费确认票据 |
| internal/modules/services/app/network_impact.go#PreviewNetworks | Acknowledge | #511 核对监测请求可访问范围和已有检查的影响 |
| internal/modules/services/app/networks.go#ApplyNetworks | ConsumeImpact | #511 重新验证权限、修订与网络变更 |
| web/src/features/ai/Catalog.tsx | Sensitive assistantCatalogReview | #515 显示模型目录变更影响 |
| web/src/features/delivery/AddressProbe.tsx | Sensitive serviceReview | #507 核对关联监控的地址和可探测范围 |
| web/src/features/delivery/ProjectServices.tsx | targetReview | #507 解绑实例前核对受影响的目标和项目 |
| web/src/features/devices/MqttSettings.tsx | Password new-password | #513 配置接入密钥，不要求重输登录密码 |

| 文件或函数 | 记号 | 用途及工单 |
| --- | --- | --- |
| web/src/features/account/InstanceBackups.tsx | Sensitive instanceBackupReview | 实例备份。安装超级管理员创建全实例副本或下载指定归档前重验身份。清单和隔离校验只读。 |
| internal/host/instance_backups.go#review | Confirm | 实例备份。核实当前空间会话的安装根身份和模块权限，签发绑定创建操作或下载编号的一次性凭据。 |
| internal/host/instance_backups.go#run | Consume | 实例备份。开始文件操作前事务内复查身份和凭据、记录审计，发出结果前再次检查会话。 |
| web/src/features/ops/ServerTerminal.tsx | cancelConfirmation cancelConfirmation | #585 修改目标、切换通道或退出页面时撤销未使用的诊断确认票据。 |
| internal/modules/ops/app/diagnostic.go#DiagnosticPreview | Acknowledge | #585 逐机展示只读命令、授权、版本及唯一通道，绑定核对清单，预览不派发。 |
| internal/modules/ops/app/diagnostic.go#DiagnosticApply | ConsumeImpact | #585 重新核对目标、授权、通道及风险后一次性消费核对凭据。清单变化拒绝整次确认，离线项不入队。 |

### 服务器模拟终端的增量核对（#585）

`opsDiagnosticPreview` 和 `opsDiagnosticApply` 仅向有权限的操作员开放已登记的只读项。诊断可能暴露系统版本、运行时间和磁盘使用情况，需核对逐机影响，免输登录密码。登记身份本身不授予命令权限。只允许预检就绪项进入派发，执行前再查权限，未知结果只能先核对。原 SSH 运维的高风险动作仍按原流程重验。

`TestHTTPSNodeDiagnostic` 系列覆盖确认失效、领取、回执与撤权。`web/tests/node-terminal.mjs` 在本地 HTTPS 和 SSH 对照环境验证单机、混合批次、部分离线和丢失响应后的回执核对。

## 更新与复验

1. 在仓库根目录运行 `python3 -B -m unittest discover -s tools -p 'test_reauth.py'`。`tools/check.sh` 中现有的全量 unittest 发现也会执行它。
2. 新复核链在首表登记一次页面、复核接口、签发和消费函数，在所属工单下为每个动作或不同效果的条件补一行。新分支沿用旧接口时仍要人工补行。写出明确的风险、交互、验证断言和结果，同步更新领域统计。完成后把“待测”替换为实测记录或证据链接。
3. 拆函数、搬页面或改为普通影响确认时，在增量表按测试报告补充新位置、记号、动作与工单，例如同一业务的 `Acknowledge` 和 `ConsumeImpact` 分别按调用者登记。已退出的位置在首表给对应的页面或 Go 函数加删除线，增量表给退出的记号加删除线。检查报告用 `+` 标出未登记的调用，用 `-` 标出已登记但实际减少的调用。移动位置时会同时列出两端。
4. 静态检查按文件与记号计数，Go 另按调用者函数区分。它能发现直接调用和常见身份控件，不能推断任意动态调用、包装组件、旧接口中新加的动作，或证明服务端策略正确。每次变更仍须检查实际网络请求、权限、写入、审批、审计和派发结果。
