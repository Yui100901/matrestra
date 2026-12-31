# 账号、授权与安装管理的再次验证清单

本页对应 #365、#370 的账号专项。核对基线为 `761679a`。下文按实际动作记录验证条件，涵盖普通保存、授权影响、独立密码框、动态码和票据。跨模块结果见[逐项核对表](verification/reauth.md)。安装和恢复步骤见[身份与会话](identity.md)，授权规则见[角色与委派](roles.md)。

登录后，**本人改密、开始配对验证器、停用验证器和重置他人密码**需要再次输入本人的登录密码。停用验证器必须同时提供动态码，重置他人密码按操作者的绑定状态要求动态码。完成配对时仅提交新验证器的首个动态码。

## 读表约定

- 接口省略 `/api/v1` 前缀，未标方法的请求均为 POST。[路由清单](../api/types.go)和 [IAM HTTP 适配](../internal/modules/iam/http/http.go)可逐条核对。页面路径省略 `/console`。
- 登录后由 HttpOnly 会话 Cookie 决定账号和空间。服务端核对会话期限、账号密码修订、人员和成员启用状态，额外的 `X-Matrestra-Space` 只能限制当前空间。写事务再查实时权限。会话无效返回 401，权限不足通常返回 403，版本或影响冲突通常返回 409。
- “一次保存”从填好表单到保存成功计数。打开编辑器、刷新列表和 GET 查询不计入写入次数。影响预览、独立审批、当前密码、动态码和给新对象设置的秘密分别记录。

## 登录、本人安全和会话

登录和初始化由控制台统一展示。首次登录提示、主动改密、验证器和会话列表共用个人安全页（`/security`）。

| 入口与动作 | 接口 | 当前交互、实际影响与理由 | 回归证据 |
| --- | --- | --- | --- |
| 初始化管理员 [Access](../web/src/features/account/Access.tsx) | GET `/setup`、`/setup` | 使用本机 `setup-code` 一次性引导码，设置新密码并明确选择初始业务权限。引导码 10 分钟有效，消费、建空间、建管理员与授权同一事务提交。只在未初始化且引导可用时开放。 | `TestOneTimeBootstrap`、`accounts.mjs` |
| 登录、过期后重新登录 | `/login`、GET `/me`、GET `/me/events` | 空间、账号、密码建立会话，当前登录接口不收验证器动态码。会话最长 12 小时。过期或撤销后返回登录页，权限变更后重新读取本人权限。登录不会为业务操作签发确认票据。 | `TestHTTPAccountSecurity`、`TestRevocationAndAudit`、`accounts.mjs` |
| 安装管理员首次建议改密 [Security](../web/src/features/account/Security.tsx) | `/me/password/skip` | 本人可跳过并进入工作台，服务端仅清除安装身份的提醒。后续登录保持已跳过。普通临时密码不能跳过。 | `TestInstallationRootBootstrap`、`TestInstallationRootCollision` |
| 首次强制改密、接受建议改密、个人安全主动改密 | `/me/password` | 均使用同一表单。本人旧密码经 `Verify` 校验，防止仅凭会话更换长期登录凭据。新密码须与旧密码不同，去掉两端空白后至少 12 字符，原值至多 256 字节。重复输入仅在浏览器校验。只发 `current`、`next`，无动态码或票据。成功后撤销本人所有空间的会话、待配对信息和待用确认票据，重新登录。 | `TestHTTPPasswordChangeRetiresPendingCredentials`、`TestRevocationAndAudit`、`accounts.mjs` |
| 查看本空间会话、撤销其他会话 | GET `/me/sessions`、`/me/sessions/revoke` | 列出当前成员未过期的会话。界面可撤销其他会话，显示登录时间及退出后果。取消不写，确认只发一次撤销 ID。服务端限制当前成员，撤销 ID 不能用于登录。 | `TestRevocationAndAudit`、`accounts.mjs` |
| 切换空间、退出 | `/me/switch`、`/logout` | 切换先查同一主体在目标空间的有效成员身份，撤销旧会话并换发沿用到期时刻的新会话。退出删除当前会话。均不要求输入身份信息。 | `TestAccountSpaces`、`TestHTTPAccountSecurity`、`accounts.mjs` |

