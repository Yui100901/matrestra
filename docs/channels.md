# 设备通道与断网恢复

每个终端只需选择一种通道。登记、激活、心跳、上报和动作都使用[设备协议 v1](device-v1.md)。设备持有自己的私钥，平台保存公钥。切换通道时保留设备编号、密钥版本、能力版本及未对账操作号。不要复制短期会话、挑战或商业宽限窗口。

## 运行最小客户端

`go run ./examples/terminal-client` 从标准输入读取一次 JSON 并在标准输出逐行写入公开结果。使用受保护的管道注入凭据，不要把种子、注册码、密码写入命令行、代码库或日志。三个通道共用下面的输入结构。首次登记需用对应私钥的公钥申请一次性注册码。人工准入处于等待状态时只返回设备编号和准入状态。

```json
{
  "channel": "wss",
  "url": "wss://devices.example.test:7443",
  "ca": "/run/device/trust.pem",
  "seed": "<设备的 32 字节 Ed25519 种子，使用无填充 Base64URL>",
  "keyVersion": 1,
  "capability": 1,
  "enroll": {"space": "<空间 ID>", "typeId": "<类型 ID>", "code": "<一次性注册码>"}
}
```

后续使用返回的 `deviceId` 替换 `enroll`，保持同一身份和私钥。为 `property` 提供一条符合 [v1 数据限制](device-v1.md) 的观测，可在连接后完成上报。此示例完成一次请求后显式断开。长期连接、指令日志和心跳请使用 SDK 的类型化接口。

| channel | url | 额外字段 |
| --- | --- | --- |
| https | `https://devices.example.test:7443` | 无 |
| wss | `wss://devices.example.test:7443` | 无 |
| mqtt | `mqtts://broker.example.test:8883` 或 `wss://broker.example.test/mqtt` | `username` 与 `password`，仅限该设备的 Broker 凭据 |

## HTTPS 与原生 WSS

| 构建标签 | 前端 | 终端入口 |
| --- | --- | --- |
| `sensors` | `npm run build:sensors` | `terminal.NewHTTPS` |
| `wss` | `npm run build:wss` | `wss.Dial` |
| `mqtt` | `npm run build:mqtt` | `mqtt.Dial` |
| `complete` | `npm run build:complete` | 可单独启用各通道 |

HTTPS 与原生 WSS 两个入站适配器共享独立的设备 TLS 监听地址和证书。完成迁移后可以直接在控制台配置，也可以按 [HTTPS 说明](device-v1.md) 使用 `--device-listen`、`--device-cert`、`--device-key` 预置。在模块页启用目录、节点、身份和所需通道。普通观测与动作分别启用 telemetry 与 actions。单装 WSS 时没有 HTTPS 交换路径。管理登录凭据不应出现在设备端口。

### 在线管理设备监听

1. 使用安装超级管理员登录「设备接入」，打开「HTTPS / WSS 接入」。操作要求 `identity.listener` 权限和安装超级管理员身份。设备端口仅接受已装配的设备协议，控制台登录和网关连接使用各自的配置。
2. 输入本机 IP 与独立端口，例如 `127.0.0.1:9443`，按需填写设备实际使用的域名或 IP。上传 PEM 证书链和对应的未加口令 PEM 私钥。证书链从服务器证书开始，随后按顺序包含中间证书。提交私钥时请使用可信的本机或加密管理连接。服务端使用独立密钥密封存储，状态接口只返回引用、域名、有效期和 SHA-256 指纹。
3. 点击「检查证书与监听」。本机核对地址占用、证书与私钥匹配、有效期和域名，并用本地管道完成 TLS 1.3 握手。该检查无法验证外部防火墙、DNS 解析或设备的 CA 信任。按设备实际部署单独确认这些条件。
4. 核对会话数量和目标入口，在两分钟内确认。切换前再次核验权限和证书并预留新端口。端口冲突或核验失败时旧入口继续服务。同址轮换对新握手生效。改址或停用会断开旧连接，设备用原身份与私钥重新连接。保存后的监听配置在重启后仍有效，端口占用时可用管理控制台改址。
5. 「回退至上一版」恢复最近一次变更前的配置，「恢复宿主预置」指向进程启动时加载的证书和地址。预置来自 `MATRESTRA_DEVICE_LISTEN`、`MATRESTRA_DEVICE_CERT` 和 `MATRESTRA_DEVICE_KEY` 或等效参数。控制台配置与主动停用优先，预置文件不会复制进设置表。调整预置文件后需要重启以重新载入。

