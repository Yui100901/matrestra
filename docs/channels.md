# 设备通道与断网恢复

每个终端只需选择一种通道。登记、激活、心跳、上报和动作都使用[设备协议 v1](device-v1.md)。设备持有自己的私钥，平台保存公钥。切换通道时保留设备编号、密钥版本、能力版本及未对账操作号。不要复制短期会话、挑战或商业宽限窗口。

## HTTPS 与原生 WSS

| 构建标签 | 前端 | 终端入口 |
| --- | --- | --- |
| `sensors` | `npm run build:sensors` | `terminal.NewHTTPS` |
| `wss` | `npm run build:wss` | `wss.Dial` |
| `complete` | `npm run build:complete` | 可单独启用各通道 |

这两个入站适配器共享独立的设备 TLS 监听地址和证书。按 [HTTPS 说明](device-v1.md) 设置 `--device-listen`、`--device-cert`、`--device-key` 并完成迁移。在模块页启用目录、节点、身份和所需通道。普通观测与动作分别启用 telemetry 与 actions。单装 WSS 时没有 HTTPS 交换路径。管理登录凭据不应出现在设备端口。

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

## 断线之后

1. 关闭旧传输。按有上限的退避间隔建立新连接，使用同一密钥调用 Connect。新的挑战同时绑定传输连接与当前代次。成功后代次递增。旧连接不能接走新指令，迟到的关闭只影响原连接。
2. 商业软件必须重新心跳并取得有效席位。继续遵守 [心跳协议](device-v1.md) 的 10 秒请求超时和 60 秒默认周期。身份、商业或业务明确拒绝时停止对应操作，排查准入、能力或授权，禁止自动换通道重试。
3. 上报因响应丢失而需要重试时，复用原始业务编号、采样时间和内容，用新的签名信封。动作使用 [QueryAction 和持久执行记录](actions.md) 排查。已发出但没有结果的动作不得因重连重复执行。超时后保留未知结论，人工核对。
4. 暂停一种通道只阻止该通道继续处理业务。恢复后重新认证。查看设备会话、动作尝试和实际属性三处证据，避免把传输成功当成执行成功。

## 联调

```sh
go test -count=1 ./internal/modules/wss/http
go test -count=1 -tags wss ./internal/host -run '^TestWSS'
go test -count=1 -tags complete ./internal/host -run '^TestHTTPS|^TestWSS'
```