强制改密期间 `Service.run` 只放行读取本人信息、改密和退出。绑定验证器不会改变这一限制。[登录和改密逻辑](../internal/modules/iam/app/login.go)、[会话查询与撤销](../internal/modules/iam/app/account.go)、[会话校验和密码复验](../internal/modules/iam/app/service.go)分别负责这些边界。登录限流按空间和账号计算，当前密码复验按主体跨会话共享独立计数。

## 验证器

[Authenticator](../web/src/features/account/Authenticator.tsx) 使用独立密码框和动态码框。[服务端](../internal/modules/iam/app/authenticator.go)按主体保存已启用验证器，按会话保存待配对信息。GET `/me/authenticator` 仅返回是否启用。

| 动作 | 接口 | 当前交互、实际影响与理由 | 回归证据 |
| --- | --- | --- | --- |
| 获取配对密钥 | `/me/authenticator/begin` | 校验当前密码，防止他人用遗留会话绑定自己的验证器。已有验证器时拒绝覆盖。配对密钥仅本次显示，限原会话且最长 5 分钟。 | `TestAuthenticatorBindingAndReplay`、`vault.mjs` |
| 取消配对 | `/me/authenticator/cancel` | 未获取密钥时直接关闭。已获取时删除本会话待配对记录，原密钥不能再完成绑定。 | `TestAuthenticatorBindingAndReplay`、`vault.mjs` |
| 确认绑定 | `/me/authenticator/enable` | 提交新密钥生成的 6 位动态码，确认持有验证器。绑定时消费时间步，后续复核须用未消费的动态码。 | `TestHTTPMemberRecoveryTicket`、`TestAuthenticatorClock` |
| 停用验证器 | `/me/authenticator/disable` | 后续敏感操作将失去动态码保护，因此校验当前密码和已绑定验证器的有效动态码。启用及停用成功均清除同一主体所有空间的待配对信息和待用身份确认票据。 | `TestAuthenticatorBindingAndReplay` |

动态码按 30 秒时间步校验，仅接受当前或前一时间步，必须晚于该主体已用时间步。失败限流独立于密码复验。独立验证器接口不签发业务操作票据。

## 成员和空间

成员管理（`/members`）和空间管理（`/spaces`）的修改均以当前会话鉴权。重置他人密码、暂停空间写入、归档和恢复都要再次验证身份。

| 入口与动作 | 接口 | 当前交互、实际影响与理由 | 回归证据 |
| --- | --- | --- | --- |
| [成员管理](../web/src/features/account/Members.tsx)新增人员，登记应用、设备或自动化账号 | GET `/iam/members`、`/iam/members` | `iam.members`，一次添加写入一次，返回成员列表。人员的 `initialPassword` 是新成员的初始密码，新成员首次登录必须修改。非人员不收密码。均不自动授予业务权限。 | `TestAccountSpaces`、`accounts.mjs` |
| 修改成员显示名 | `/iam/members/rename` | `iam.members`，一次保存，比较本空间成员修订及旧名称，保留账号、身份修订及会话。安装身份不可改名。 | `TestMemberRecoveryAndNames`、`TestMemberRecoveryBoundaries` |
| 禁用、禁用自己、重新启用 | `/iam/members/status` | `iam.members`，核对成员和空间后确认一次。按成员修订更新，限制安装账号并保护最后一位长期管理员。禁用会撤销本空间该成员会话，重新启用不能恢复旧会话。 | `TestRevocationAndAudit`、`TestR5LastAdministrator`、`accounts.mjs` |
| [重置他人密码](../web/src/features/account/Maintenance.tsx) | `/iam/members/password/preview`、`review`、`apply` | 操作者可以替他人取得登录能力，保留当前密码、已绑定时的动态码及针对本次命令的一次性票据。确认后该成员旧会话失效，原验证器保留。 | `TestHTTPMemberRecoveryTicket`、`TestMemberRecoveryRechecksPasswordAndAdministrator`、`accounts.mjs` |
| [空间管理](../web/src/features/account/Spaces.tsx)创建空间 | `/spaces` | `platform.spaces`，一次保存写入一次，留在原空间的空间管理页。普通创建者获得新空间的内置空间管理权，已安装的 root 同步到新空间。后续风险复查须计入初始授权。 | `TestAccountSpaces`、`TestInstallationRootExistingSpacesAndProtection`、`accounts.mjs` |
| 查看空间详情与成员 | `/spaces/detail` | `platform.spaces`，只接受本人启用的成员身份所在空间。查看目录还需要两侧的 `iam.members`，非当前空间另查目标内置管理员资格。无目录权限时不返回成员和数量。保持会话、空间与操作身份不变。 | `TestSpaceDetailDoesNotSwitchSession`、`TestSpaceDetailBothDirectories`、`member-spaces.mjs` |
| 修改空间显示名 | `/spaces/rename` | `platform.spaces`，比较旧名称，仅更改显示名。操作其他空间还需目标空间启用成员身份和有效内置空间管理员或安装管理员资格。 | `TestMemberRecoveryAndNames`、`TestMemberRecoveryBoundaries` |
| [暂停写入、归档和恢复](space-lifecycle.md) | `/spaces/lifecycle` 及其 `preview`、`review`、`apply` | 当前空间的 `platform.spaces` 与目标空间的内置管理资格均须有效。每个动作都要预览并单独验证身份。 | `TestSpaceLifecycle*`、`space-lifecycle.mjs` |

