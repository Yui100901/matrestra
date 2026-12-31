# Matrestra 设备协议 v1

## 独立入口

用 `resources`、`sensors`、`license` 或 `complete` 构建。可从[设备接入](channels.md)在线配置独立设备端口与证书，下列三项为可选宿主预置。管理端依次启用 catalog、nodes、identity、https。未配置监听时可继续本地管理，未启用模块时不会执行设备请求。设备可独立登记和连接。商业许可需要另行安装并启用。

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

示例只监听回环地址。服务证书须在有效期内并覆盖客户端连接的主机名或 IP。TLS 私钥应与实例密钥、设备私钥分开。放在数据目录和网页目录之外，Unix 上只允许属主访问。更新预置文件后有序重启服务以重新载入。控制台在线轮换则不需要重启。宿主参数不完整或未编入设备通道时会拒绝加载对应配置。管理端口优先绑定，已存的设备端口被占用或证书失效时，可通过管理控制台修复。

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

若管理员要求该许可重新激活，原绑定暂停商业准入，`subscription`、商业心跳及付费功能请求会被拒绝。设备连接仍可用。经持有人确认后，在已认证连接上发起新的 `activate` 业务请求，沿用原安装、准入版本与许可密钥，使用新的 `requestId`。保存响应中的新绑定代次，再发心跳。旧请求号不能取得新代次。其他原因也可能导致准入失败，客户端不应在任意拒绝后自动反复激活。

## 客户端查看自己的订阅

在当前设备会话上发出签名操作 `subscription`。正文只包含 `installationId` 和 `releaseId`。服务端根据会话、设备、安装和在用版本查找当前绑定。客户端不提交许可密钥、绑定号或产品号。HTTPS、WSS 和 MQTT 共用该操作，MQTT 走 `session` 通道。请先升级授权服务和 MQTT 接入端，再启用客户端订阅查询。旧版 HTTPS 和 WSS 可能返回 `unsupported_operation`。旧版 MQTT 接入端无法识别该操作时，可能返回 `authentication_denied` 并使客户端清除会话及宽限。请核实服务版本与设备身份，修复后重新连接。请勿循环查询、重连或重复激活。

成功结果含本安装的 `bindingId` 和 `bindingGeneration`、订阅状态 `state`（`active` 或 `expired`）、首次生效 `activatedAt`、当前到期 `expiresAt`、签发权益 `entitlements`、绑定上限 `bindingLimit`、并发上限 `seatLimit`、本会话占席截止 `seatUntil` 与服务端核对时间 `asOf`。时间单位均为 Unix 毫秒。两个上限的 0 各表示不限，`seatUntil` 为 0 则表示当前没有席位。展示剩余时间可取 `max(0, expiresAt - asOf)`。到期后重新续期不改变首次激活时间，不能把整段跨度当作已购买的总时长。

- 使用 `client.Subscription(ctx, ref)` 查询不会占席、续席、续订或生成离线许可。成功请求与其他已认证操作一样会留下回执和审计，并更新设备会话活动时间。并发满或自然过期的安装仍可核对条款。
- 建议用 `client.Subscription` 核验当前绑定及席位。改用通用方法 `Invoke` 查询时，应用可以丢弃响应字段，SDK 无法据此确认原席位，成功查询后会清除本机旧宽限。需要重新获取宽限时请发起一次正常心跳。
- 吊销、解绑、迁出后不能继续查询原绑定。无有效安装关联时返回 `business_denied`，不披露许可是否在别处使用。超时或拒绝时不能据缓存授予权限。
- 展示条款与实际授权分开。重连后可用返回的 `Binding` 重新申请心跳。每次打开受限功能仍须调用 `Authorize`。付费功能若设置为 `seat`，仅有绑定无法使用。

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

## Go 客户端断线处理

应用可在激活后直接调用 `client.RunHeartbeat(ctx, binding)`。首跳立即发送，此后每分钟发送一次。单次请求最多 10 秒，失联后等下一个节拍再试。明确拒绝会结束循环，调用方按错误表处理。需要逐次取得租约结果时自行定时调用 `client.Heartbeat`，不要同时为同一绑定启动多个循环。停止循环清除本地窗口，正常退出还应调用 `Disconnect`。

