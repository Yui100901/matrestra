# Matrestra 设备协议 v1

## 独立入口

用 `resources` 或 `license` 构建。只有配置下列三项才绑定独立设备端口。管理端依次启用 catalog、nodes、identity、https。未配置监听时可继续本地管理，未启用模块时不会执行设备请求。设备可独立登记和连接。商业许可需要另行安装并启用。

```sh
matrestra serve --data ./data --key-file ./secrets/instance \
  --listen 127.0.0.1:7331 --web-dir ./dist-resources \
  --device-listen 127.0.0.1:7443 --device-cert ./tls/chain.pem --device-key ./secrets/device-tls.pem
```

| 命令行 | JSON | 环境变量 |
| --- | --- | --- |
| --device-listen | deviceListen | MATRESTRA_DEVICE_LISTEN |
| --device-cert | deviceCert | MATRESTRA_DEVICE_CERT |
| --device-key | deviceKey | MATRESTRA_DEVICE_KEY |

示例只监听回环地址。服务证书须在有效期内并覆盖客户端连接的主机名或 IP。TLS 私钥应与实例密钥、设备私钥分开。放在数据目录和网页目录之外，Unix 上只允许属主访问。更新证书后有序重启服务。两侧监听均成功后才开始收请求。配置不完整、未编入设备通道、端口冲突或密钥不匹配会中止启动。

管理与设备入口相互隔离。设备端点不挂载登录、控制台或管理 API。设备端拒绝人员令牌和浏览器来源头，不从转发头、IP 或路径确定设备身份。每个入口限制同时处理的设备请求为 128 个，超过时返回不可用。设备会话不与底层 HTTP 连接的复用绑定。停用通道后保留端口，合法封包在事务内被拒绝，不会消费注册码或消息号。

## 传输

设备端用 `terminal.NewHTTPS(origin, roots)` 创建传输，传入 HTTPS 源和受信任 CA 池。池为空指针时使用操作系统信任根。客户端验证服务证书链和主机名，只使用 TLS 1.3 或更高版本。固定路径 `POST /device/v1/exchange`，类型为 `application/jose`。不使用环境代理、跳转、Cookie、登录令牌或压缩。每次调用总时限 10 秒，调用者可以指定更早的截止点。

请求采用紧凑 JWS，受保护头只有 `alg=EdDSA`、`typ=matrestra-device-v1+jws` 和 `kid`。登记时 `kid=enroll.<码标识>`，其他消息用 `device.<设备标识>`。客户端保有 Ed25519 私钥，登记前由管理端固定公钥。服务端只把头部作为查询提示，按已存的公钥验签。身份、空间、会话和权限都在服务端重验。JWS 不隐藏正文，禁止把原包放入日志或重定向到其他服务。

| 请求成员 | 约定 |
| --- | --- |
| version | 固定为整数 1，禁止协商旧格式 |
| id、correlation | 每次发送独立产生随机消息号和关联号。标识为 16 至 80 位英文字母、数字、短横线或下划线 |
| issuedAt、expiresAt | UTC Unix 毫秒，有效区间左闭右开，时长不超过 60 秒，允许签发时钟最多快 5 秒 |
| capability、keyVersion | 节点当前能力版本与已固定密钥版本，均为正整数 |
| generation、session | 登记和挑战申请使用 0 并省略会话。证明携带挑战对应的代次，之后必须同时匹配当前代次和会话 |
| operation、body | 操作名与单个 JSON 对象。重复、未知字段、非 ASCII 字段名、过深嵌套和尾随第二个文档拒绝 |

`enroll`、`probe`、`connect`、`renew`、`disconnect` 顺序与载荷见[设备接入](devices.md)和 [Go 类型](../protocol/device/message.go)。会话空闲 15 分钟。每次重新连接都要取得新的随机挑战。重启客户端只恢复身份引用和妥善保管的设备私钥。

上限按完整编码后的应用消息计。紧凑 JWS 的两个点、头、载荷、签名均计入，HTTP 头和 TLS 记录不计。认证、许可和其他控制消息 16 KiB，`property`、`event`、`action` 32 KiB。大小约定跨传输通用。定义容量不授予操作权限。当前业务接入能力以安装并启用的模块为准。

## 安装和商业激活

普通节点的 `enroll` 正文包含 `space`、`typeId`、`code`，由服务端固定的身份记录校验。软件可在同一正文中携带 `software` 对象，指定 `installationId` 与 `releaseId`。服务端验证持有证明后、消费注册码前，检查同空间安装、当前设备、产品状态、发布版本和最低版本。未编入产品能力时此扩展请求会被拒绝。省略扩展仅完成设备登记。

启动会话后调用 `terminal.Client.Activate`，使用当前安装、发布版本、许可密钥与业务请求号。中断后用同一业务输入重试，客户端会另签新报文。以下为结构示意，尖括号内容不可直接提交。

```json
{"installationId":"<安装标识>","releaseId":"<发布版本标识>","requestId":"<随机业务请求号>","key":"<仅安全交付>"}
```