### 重置他人密码的签发、取消和消费

这是 #370 中使用通用 `Sensitive` 和 `s.Confirm` 的唯一动作。详见[确认交互](../web/src/patterns/Sensitive.tsx)、[成员维护](../internal/modules/iam/app/maintenance.go)和[确认票据](../internal/modules/iam/app/confirmations.go)。

1. 成员详情按目录中的 `canResetPassword` 提示资格。需 `iam.members` 且持有完整范围的有效内置空间管理员或安装管理员绑定。只可处理本空间启用的单一空间人员，排除本人、安装账号、管理员、具有身份管理或平台管理职责者、委派人及受保护的审批、复核、配置和交接职责，包含尚未开始的受保护绑定。
2. 打开弹窗先请求 `preview`，只传目标成员编号与修订。通过时只返回 `ok`，不签发票据。等待、拒绝和修订冲突期间不显示密码框、不查询动态码状态，可取消或重新核对。通过后浏览器为本次操作生成只读临时密码，持续显示空间名称、标识、成员姓名、账号和成员编号。操作者再提供自己的当前登录密码和已绑定的动态码。
   `review` 收到 `change` 和 `proof` 后先独立核对临时密码格式、目标、修订与资格，再执行 `Verify`。事务内重查权限、动态码和实际目标。预检结果不能代替任何检查，检查后发生的撤权仍会阻止操作。
3. 票据最长两分钟且不超过会话到期时间。服务端绑定会话、主体、空间、授权修订、动作 `members.password.reset`、目标成员编号和修订、目标主体和密码修订、完整临时密码。取消已验证操作调用 `/me/confirmations/cancel`，只能取消本会话的票据。
4. `apply` 仅收同一 `change` 和 `token`。计算临时密码派生值前及写事务内均重查资格，再由 `Consume` 复核并消费票据。消费、重置、递增修订、撤销会话、管理员保护和审计同一事务提交。失败时不留下部分写入。该临时密码 24 小时内只能登录一次，区别于新增人员时设置的初始密码。
5. `TestHTTPMemberRecoveryPreview`、`TestMemberRecoveryChecksTargetBeforeProof` 和 `accounts.mjs` 验证预检无票据、旧修订不误计口令失败、目标受保护时拒绝及预检重试。`TestMemberRecoveryAndNames` 覆盖替换临时密码、并发登录、强制轮换和审计脱敏。`TestMemberRecoveryBoundaries` 和 `TestMemberRecoveryProtectsControlDuties` 补充跨空间、受保护人员及 24 小时到期。`TestSensitiveConfirmationFences` 覆盖动作替换、事务回滚和并发消费。

## 角色、授权与委派

在「我的权限」和权限模拟结果中，同一模块的空间权限与资源授权放在同一组。先读摘要中的权限数和对象数，展开查看具体动作、授权来源和到期时间。搜索设备名、中文动作、权限键或授权编号会展开匹配项。对象名称仍按读取权限显示。

授权明细和委派记录在宽屏默认每页 20 条，宽度不超过 700 像素时默认每页 5 条。可切换 5、10 或 20 条，翻页会回到记录区。返回清单时保留筛选条件、页码和每页条数。委派记录还支持在同一标签页刷新时恢复这些条件。

