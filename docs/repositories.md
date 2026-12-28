# 项目仓库与提交锁定

使用 Go 标签 `delivery` 和 `npm run build:delivery`，或在完整装配中仅启用 catalog、nodes、vault、ssh、projects、engine、delivery。主机上须有 Git。开启大文件下载时还需要 Git LFS。项目仓库不需要提交状态写权限。

## 配置可信来源

在「项目管理 → 选择项目 → 仓库」中，具有 `platform.modules` 和当前项目仓库维护权限的管理员可以直接点击「添加 Git 仓库」。

1. 粘贴 HTTPS 克隆地址，例如 `https://git.example.test/team/frontend.git`，或按照下节登记 SSH。核对自动生成的来源别名。公开仓库的用户名留空，私有 HTTPS 仓库只填用户名，令牌保存在凭据库。使用 Gitea 推送时还需填写真实仓库数字 ID，手工检出和轮询可省略。
2. 默认仅当前项目可选用，HTTPS 可在首次登记时改为空间共享。点击「保存并选用」把来源加入项目草稿。为私有仓库绑定本人可用的凭据版本，点击「测试连接」查询默认分支、筛选分支或标签。选用引用后核对检出目录，再点击「保存仓库」。
3. 点击「锁定提交」实际读取 Git。后续在「项目执行链」的构建步骤中选用该锁定版本。

展开「可选的 Git 来源」可编辑 HTTPS 用户名、数字 ID 或停用来源。停用会阻止相关项目继续检出。别名在空间内唯一，始终绑定 URL 和项目范围。安装时预置的来源在控制台只读。

## 登记 SSH Git

1. 使用 `git@git.example.test:team/frontend.git` 或 `ssh://git@git.example.test:2222/team/frontend.git` 等地址。前一种使用相对仓库路径，后一种使用绝对路径，缺省账号为 git。请核对仓库给出的克隆地址。仅使用只读 Git 账号，禁止 root、administrator、密码、令牌、查询参数、自定义命令和路径跳转。SSH 来源仅当前项目可用。
2. 点击「读取 SSH 指纹」。平台在认证前结束握手。用可信渠道与仓库管理员核对 IP、主机密钥算法和 SHA-256 指纹，勾选确认后在两分钟内保存。观察结果仅对当前会话、项目、地址、别名及相关修订有效。指纹、IP 或 URL 变化时先向管理员确认，再使用新来源别名和新授权。
3. 在凭据库上传专用只读私钥文件。请选择无需交互口令的 OpenSSH 或 PEM 私钥，用途为 `delivery`。给实际使用者分配类型 `job`、目标 `git.frontend` 的引用，按来源别名替换 frontend。回到项目草稿刷新并选择本人引用。连接测试和正式检出均会重新检查本人授权、凭据版本与主机身份。
4. 连接失败时核对 SSH 端口、仓库路径、网络范围和 DNS。认证失败时核对公钥是否已经添加到目标仓库，以及当前成员的引用是否仍生效。Git 子进程仅接收一次性的本机数据通道，私钥由进程内 SSH 客户端使用，不写入仓库、参数、环境或临时文件。远端仅请求指定仓库的 `git-upload-pack`，不启用转发、交互式终端或代理。SSH 检出保留 LFS 指针，需要展开大文件时请登记 HTTPS 来源。

## Git SSH 内网放行

内网默认阻断。具有 `platform.modules` 权限的管理员可在「模块管理 → 项目交付」或项目仓库中打开「Git SSH 内网放行」。输入单个私网 IP 或边界对齐的 CIDR，例如 `10.23.4.5`、`192.168.8.0/24`、`fd12:3456::/64`。每行一项，最多 128 项，仅限 RFC 1918 或 IPv6 ULA。禁止重叠、回环、链路本地和元数据地址。

预览会列出新增、撤销、与预设重叠的范围，以及当前账号可维护的受影响来源。确认保存后立即生效并记入审计。清空可移除本空间所有手工放行项。安装可选预设 `MATRESTRA_GIT_SSH_CIDRS` 由逗号分隔，适用相同私网地址规则，仅修改预设需要重启。SSH Git 范围与服务监控、服务器管理和 HTTPS 独立。预览不发起网络连接。实际连接前会一次性校验所有 DNS 结果，再连接已经核验的 IP。出现未获准地址或原地址消失会中止连接。

## 可选的安装预置

管理进程在启动时读取 `MATRESTRA_GIT_SOURCES`。仅修改此变量需要重启。示例使用保留域名和示例标识。

```json
{
  "frontend": {
    "url": "https://git.example.test/team/frontend.git",
    "repository": "team/frontend",
    "id": 101,
    "space": "SPACE_ID",
    "username": "build-reader"
  },
  "tools": {
    "url": "https://git.example.test/team/tools.git",
    "repository": "team/tools",
    "id": 102,
    "space": "SPACE_ID"
  }
}
```

