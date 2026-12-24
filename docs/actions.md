# 单设备动作与核对

## 安装和能力

使用 `sensors`、`wss`、`mqtt`、`iot` 或 `complete` 构建。启用 catalog、nodes、identity、actions 和已装配的[接入通道](channels.md)。批量执行见[群组控制](batches.md)。普通动作可在不启用遥测、执行图和商业模块的情况下运行。要核对回报，启用 [telemetry](telemetry.md)。受限动作还要在产品中登记同一版本的 `action.<键>` 受限功能，在有效安装上激活并通过心跳取得席位。预检和发出瞬间都按会话查找实际有效的席位，不会代替终端申请或续期。

在「节点类型」定义动作、输入、输出、风险和许可。调光可声明整数属性 `brightness`，单位 %，范围 0 到 100，给动作 `dim` 添加同键、同单位、同类型的必填输入，选择 `brightness` 为确认属性。保存期望值与发送指令是独立操作。

| 节点范围权限 | 能做什么 |
| --- | --- |
| `actions.read` | 查看动作能力、登记路由标签、历史和回执 |
| `actions.run` | 在可读节点预检并提交普通动作 |
| `actions.high` | 另行验证身份后确认高风险动作 |
| `actions.reconcile` | 另行验证身份后记录人工核对结果 |

## 控制台操作

在「设备动作」选择节点和动作能力。表单显示必填项、范围和单位。预检时核对节点、会话代次、通道、路由、许可、超时和确认属性。普通动作确认后受理，高风险动作还需要当次身份验证。

「操作记录」分列受理、投递、执行和状态确认。展开「投递与回执详情」可查看操作号、上级调用、版本、尝试号、输入、输出和确认样本。最近的在途操作可自动查询进度，也可手动刷新。若出现结果不明，自动刷新暂停。先核对现场证据，再登记结论。只读成员不能提交命令或记录核对结果。

## 管理会话

以下路径以前缀 `/api/v1/actions` 提供给已登录的管理会话。见 [请求定义](../api/actions.go) 及 [设备端约定](device-v1.md)。

1. `GET /nodes` 查看授权范围内的节点、能力、通道、代次及可用路由。`POST /preview` 预检动作。输入为与已发布字段一致的 JSON 对象文本。超时可取 1 到 3600 秒。端点留空表示由当前终端拉取。
2. 预览有效期三分钟。普通动作 `POST /apply` 只提交 `previewId`。高风险动作先通过 `POST /review` 提交同一预览号和身份验证，取得一次性确认票据后带 `token` 提交。预览和确认均不能选取新的执行目标。
3. 保存操作号。提交丢失响应时复用原 `previewId`，获得已受理的同一操作。新建预览代表新的意图。`POST /get` 按 `id` 查询，`POST /list` 按 `nodeId` 和 `before` 向前翻页。审计记录以操作号作为关联号。
4. 收到 `unknown` 时，先核对设备本地日志及实际状态。通过 `POST /check/review`、`POST /check` 对操作号和核对结论进行二次验证。`executed` 表示确认已执行，`not_executed` 表示确认未执行。不能确认时保持待核对。人工意见与设备事实分开存储。验证期间出现新的迟到证据必须重新核对。

调光预览的示例请求体如下。节点标识与修订取自上述节点查询。

```json
{"nodeId":"EXAMPLE_DEVICE_01","nodeRevision":1,"capability":1,"action":"dim","inputsJson":"{\"brightness\":60}","endpointId":"","timeoutSeconds":30}
```

## 处理顺序

- 受理时写入不可变快照、目标、待发任务和审计。单节点同时最多有一个在途或尚未核实的未知结果。身份、成员、授权来源、能力、路由、许可和席位变化均会阻断后续发出。
- `queued` 表示已受理，`sent` 表示指令可能已送出，`received` 表示传输或终端已确认送达。后两种状态都需要独立的业务回执。签名结果绑定当前设备身份、节点、操作号、尝试号和原会话代次。
- `succeeded` 和 `failed` 分别表示设备声明成功与失败。需确认属性时，成功后仍需同代次、同能力、发送后且值一致的可信回报。旧样本、保留消息、低质量和过期样本不能确认。下一次操作接管同一确认属性时，旧操作显示 `superseded`。
- 明确未发出时显示 `blocked` 或 `cancelled`。已发出后失去结果显示 `unknown`。迟到的业务结果追加为核对依据，不改变原终态。进程重启或重新连接都不会自动重发。停用 actions 取消排队项，已发出请求仍可由合法终端回报。

## 可选网关推送

默认仅提供设备主动拉取。部署时可为可信网关提供以下四个环境变量。配置不完整或证书无效时启动失败。

| 变量 | 内容 |
| --- | --- |
| `MATRESTRA_GATEWAYS` | 部署侧允许的 IP 与端口对，以逗号分隔。IPv6 地址带方括号 |
| `MATRESTRA_GATEWAY_CA` | 用于验证网关服务证书的 PEM 根证书路径 |
| `MATRESTRA_GATEWAY_CERT` | 主机对网关出示的客户端证书路径 |
| `MATRESTRA_GATEWAY_KEY` | 对应私钥路径，由服务进程在本机读取 |

在节点登记 HTTPS 端点并显式绑定 `action.<键>`。使用与证书 IP 标识匹配的地址，选择服务端签发的端点 ID。网关须验证平台客户端证书，按原始操作号去重。平台仅向已登记且被部署允许的地址发送 `POST /device/v1/action`，TLS 1.3，正文为 [Command](../protocol/device/action.go)。不接受调用者提供的主机、回调路径或重定向。响应 2xx 只确认送达，运行结果需终端经签名设备会话独立提交。

网关在建立连接前和发送前分别复核。握手失败未写入任何命令时，最多共尝试三次，间隔一秒、两秒，受截止时间约束。写入发送意图后，无论丢失进程、租约或响应都只查询与核对。

## 复跑

```sh
go test -count=1 ./protocol/device ./sdk/terminal ./internal/modules/nodes/domain
go test -count=1 -tags sensors ./internal/host -run '^TestHTTPSActions'
go test -count=1 -tags complete ./internal/host -run '^TestHTTPSActions'
(cd web && npm ci && npm run build:sensors && npm run test:actions)
```

用例使用独立临时数据库、临时证书、真实 HTTPS 设备和双向 TLS 网关。预连接失败与发出后失联通过受控适配器注入。两次关闭并重开数据库及 HTTPS 监听，分别检查原队列可恢复和已送达命令不重发。