[控制台](../web/src/features/authorization/shared.tsx)的 `/iam/changes/preview` 接受一种变更及当前空间修订。[服务端](../internal/modules/iam/app/changes.go)在保存点执行同一写入校验后回滚，返回两分钟的影响签名。提交时重算会话版本、空间、原命令、到期时间和完整影响，包含受影响的审批。取消只丢弃页面预览。成功写入后空间修订递增，旧签名无法重放。此签名没有校验登录密码或动态码，也不能充当重置密码票据。

| 页面和动作 | 提交接口及兼容路径 | 当前校验与实际影响 | 回归证据 |
| --- | --- | --- | --- |
| `/roles` 新建、复制，`/grant-groups` 内创建资源角色 | `/iam/changes/apply`。单项 `/iam/roles`、`/iam/roles/copy` | `iam.roles`，检查权限依赖、启用状态和委派上限，复制还查来源修订。只创建定义，不复制成员或绑定。无影响的定义单击保存，客户端先取影响签名。涉及已有授权或待复核审批时须确认。 | `TestR1RoleVersions`、`TestChangePreviewFencesAndReplay`、`authorization.mjs`、`grant-groups.mjs` |
| `/roles` 改名、增减权限、启停、归档 | `/iam/changes/apply`。单项 `/iam/roles/update` | 校验角色修订，内置角色只读。存在有效或未来绑定时还查 `iam.bindings`、绑定范围和期限，禁止借修改给自己扩权。归档不可逆，扩权或重新启用会影响已有成员。 | `TestR3SeparateDelegation`、`TestR6LiveBindingsAndReceipts`、`TestChangePreviewIncludesOpenReviews` |
| `/grants` 分配角色、撤回绑定 | `/iam/changes/apply`。单项 `/iam/bindings`、`/iam/bindings/revoke` | `iam.bindings`，分配时查成员、角色版本、完整范围、时段及委派上限。授予内置管理员会同步委派上限。撤回按绑定修订处理，其他授权来源可继续有效。 | `TestHTTPGrantPreviewRechecksAuthority`、`TestChangePreviewRoleGrantAndWithdrawal`、`TestRoleSpaceIsolation`、`authorization.mjs` |
| `/grant-groups` 创建组、调整成员或范围 | `/iam/groups`、`/iam/groups/update` 携带 `confirmation`，亦支持 `/iam/changes/apply` | `iam.bindings`，只接受可解析的具体资源范围。增员或替换范围要复核操作者和组创建者资格。纯移除与扩权分开处理。 | `TestConfirmedGroupEndpoints`、`TestGroupPreviewChangesOnlyReviewedRecipients`、`grant-groups.mjs` |
| `/delegation` 分配、撤回委派上限 | `/iam/delegation`、`/iam/delegation/revoke` | 页面核对一次。服务端检查 `iam.delegation`，分配时核对自身上限、目标人员、业务权限、范围和期限。撤回时核对签发人或相应上限及记录修订。上限只决定能否再授权，撤回不直接收回已有绑定。 | `TestR3SeparateDelegation`、`TestDelegationWindowAndDependencies`、`TestManualLimitVersionAndSelfDenial`、`grant-groups.mjs` |
| 本人权限、授权目录、权限试算 | GET `/me/capabilities`、GET `/iam/authorization`、`/iam/authorization/view`、`/iam/effective-permissions/preview` | 完整目录要求 `iam.roles`。授权记录、委派上限和试算分别支持 `iam.grants_read`、`iam.limits_read`、`iam.effective_read`。他人试算需成员目录及试算或绑定管理权限。仅返回获准的资源，试算不产生执行凭据。 | `TestPermissionPreviewUsesExecutionScope`、`TestCapabilitiesPolicyAndIndependence`、`authorization-read.mjs`、`authorization-validity.mjs` |

**角色定义和实际授权分开。** 勾选高风险权限时的“确认加入”只改草稿。新建空角色、复制和改名均不授予权限。对已有成员扩权、批量变更和委派，在页面核对成员、权限、范围和期限后确认。服务端按当前授权上限逐项判断，不能给自己授予权限或绑定安装超级管理员。授予内置管理员只允许已完成改密的人员，每一项随附上限也要在操作者的完整可委派范围和期限内。

[角色](../internal/modules/iam/app/roles.go)、[绑定](../internal/modules/iam/app/bindings.go)和[委派](../internal/modules/iam/app/limits.go)保留单项接口，[授权组](../internal/modules/iam/app/groups.go)的 `confirmation` 可省略。单项接口不依赖控制台签名来证明权限。它们沿用有效会话和上述业务授权检查，不额外请求密码或动态码。这保留了既有委派协议。应保护管理员会话并按最小范围设置上限，及时撤销不再使用的会话。

