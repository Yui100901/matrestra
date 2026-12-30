# 独立授权中心

本组合使用一个 Matrestra 主程序、一套静态管理页面和本机 SQLite。设备请求走独立的 TLS 1.3 入口。授权中心的精简包和当前全量包共享同一套业务 API。两套验收分别创建新库，不复用身份、设备、实例密钥或许可证。运行时不需要 Node.js、Nexus Core 或 Veyops 服务。

本次执行结果、构建摘要和未测范围见 [P3 验收报告](p3-verification.md)。

## 选择订阅条款

参见[按月签发和多人轮用示例](licenses.md#签发一个月的-key三台设备轮用两席)。一个 Key 对应一份商业订阅，可设定月数、固定天数、绑定和并发上限。用户只输入商业 Key 的前提是软件已完成设备登记、安装关联和当前会话认证。主程序和本机数据库继续使用原有身份校验和权限体系。

## 安装与首次使用

个人部署可使用下面的 `license` 包命令，省略 `setup-code` 一行。首次启动后按[默认安装](identity.md)在 `default` 空间用 `root` 登录，按第 3 步启用六个业务模块，随后直接进入第 5 步发布产品。使用此账号无需给自己分配职责。设备侧仍需独立 TLS 入口、设备身份和有效许可。需要给其他人员分工时再执行第 4 步。

下列团队部署示例使用引导码创建普通管理员。

1. 按[组合清单](modules.md)构建 `license` 和 `dist-license`。完整组合对应 `complete` 与 `dist-complete`。选定同一套主程序与页面，部署时使用其绝对路径。不要在原有数据库上用更小的包覆盖已安装模块。
2. 为独立实例新建受限的数据、密钥和 TLS 目录。按[身份引导](identity.md)生成主密钥、执行迁移、获取一次性引导码。TLS 私钥与主密钥分开保管。下面是本机开发示意，替换成实际文件路径。主密钥和引导码只在新装时生成，不能覆盖现有文件。

```sh
umask 077
mkdir -p data secrets
bin=./out/matrestra-license
"$bin" keygen ./secrets/instance
"$bin" migrate --data ./data --key-file ./secrets/instance
"$bin" setup-code --data ./data --key-file ./secrets/instance
"$bin" serve --data ./data --key-file ./secrets/instance \
  --listen 127.0.0.1:7331 --web-dir ./web/dist-license \
  --device-listen 127.0.0.1:7443 --device-cert ./tls/chain.pem --device-key ./secrets/device-tls.pem
```

3. 打开 `http://127.0.0.1:7331/console`，用引导码创建首个空间和管理员，按需选择初始职责。通过模块管理依次启用 catalog、nodes、identity、https、products、licenses。确认平台和 IAM 在内共 8 项开启。完整组合额外编入的 vault 保持停用。管理入口示例只绑定本机。远程访问须配置安全的管理通道。
4. 单独授予节点定义、登记、设备接入、产品发布、安装、签发和许可管理职责。内置许可运营员按指定产品范围续期。空间审计员使用单独的 `platform.audit` 权限。示例的合成人员集合见[初始化脚本](../web/tests/center-fixture.mjs)。
5. 发布软件类型，创建产品、功能和受支持的版本。按[最小 Go 客户端](../examples/license-client/README.md)生成公钥，再登记节点、设备和安装。经安全渠道交付一次性注册码与许可密钥。登记和激活后立即心跳。核对[产品与安装](products.md)、[商业许可](licenses.md)和[设备错误表](device-v1.md)。
6. 正常重启时继续使用原数据目录和密钥。需要恢复时先按[存储规程](storage.md)隔离对账。设备会话、安装绑定、商业有效期和席位有独立的失效条件。

## 单独编译示例客户端

[示例](../examples/license-client)直接使用标准库、公开 SDK 和设备协议。协议的 JWS 实现依赖 `go-jose/v4`，版本见 `go.mod`。可从同一提交导出仅含客户端的源码。在仓库根目录执行以下命令，构建目录由命令创建，结束后可整体移除。下载依赖时需要可用的 Go 模块源，已有模块缓存时可设 `GOPROXY=off` 复验。

```sh
client_dir=$(mktemp -d)
git archive HEAD go.mod go.sum examples/license-client protocol/device sdk/terminal | tar -xf - -C "$client_dir"
(
  cd "$client_dir"
  export GOWORK=off CGO_ENABLED=0
  go build -buildvcs=false -trimpath -mod=readonly -o license-client ./examples/license-client
  go test -count=1 -buildvcs=false -mod=readonly ./examples/license-client ./sdk/terminal
  go version -m ./license-client
)
```

导出的目录不包含 `internal`、服务端、管理端或任何运行密钥。要运行完整的双包验收，仍需下面的完整检出。

## 从空库复跑 L1、L2、U2

需要 Go 1.27.5、Node.js 24、npm、OpenSSL、Python 3 和 Chrome 或 Chromium。如浏览器未放在标准路径，设置 `CHROME`。不要为双包测试指定同一个 `MATRESTRA_BIN`。各组合在独立临时目录内编译和运行。

```sh
cd web
npm ci --no-audit --no-fund
npm run check
npm run build:license
npm run build:complete
npm run test:license-client
npm run test:license-center
npm run test:license-layout
```

[主场景](../web/tests/license-center.mjs)按以下顺序运行，也可用 `npm run test:license-center -- license` 或 `npm run test:license-center -- complete` 单独复验。客户端是各自持有临时私钥的 Go 进程。管理页面和设备入口对接当前组合的同一实例，使用独立回环端口。[逐步核对](../web/tests/center-check.mjs)将管理 API、真实页面、空间审计和只读 SQLite 记录同客户端结果比较。

| 事件 | 验收条件 |
| --- | --- |
| 三台独立安装同时首跳 | 两台取得席位，另一台得到席位已满，受限功能拒绝。占位所对应的安装、代次和时间一致 |
| 服务停机、重启、会话续签 | 断网仅允许已确认的受限本地能力。原有效席位保留，租约和商业截止不变 |
| 强制下线和重连 | 回收指定席位。旧会话被拒。重新证明身份后还须首跳 |
| 三席降至两席 | 刷新最早设备保留其连续起点，仅移出最后一台 |
| 缩期至截止和到期续费 | 席位归零。新浏览器登录后直达许可，冲突保留时长。核对新修订后只续一次，重试返回回执，须再心跳 |
| 换机、封禁、吊销 | 旧机无法重新激活。替换安装能重新核验。封禁阻止重连，吊销使绑定与租约失效 |
| 受限运营员 | 仅授权产品可见。页面和直连 API 均不能缩期或吊销，无空间审计权限 |

[真实页面矩阵](../web/tests/center-layout.mjs)另为两套组合分别创建空库、激活安装并心跳。用 Chromium 新配置分别检查 100%、125%、150% 的页面缩放，每档测试 390、568、1280、1440、1920 像素，另在 100% 下测试 320 像素。按每包 16 种配置，逐一检查详情、编辑器和复核窗。测试还覆盖键盘操作、取消后保留输入、网络加载失败、恢复读取和空产品。验证只读与取消路径没有改变许可修订。

每包打印一行 `sha256`。依次为服务端程序、Go 客户端和网页摘要。网页摘要覆盖 `index.html` 与 `assets` 目录中的全部文件。按相对路径排序，把每个文件的小写 SHA-256 十六进制值、两个空格、相对路径和换行拼为 UTF-8 文本，再取 SHA-256。

服务停机阶段直接关闭临时进程，商业到期通过已授权的缩期操作触发。首次测试仅在本机生成短期证书，确认回环地址和受信任的证书。子进程退出后关闭浏览器、数据库连接和设备管道，移除临时库、证书、密钥与可执行文件。再次执行会创建全新的实例。显式指定的外部二进制、工作树中的依赖和网页构建目录由调用者管理。