- 来源别名使用小写英文字母开头的字母、数字和下划线。指定空间 ID 可限定可见范围。留空表示对所有空间登记为候选。管理员应使用只读仓库，核对 Gitea 上的仓库数字 ID 和完整名称。隔离验证也支持管理员预先登记的绝对 `file:///` 仓库。不要把任意用户可改写的位置登记为受信来源。
- 安装预设只允许 HTTPS 和已登记的本地文件地址，不含用户信息、查询或片段。SSH 请在项目中核验主机。禁用自动重定向和交互提示。私有 HTTPS 仓库设置用户名，凭据在库中选择用途 `delivery`、引用类型 `job`、目标 `git.frontend`（按来源别名替换），分配给实际使用者。仓库配置仅填凭据标识及版本。HTTPS 认证在受控子进程内传递，不放入 URL 或参数。
- 读取要求 `projects.read` 和 `delivery.read`，登记要求 `delivery.sources`，锁定和使用检出版本要求 `delivery.checkout`。均按项目工作区坐标检查。私有仓库还需要 `vault.use` 和本人有效引用。凭据版本、项目修订、授权或管理员登记的地址变化时旧上下文不再放行。
- 运行 Git 的系统用户只需访问专用暂存目录和受信源。源码归档随业务库保存，数据目录及其备份应与代码库采取同等级别的访问控制。暂存目录会在本次检出返回时释放。

## 操作与接口

向 `/api/v1/delivery/settings` 发送 POST 请求，传入 `{"projectId":"PROJECT_ID"}` 读取项目和空间共享来源，传入 `{}` 只读空间共享来源。向 `/api/v1/delivery/settings/apply` 提交修订和一项变更，例如 `{"revision":0,"source":{"projectId":"PROJECT_ID","name":"frontend","url":"https://git.example.test/team/frontend.git"}}`。修订冲突时请先刷新，避免覆盖其他管理员的修改。预置的本地文件地址只能通过安装环境设置。

SSH 先向 `/api/v1/delivery/settings/git/observe` 提交 `projectId`、`name`、`url` 和 `revision`。核验后把返回的 `address`、`algorithm`、`fingerprint` 及 `ticket.token`（填入 `observation`）随 `source` 提交。通过 GET `/api/v1/delivery/settings/git/networks` 读取本空间放行范围，通过 POST 同一路径下的 `/preview`、`/apply` 预览和确认变更。

向 `/api/v1/delivery/repositories/connect` 提交 `projectId`、`origin`，私库附 `credentialId` 和 `version`。本次仅查询远端引用，支持 `query`、`refType` 和按 50 递增的 `offset`。需要当前项目的仓库登记与检出权限。

在项目交付选择项目，进入项目仓库。每个仓库指定稳定别名、分支、Tag 或完整提交，检出目录不能重叠。已登记子模块必须逐个指定相对目录和来源，核对 Git 树中的提交与 `.gitmodules` 地址一致后才检出。只允许一层无独立凭据的已批准子模块。含未授权子模块、符号链接、越界路径或自定义 LFS 配置的树会被拒绝。

可按需[试算归档容量与文件数](delivery-capacity.md)。点击「保存仓库」只登记来源，不拉取代码或启动构建。首次登记、仅新增且当前修订没有锁定记录或启用中的触发入口时直接保存。替换、移除、同名来源的服务端登记变化或已有依赖时，核对新旧定义、失效记录总数、最近 50 个相关锁定编号及要重新绑定的入口，确认一次即可，取消会保留表单。上述操作均无需再次验证身份。

另行点击「锁定提交」。平台拉取精确引用并解析到提交，展开已选的 LFS 内容时核对长度与 SHA-256。文件数和字节数按实际锁定结果统计。请为 Git 检出、临时文件和归档预留空间。归档保存相对路径、可执行位和文件内容，不包含 Git 元数据目录。页面显示每个别名和子模块的完整提交、凭据版本、检出目录、版本标识和归档摘要。分支或 Tag 移动不会覆盖旧内容。重新登记时旧来源修订失效。

管理接口均为 POST。通过 `/api/v1/delivery/repositories` 按项目 ID 查询配置、可用来源和最近 50 条锁定记录。编辑时用 `/preview` 查看当前影响。首次登记或无需确认的新增用 `/apply` 直接提交 `set`。需确认的变更先用 `/review` 提交相同的 `set`，再将返回的 `token` 一并交给 `/apply`。版本或影响已变化时重新读取。用 `/lock` 提交项目 ID 与仓库配置修订生成新锁定版本。凭据、外部 Git 输出和源码不会出现在这些响应中。

## 验证

`go test -tags delivery ./internal/platform/egress ./internal/modules/delivery/gitstore ./internal/host -run 'TestPinnedDestination|TestSSHGit|TestDeliverySSHGit|TestDeliveryGitNetworkReview'` 覆盖 IP 限制、主机身份变化、凭据与项目隔离。构建交付前端后在 web 目录运行 `node tests/git-ssh.mjs`。该测试使用独立的 `delivery,gitsshfixture` 测试二进制，仅连接本地临时 SSH 仓库。正式部署使用普通交付或完整装配。

`go test ./internal/modules/delivery/gitstore ./internal/host -run 'TestLockedTrees|TestLocalLFS|TestSourceBoundary|TestDeliveryRepositoryLocks'` 使用临时 Git 仓库验证分支移动、带注释的 Tag、SHA、子模块拒绝与允许、LFS 内容核验、配置漂移及撤权。没有 git-lfs 时单列跳过对应测试。构建前端后执行 `node tests/delivery.mjs`，在独立和完整装配中复验双仓库与只读账号，退出时回收临时库和源码。