### 原生 WSS

原生 WSS 使用 TLS 1.3、路径 `/device/v1/stream` 和唯一子协议 `matrestra.device.v1`。完整紧凑 JWS 用一条二进制消息承载，响应为一条 UTF-8 JSON 二进制消息。逐条请求应答，拒绝 Origin、Cookie、Authorization、附加参数、文本帧和超长消息。[WebSocket 库](https://pkg.go.dev/github.com/coder/websocket)负责分帧和控制帧。握手不能替代设备的持有证明。

```go
conn, err := wss.Dial(ctx, "wss://devices.example.test:7443", roots)
if err != nil { return err }
defer conn.Close()
client, err := terminal.New(savedIdentity, privateKey, conn.Exchange, nil)
if err != nil { return err }
if err := client.Connect(ctx); err != nil { return err }
return client.Renew(ctx)
```

首次使用时在 Connect 前调用 Enroll，保存 client.Identity() 返回的非秘密引用。上面的客户端来自 `sdk/terminal/wss` 和 `sdk/terminal`。服务端每 10 秒发 Ping，连续 30 秒无响应即断开。保持一个读循环以便应答 Pong。未认证连接也有 30 秒上限。控制帧不会消费消息号、延长 15 分钟的设备会话或续商业席位。

## MQTT 5 及 MQTT over WSS

主机与终端分别作为客户端连接外部 Broker。`mqtt` 包不需要设备入站端口。安装超级管理员可在「设备接入 → MQTT 接入」填写代理地址、服务账号、密码和可选的 CA 证书。点击「试连并核对影响」，通过 TLS、认证和四个请求主题的订阅检查后，在两分钟内确认切换。试连不会处理业务消息。密封保存在线配置，密码只返回引用。切换后检查连接状态与最后收发时间，终端应重新接入。失败时原配置保留。支持回退一版、停用和恢复宿主预置。控制台配置与主动停用优先于预置。查看状态需要 `mqtt.read`，切换还需 `mqtt.manage` 与安装超级管理员身份。

如需宿主预置，使用 `--mqtt-url mqtts://broker.example.test:8883` 或 `--mqtt-url wss://broker.example.test/mqtt`，同时传入 `--mqtt-user` 和 `--mqtt-password-file`。私有 CA 通过 `--mqtt-ca` 提供。对应环境变量为 `MATRESTRA_MQTT_URL`、`MATRESTRA_MQTT_USER`、`MATRESTRA_MQTT_PASSWORD_FILE`、`MATRESTRA_MQTT_CA`。密码文件置于数据和静态资源目录之外，在 Unix 下仅允许属主访问。禁止在 URL 中携带账号、密码、查询串或片段。两种承载均验证 TLS 1.3 证书，后者必须协商 `mqtt` 子协议。

在控制台启用 mqtt。停用模块会拒绝新请求并断开桥接。连接异常时主机按最长 10 秒间隔重新建立干净会话。设备仍需重新认证。Broker 是可信的消息中转方，能看到登记材料和许可数据。需独立管控其运维权限、日志、持久化与备份，关闭匿名访问、离线队列、跨租户共享和保留发布。使用[MQTT 5 标准](https://docs.oasis-open.org/mqtt/mqtt/v5.0/os/mqtt-v5.0-os.html)与 [Paho Go 客户端](https://pkg.go.dev/github.com/eclipse/paho.golang/paho)。[Mochi](https://pkg.go.dev/github.com/mochi-mqtt/server/v2) 仅供回环联调。

### 主题和 Broker 授权

主题格式为 `matrestra/v1/{kid}/{clientId}/{lane}/{direction}`。kid 取 JWS 公开索引，登记时为 `enroll.<注册码第一段>`，后续为 `device.<设备编号>`。不得放入完整注册码、短期会话、商业密钥或口令。clientId 必须与终端此次连接的随机 MQTT Client ID 相同。桥接按请求主题构造唯一应答地址，忽略客户端指定的响应地址。

| lane | 请求 | reply |
| --- | --- | --- |
| session | 登记、挑战、认证、续签、断开、激活、订阅查询、商业心跳和授权 | 会话与业务决定 |
| reports | 属性和事件 | 入库及去重结果 |
| commands | action 的 pull | 最多一条当代指令 |
| results | action 的 received、result、query | 动作状态 |

- 默认拒绝。为每台设备单独配置 Broker 凭据，绑定由管理端签发的登记索引和该设备编号。登记索引只能访问 session。设备只可向自身 kid 和 clientId 的 `request` 主题发布，只可订阅对应的 `reply`。禁止终端使用通配符、跨设备 Client ID、向 reply 发布或订阅 request。不要把终端自报的名称直接作为授权依据。
- 主机使用独立服务账号，按上表四个 lane 分别订阅 `matrestra/v1/+/+/{lane}/request`，只允许向对应 reply 发布。确保 Broker 对通配订阅和实际交付都校验权限。平台另行验证 kid、签名、操作所属 lane、连接、会话与代次。
- 收发统一使用 QoS 1，retain 关闭。订阅设置 Retain Handling 2、Retain As Published 和 No Local，拒收低 QoS 或保留消息。只在匹配的业务响应到达后更新客户端状态。PUBACK 不能证明设备执行成功。MQTT over WSS 遵守相同限制，不连接原生 `/device/v1/stream`。

```go
conn, err := mqtt.Dial(ctx, mqtt5.Config{
    URL: brokerURL, Username: deviceUser, Password: password, Roots: roots,
})
if err != nil { return err }
defer conn.Close()
client, err := terminal.New(savedIdentity, privateKey, conn.Exchange, nil)
if err != nil { return err }
return client.Connect(ctx)
```

示例使用 `sdk/terminal/mqtt` 和 `protocol/mqtt5`。一次连接只服务一个终端。Broker 重启后创建新的 Dial 与 Client，切勿从持久化消息队列重新执行旧动作。

## 断线之后

1. 关闭旧传输。按有上限的退避间隔建立新连接，使用同一密钥调用 Connect。新的挑战同时绑定传输连接与当前代次。成功后代次递增。旧连接不能接走新指令，迟到的关闭只影响原连接。
2. 商业软件必须重新心跳并取得有效席位。继续遵守 [心跳协议](device-v1.md) 的 10 秒请求超时和 60 秒默认周期。身份、商业或业务明确拒绝时停止对应操作，排查准入、能力或授权，禁止自动换通道重试。
3. 上报因响应丢失而需要重试时，复用原始业务编号、采样时间和内容，用新的签名信封。动作使用 [QueryAction 和持久执行记录](actions.md) 排查。已发出但没有结果的动作不得因重连重复执行。超时后保留未知结论，人工核对。
4. 暂停一种通道只阻止该通道继续处理业务。恢复后重新认证。查看设备会话、动作尝试和实际属性三处证据，避免把传输成功当成执行成功。

## 管理诊断

设备接入详情按当前代次显示通道、最近业务通信、断开和空闲截止时间。WSS 会记录连接关闭，MQTT 桥接可用仅表示主机侧通道状态，终端以最近签名业务为准。投递按本次会话最近一次有效进展显示已发出、已接收或已收到结果。空轮询和查询不会覆盖记录。结果回执不保证执行成功，动作详情和实际属性须按各自权限核对。身份页不会展示指令内容、操作号、尝试号、连接号或 Broker 凭据。

## 联调

```sh
go test -count=1 ./internal/modules/wss/http
go test -count=1 -tags wss ./internal/host -run '^TestWSS'
go test -count=1 -tags mqtt ./internal/host -run '^TestMQTT'
go test -count=1 -tags complete ./internal/host -run '^TestHTTPS|^TestWSS|^TestMQTT'
```