成功响应正文含 `bindingId`、`generation` 和 `expiresAt`。此处正文内的代次标识安装绑定，外层代次标识设备会话。登记、会话连接、激活和会话续签都不会取得席位。会话续签不会延长商业许可。设备接入详情显示当前密钥版本最近一次通过签名检查后被拒绝的原因、时间，与最近身份变更分列。未认证流量无法改写该记录。

## 首跳、占位和功能核验

首次登记的安装完成认证和激活后，立即用 `heartbeat` 申请席位。已绑定的安装重新认证后也要主动发送首跳。请求使用 `Activated.Binding` 构造的安装、发布版本、绑定和绑定代次。每 60 秒发送一次新签名请求。

```json
{"installationId":"<安装标识>","releaseId":"<发布版本标识>","bindingId":"<绑定标识>","bindingGeneration":1,"grace":false}
```

[心跳结果](../protocol/device/heartbeat.go)指明绑定、连续占位开始 `startedAt`、本次确认 `refreshedAt`、租约截止 `expiresAt`、商业许可截止 `licenseUntil`。时间均为 Unix 毫秒。租期最长 120 秒，达到任一截止时停止使用。租期内刷新保留连续起点。设备连接、会话更新与业务授权检查均不续租。只有双方明确开启并存在可本地使用的权益时，结果才给出 `graceUntil` 和对应的 `local` 功能清单。执行高风险操作前始终在线复核。

`authorize` 使用同一组绑定字段并带 `feature`，成功正文为 `{}`。无绑定时可将绑定标识留空、代次置零，仅核验免费功能。平台逐次校验产品、安装、发布版本、功能名与能力版本。需要许可的功能依产品配置核对权益、有效绑定和所需席位。客户端不能提交自称的权益、风险级别或席位。协议只返回本次核验结论。

```json
{"installationId":"<安装标识>","releaseId":"<发布版本标识>","bindingId":"<绑定标识>","bindingGeneration":1,"feature":{"key":"edit","capability":2}}
```

## 响应与重试

响应是 TLS 保护的 JSON，包含固定版本、服务端独立消息号、`serverTime`、`code`，已识别请求的 `correlation` 指向请求 `id`。成功时另有设备标识、状态、密钥版本与代次，有会话时返回会话引用和空闲截止。失败响应禁止携带会话或业务正文。操作失败时不记录原始消息。

| code | 客户端动作 |
| --- | --- |
| ok | 校验版本、关联、身份、代次和操作结果，按返回值更新状态 |
| invalid_message、message_too_large | 修正数据后新签名。超长不执行业务 |
| authentication_denied | 清除会话，检查准入、密钥或重新认证 |
| message_expired | 核对时钟，重新构造消息 |
| already_consumed | 原报文不能再用。查询原结果或使用新消息号与原业务幂等键 |
| business_denied | 核对当前安装、版本、设备和许可。单项拒绝不会授权其他产品 |
| binding_quota | 绑定名额已满。联系具有相应权限的管理人员处理 |
| seat_quota | 没有可用并发席位。保持设备身份，停止需要席位的功能，待释放后重新心跳 |
| request_conflict | 业务请求号对应的内容不同或安装已有有效主许可，核对后再操作 |
| unsupported_operation | 核对安装范围和操作定义，避免反复重试 |
| unavailable | 存储或服务不可用。暂停并退避，重试须保留业务幂等键 |

成功和常规应用拒绝使用 HTTP 200。传输层可以用 413 返回超长、503 返回不可用。对重定向、证书错误、未知错误码、关联不符、响应损坏或超时，客户端不能推定业务成功。没有自动重试。已认证且通过时效检查的一次性消息随业务事务提交。业务拒绝撤销业务写入，保留消息消费记录。存储失败两者一起回滚。响应丢失时仍可能已经提交。

## 互通复跑

[公开向量](../testdata/device-v1.json)为合成的挑战申请，含公钥、头、明文载荷和签名包。Node.js 标准库生成并验签，Go 使用 go-jose 独立读取同一包，验证原始载荷和截止边界。固定时间仅用于测试。没有真实身份、私钥或可用会话。

```sh
node tools/device-vectors.mjs
go test -race -count=1 ./protocol/device ./sdk/terminal
go test -count=1 -tags resources ./internal/host -run '^TestHTTPS'
go test -count=1 -tags license ./internal/host -run '^TestHTTPSSoftware|^TestHTTPSHeartbeat'
go test -count=1 -v ./internal/host -run 'TestDeviceEncodedBoundary|TestIndependentDeviceDemo|TestDeviceReceiptSurvivesRestart'
```

边界测试为六个操作分别生成刚好达到上限与多 1 字节的完整签名包，通过合成业务回调计数。先送超限包，核对消费表未写，再送同消息号的合规包并重放。验收业务处理是否启用另有专门用例。互通结果和[安全策略复核](verification/device-security.md)分开记录。