默认禁用本地宽限。业务确认可本地使用时，先在管理端为产品开启宽限，将相应的受限功能标记为本地并授予权益，再在当前进程调用 `client.SetOfflineGrace(true)`。离线使用前逐次调用 `client.OfflineAllowed(binding, feature)`。远程操作与高风险功能都调用 `client.Authorize`，失败即停止。

- 客户端只在实际失联且已收到有效心跳的前提下，允许上次确认的同安装、同版本、同绑定代次、同功能和能力版本。心跳失败始终以错误返回，离线许可不会伪造一次成功。
- 以请求开始时间保守计算剩余时长，同时核对服务端绝对截止、本地时钟和已用时长。最迟在 120 秒、租约、许可或会话任一截止时失效。网络延迟不会延长窗口。设备断网后无法立即知道远端提前回收，故只能用于允许这段延迟的本地功能。
- 明确拒绝、协议或证书错误、取消、时钟回拨、关闭开关、重新认证和进程重启都会清除本地资格。恢复通信后必须再次成功心跳，单独续签会话不会恢复窗口。SDK 仅在内存中保留窗口，不提供持久化或导入接口。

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

成功和常规应用拒绝使用 HTTP 200。传输层可以用 413 返回超长、503 返回不可用。对重定向、证书错误、未知错误码、关联不符、响应损坏或超时，客户端不能推定业务成功。单次调用没有自动重试。已认证且通过时效检查的一次性消息随业务事务提交。业务拒绝撤销业务写入，保留消息消费记录。存储失败两者一起回滚。响应丢失时仍可能已经提交。

## 互通复跑

[公开向量](../testdata/device-v1.json)为合成的挑战申请，含公钥、头、明文载荷和签名包。Node.js 标准库生成并验签，Go 使用 go-jose 独立读取同一包，验证原始载荷和截止边界。固定时间仅用于测试。没有真实身份、私钥或可用会话。

```sh
node tools/device-vectors.mjs
go test -race -count=1 ./protocol/device ./sdk/terminal
go test -count=1 -tags resources ./internal/host -run '^TestHTTPS'
go test -count=1 -tags license ./internal/host -run '^TestHTTPSSoftware|^TestHTTPSHeartbeat|^TestHTTPSClientGrace'
go test -count=1 -v ./internal/host -run 'TestDeviceEncodedBoundary|TestIndependentDeviceDemo|TestDeviceReceiptSurvivesRestart'
```

边界测试为六个操作分别生成刚好达到上限与多 1 字节的完整签名包，通过合成业务回调计数。先送超限包，核对消费表未写，再送同消息号的合规包并重放。验收业务处理是否启用另有专门用例。互通结果和[安全策略复核](verification/device-security.md)分开记录。

## 属性和事件的终端约定

按 #21 定义 `property` 与 `event`。两者使用同一版会话和 32 KiB 的完整报文限制。服务器只有在装配并启用对应业务处理时才接受它们。旧包对未实现的操作返回 `unsupported_operation`。公开 Go 客户端提供 `ReportProperty`、`ReportEvent`，定义见[消息结构](../protocol/device/observation.go)。

- 外层每次请求重新签名并分配新消息号。业务正文的 `id` 是设备生成的稳定观测号，按空间和设备唯一，使用 16–80 位字母、数字、下划线或连字符。换通道或确认丢失时复用同一份观测，避免再次触发。
- `key` 必须在当前能力版本中声明。`sequence` 按会话代次、操作和键分别从正整数递增，`sampledAt` 为采样时的 Unix 毫秒。`quality` 取 `good`、`uncertain` 或 `bad`。`history` 和 `retained` 标记历史补报及保留消息，不能作为新的动作确认。
- `value` 在属性上是单个标量，在事件上是按声明校验的完整字段对象。上报温度无需附带其他必填属性。新鲜期由定义的 `freshSeconds` 决定，省略或零为 120 秒，上限为 86400 秒。`access` 可省略或为 `free`、`licensed`。受限项还需要有效的 `binding`，仅提供身份不能获得商业授权。
- 业务回执的 `id` 对应提交的观测，`recordId` 指向持久化记录。`disposition` 为 `current`、`event` 或 `history`，`duplicate` 表示重取原记录。传输错误不代表服务器未受理，客户端不会自动重发。