## 安装和模块管理

| 动作 | 入口、校验和影响 | 回归证据 |
| --- | --- | --- |
| 首次安装、已有实例补装 root | 本机 `serve` 首次初始化或停服执行 `install-root`。注入或生成的是安装账号初始密码。只允许安装一次，同名冲突整次回滚。安装身份覆盖各空间，专属角色随已安装权限目录更新，不可复制、转授或撤回。 | `TestInstallationRootBootstrap`、`TestInstallationRootCollision`、`TestInstallationRootCatalogEvolution` |
| 升级后追加委派上限 | 本机停服执行 `adopt-permission`，核对具体业务权限版本及长期有效的内置空间管理员席位。只追加委派上限，不增加执行权。无 HTTP 入口。 | `TestR7NoImplicitUpgrade` |
| `/modules` 预检启用、停用 | GET `/modules`、`/modules/{id}/preview`、`/modules/apply`。`platform.modules`，影响整个安装实例。依赖、状态或待处理工作阻塞时不给计划令牌。可执行时一次确认，按一分钟计划令牌复查身份、权限和影响后执行，可进入排空。无密码或动态码。 | `TestPlanFence`、`TestHTTPAccountSecurity`、`TestHTTPModuleSessionEvents`、`accounts.mjs` |

## 容易误计的业务输入

- [凭据管理](../web/src/features/vault/Vault.tsx)的“新凭据内容”交给目标业务。它与同一弹窗的“当前登录密码”用途不同。
- [告警通知](../web/src/features/notifications/Notifications.tsx)的 8 位邮箱验证码通过 `/notifications/email/verify-confirm` 验证收件地址。申请发送时由 `verify-review`、`verify-request` 核对目标并确认投递。邮箱归属码只能验证对应收件地址，不使用登录密码或验证器动态码。
- [应用管理](../web/src/features/clients/Clients.tsx)的“新机器密钥”只读展示 `/clients/apply` 返回的业务秘密。它不要求操作者在该框输入自己的登录密码。

## 复验方法

从仓库根目录运行以下命令可复验账号、安装、授权和独立密码框。浏览器用例需要本机 Chromium 和临时主机。`accounts.mjs` 只记录请求路径及字段名，检查新增成员和空间各一次提交、无验证器查询、返回原页面，改密本地校验失败零请求，撤销其他会话、禁用成员和重置密码可取消，确认后各写一次。

[账号专项测试](../internal/host/account_verification_test.go)使用临时库和可控时钟。`TestHTTPMemberRecoveryTicket` 让管理员与成员分别绑定验证器，核对跨会话、跨对象、过期、取消和消费，再用成员原验证器确认重置后仍能正常验证。`TestHTTPGrantPreviewRechecksAuthority` 分别撤回委派上限、令授权人的管理权限先于预览到期，检查预览提交和直接接口都不能写入。

```sh
go test -count=1 ./internal/modules/iam/app ./internal/host -run '^Test(AccountSpaces|AccountViewKey|Authenticator|AuthorizationAudit|AuthorizationView|CapabilitiesPolicy|ChangePreview|ConfirmedGroup|DelegationWindow|EffectiveView|GroupPreview|HTTPAccount|HTTPGrantPreview|HTTPMemberRecovery|HTTPModuleSession|HTTPPasswordChange|IdentityTransport|InstallationRoot|LimitAndResume|ManualLimit|MemberPreviewPassword|MemberRecovery|ObjectOnlyPreviewOmitsSpaceValidity|OneTimeBootstrap|PermissionPreview|PlanFence|R[1-7]|Reauthentication|RealModuleAuthorization|RestorePendingAuthority|RevocationAndAudit|RoleSpaceIsolation|SensitiveConfirmation|SeparateAuthorization|SpaceDetail|SpacePermissionValidity|UnassignedRole)'
cd web
npm ci --no-audit --no-fund
npm run build
npm run build:inventory
npm run build:complete
npm run build:resources
node tests/accounts.mjs
node tests/member-spaces.mjs
node tests/installation-root.mjs
node tests/authorization-read.mjs
node tests/authorization-validity.mjs
node tests/authorization.mjs
node tests/grant-groups.mjs
node tests/vault.mjs
```
