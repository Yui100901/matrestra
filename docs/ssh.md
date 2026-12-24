# 服务器 SSH 接入

## 最小安装

从仓库根目录运行 `CGO_ENABLED=0 go build -trimpath -tags ssh -o out/matrestra ./cmd/matrestra`。在 `web` 运行 `npm ci` 和 `npm run build:ssh`，启动时指定 `--web-dir web/dist-ssh`。按[身份与会话](identity.md)初始化，启用 `catalog`、`nodes`、`vault`、`ssh`。无需安装项目、设备代理、授权中心、编排或运维模块。升级时按[角色说明](roles.md)复核委派上限。

在 `/console/nodes` 登记服务器，端点协议选 SSH，填写地址和端口。保存并打开节点详情。复制端点标识给[凭据管理员](vault.md)，使用连接用途、连接类别，目标填这个标识。每位操作人都需要本人当前成员修订的有效引用。使用专用低权限账号、限定来源和主机侧权限，管理界面通过 HTTPS 访问，禁止记录接口请求体。

| 操作 | 需要的授权 |
| --- | --- |
| 节点详情查看 SSH 接入与核验历史 | 目标的 `nodes.read`、`ssh.read` |
| 配置登录用户、密码或未加密私钥的引用 | 另需 `ssh.manage`、`vault.use` 和本人引用，重新认证 |
| 不提交登录凭据，仅观测主机身份 | 另需 `ssh.observe` |
| 人工核对并固定算法与 SHA-256 指纹 | 另需 `ssh.trust`，重新认证 |
| 发起一次只读连通测试 | 另需 `ssh.probe`、`vault.use` 和本人的同版本引用 |
| 由业务模块执行其受限操作 | 另需 `ssh.use`、`vault.use`、本人引用与该操作全部业务权限 |

## 初次接入与恢复

1. 在节点详情选端点、登录用户、认证方式和引用，复核后保存。点击观测。通过服务器控制台或独立可信记录核对完整算法和指纹。例如在主机控制台对对应公钥运行 `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256`。仅在一致时核验，随后执行只读连通测试。测试仅发送保活请求，不创建远程会话。
2. 碰到指纹变化时停止操作。变更记录保留原信任值和新观测值。确认端点、DNS、跳转路径和计划中的换钥，排除异常后再次观测并人工核验。即使主机恢复为原密钥，已发现的差异仍需重新核验。节点修订变化后重新配置并核验。禁止用自动接受新密钥恢复连通。
3. 认证失败时核对登录账号、密码或私钥格式和服务器授权。超时先检查管理端到目标的可达性与 SSH 服务。无权或版本失效时核对成员、模块、端点和引用，切勿将秘密粘入工单。连接无法协商受支持算法时，升级服务器配置。
4. 轮换前在凭据管理预览影响，按连接端点、任务和计划标识逐一核对使用方。轮换或暂停会阻断新的旧版操作。每个连接只执行一次，认证后再次校验冻结的节点、凭据、授权及操作，已开始的操作完成或取消即关闭。为仍获准的成员重新分配同一端点的新版本，在节点详情重新选择版本并复核。按业务模块要求重新安排计划和任务，旧快照不会自动改用新凭据。

## 验证

`go test ./internal/modules/ssh/... ./internal/host -run 'TestHostSSH|TestReadOnlyAndHostChange|TestCancel'` 覆盖真实回环协议交互、未信任与换钥阻断、凭据轮换、成员隔离、端点变化和连接关闭。`web/tests/ssh.mjs` 在两种装配中验证只读权限和窄屏操作。

实机验证为可选项。通过受限的临时环境注入 `MATRESTRA_TEST_SSH_ADDRESS`（含端口）、`MATRESTRA_TEST_SSH_USER`、`MATRESTRA_TEST_SSH_PASSWORD` 和从独立可信来源获取的 `MATRESTRA_TEST_SSH_PIN`。运行 `go test -count=1 ./internal/host ./internal/modules/ssh/transport -run TestOptInHost` 后清除环境。该测试使用临时本地数据库，不在远端落盘或安装服务。