下例仅展示属性正文。设备每次新采样时填入新的观测号和实际采样时间。

```json
{"id":"reading_00000001","key":"temperature","sequence":1,"sampledAt":1798099200000,"quality":"good","value":31.5}
```

## 设备动作

终端使用已认证会话的 `action` 操作。完整报文仍受 32 KiB 上限约束。输入和成功输出各为最多 12 KiB 的 JSON 对象，按相应已发布动作的字段逐项验证。动作请求使用 [ActionRequest](../protocol/device/action.go)，四种模式的字段不可混用。

| mode | 正文中的其他字段 | 含义 |
| --- | --- | --- |
| `pull` | 无 | 取一个分配给本设备的动作。没有待办时返回空对象 |
| `received` | `received` | 用收到的 `operationId`、`target`、`attempt`、`generation` 确认送达 |
| `result` | `result` | 原样带上述四个字段和 `outcome`。`succeeded` 必须带 `outputs`，无输出时为 `{}`。`failed` 或 `unknown` 不带输出 |
| `query` | `operationId` | 查询业务终态和确认状态，响应没有可执行指令 |

拉取成功时 `command` 带有设备、目标、尝试、会话代次、能力版本、动作键、输入和绝对截止时间。操作号标识一次业务意图。每次外层请求的消息号仍须更新。收到动作不代表设备已执行，执行成功也不能代替新鲜属性回报。接收者必须检查实际响应，不能将 HTTP 成功、通道心跳或传输确认当作业务成功。

Go 终端可调用 `OpenJournal` 在本安装独占的持久目录中创建去重记录，依次使用 `HandleNext` 取件、确认送达、执行、记录结果并回报。处理函数只分派本地已实现的动作，遵守上下文的剩余时间。组件在调用前独占创建并刷写占位文件，完整结果另存文件。并发收到同一操作不会再次运行，操作号复用但输入或尝试号变化会被拒绝。目录内容包括业务输出，需和本地应用数据同等保护。

若结果回报连接中断，先用 `QueryAction` 查原操作，再用 `Journal.Result` 读取本地已存的结果，必要时以 `ReportResult` 提交相同结果。`ErrUncertain` 表示不能从本地记录确证结果。此时须核对硬件和平台记录，不应删除占位文件或重跑开关。服务端保留状态时不能清空终端目录。低层的 `PullAction`、`ReceiveAction` 接口留给已有持久化去重机制的终端使用。

## 服务器节点的可选诊断

[节点代理](node-agent.md)登记时请求 `server: true`，连接时使用 `exclusiveServer: true`。仅内置服务器通过独占 HTTPS 连接时可声明 `diagnostics: true`，与 v2 的 `metrics: true` 独立。两者缺省关闭，均不会授予管理权限。设备与管理端均须先升级。

`diagnostic` 是独立的 16 KiB 控制操作，正文最多 1024 字节。字段与类型见 [DiagnosticRequest](../protocol/device/diagnostic.go)。`pull` 不带参数，返回 idle 或一次性的 offered。设备持久化意图后以操作号请求 `start`，仅收到相同编号和查询项且仍在截止时间内的 running 才能本地读取。每个请求重新签发消息号，重复 start 不返回第二次许可。`result` 只接受该编号及与查询匹配的结构化结果。相同结果幂等，不同结果被拒绝。`query` 只按原编号返回状态，无再次执行许可。服务端以已认证的设备、密钥、会话代次、空间与节点定位任务，报文不能指定其他目标。此操作未开放给 WSS 和 MQTT。
