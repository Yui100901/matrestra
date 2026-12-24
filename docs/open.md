# 控制端业务接口 v1

先按[接入指南](clients.md)取得单个实例的短期令牌。接口契约见 [OpenAPI 3.1.1](openapi.json)，Go 客户端见 [sdk/control](../sdk/control)，公开消息结构见 [protocol/control](../protocol/control)。以下示例的标识符和数值都是合成数据。

## 最短调用路径

- 服务地址使用受信任的 HTTPS 源。本机可用带端口的回环 HTTP。业务请求仅带一个 `Authorization: Bearer <短期令牌>`，不传查询参数，不依赖管理端登录状态。不要把敏感信息写进查询串、幂等键或日志。
- 令牌对应的授权只覆盖一间房。先取目录，再按明确版本提交。操作键、输入范围、单位和输出字段由项目发布与应用授权共同约束。目录为空时该实例没有可调用入口。
- 提交前持久化一次业务意图的幂等键、版本和参数。收到受理响应后保存调用 ID，单独查询进度。所有时间戳为 Unix 毫秒。

```http
GET /open/v1/instances/room_0000000000000001/operations HTTP/1.1
Host: control.example.org
Authorization: Bearer <短期令牌>
```

```json
{
  "instanceId": "room_0000000000000001",
  "operations": [{
    "key": "dim", "version": 2, "name": "单次调光", "timeoutSeconds": 10,
    "inputs": [{"key": "brightness", "type": "integer", "required": true, "unit": "%", "minimum": 0, "maximum": 70}],
    "outputs": []
  }]
}
```

请求体是单层输入对象，空参数用 `{}`。每次最多 16384 字节。重复键、嵌套对象、未知字段、越界值和错误类型均拒绝。路由与目标由实例绑定确定。控制端不能指定来源、设备、凭据、流程入口或下游调用。

```http
POST /open/v1/instances/room_0000000000000001/operations/dim/versions/2/invocations HTTP/1.1
Host: control.example.org
Authorization: Bearer <短期令牌>
Idempotency-Key: intent_0000000000000001
Content-Type: application/json

{"brightness":62}
```

```http
HTTP/1.1 202 Accepted
Location: /open/v1/invocations/invoke_0000000000000001
Content-Type: application/json; charset=utf-8

{"id":"invoke_0000000000000001","statusUrl":"/open/v1/invocations/invoke_0000000000000001","acceptedAt":1780000000000}
```

```http
GET /open/v1/invocations/invoke_0000000000000001 HTTP/1.1
Host: control.example.org
Authorization: Bearer <短期令牌>
```

```json
{
  "id": "invoke_0000000000000001", "instanceId": "room_0000000000000001",
  "key": "dim", "version": 2, "state": "success",
  "acceptedAt": 1780000000000, "deadline": 1780000010000, "finishedAt": 1780000003000,
  "outputs": {},
  "targets": [{
    "role": "lamp", "index": 1, "state": "succeeded",
    "sentAt": 1780000001000, "receivedAt": 1780000002000, "finishedAt": 1780000003000,
    "confirmation": "confirmed", "confirmedAt": 1780000004000
  }]
}
```

| 观察位置 | 含义和处理 |
| --- | --- |
| HTTP 202 | 调用已经持久化，尚不能据此确认设备送达。参见 [HTTP 202](https://www.rfc-editor.org/rfc/rfc9110.html#name-202-accepted) |
| 根调用 `running` | 执行或等待中。建议间隔 1 至 2 秒按 ID 查询 |
| 逐台 `pending / queued / sent / received` | 等待执行、排队、已发出、设备确认收到。以本实例角色和从 1 开始的序号区分目标 |
| 逐台 `skipped / blocked / cancelled` | 分支未选、设备离线、时限已过或下发前失权。核对 `reason`，不能据此断言其他目标均未执行 |
| 逐台 `succeeded / failed / unknown` | 业务回执成功、失败或结果不明。超时后的迟到结果单列 `lateOutcome`，不覆盖原判定 |
| `confirmation` | `none` 未设置属性确认，`pending` 等待设备上报，`confirmed` 已有匹配读数，`superseded` 后续指令替代。业务成功仍可能等待属性确认 |
| 根调用 `success / partial / failed / unknown` | 综合结果。仅返回已授权的根输出和根角色进度。内部图、其他项目及其子调用和设备身份均不公开 |

## 幂等与错误处理

服务按空间、应用、主体、实例、操作键与版本、幂等键定位调用。键为 1 到 128 个字符，可用字母、数字、下划线、冒号、点、波浪线和短横线。输入按已验证的标量值和字段名归一化后比较。只对新受理的调用扣一次总配额并计入滚动 60 秒窗口。取得同一授权的新令牌后，可以取回原调用。重新授予的范围不会继承旧结果。

```json
{"code":"conflict","requestId":"req_0000000000000001"}
```

| 状态 | 客户端处理 |
| --- | --- |
| 400 `invalid_request` | 修正版本、JSON、字段约束和请求头，切勿偷偷删改用户意图 |
| 401 `invalid_token` | 停用旧会话。核实令牌和授权状态，需要时重新登录或用有效机器凭据换取令牌 |
| 403 `permission_denied` | 停止读取或发送。核实应用、主体、授权、项目、实例、入口版本和当前绑定 |
| 409 `conflict` | 同一键异参或目标占用。核对之前的调用，勿用新键绕过同一意图 |
| 410 `resync_required` | 丢弃不可用游标，按下文重新建立订阅并读取快照 |
| 429 `rate_limited` | 按 `Retry-After` 秒数等待，再用原键和原参数尝试。订阅并发也受限 |
| 429 `quota_exhausted` | 授权配额已满，联系授权人。仍可重取原调用 |
| 网络中断或 5xx | 记录请求关联 ID。已知调用 ID 时查询状态，未拿到 202 时用原键、原版本和原输入有限重试。收到 `unknown` 时停止自动控制，转人工核实 |

## 属性与断线续读

先用 `GET /open/v1/events` 建立 SSE，在 `ready` 帧后再读取允许的属性。快照载入期间保留到达的事件，按需重新读取相关属性。只有属性权限时可以直接读快照。只有订阅权限时只接收变更通知。没有样本时质量为 `missing`、`sampledAt` 为 0、`stale` 为真且省略 `value`。数值 0 和布尔假都是有效读数。

```http
GET /open/v1/instances/room_0000000000000001/properties HTTP/1.1
Host: control.example.org
Authorization: Bearer <短期令牌>
```

```json
{"instanceId":"room_0000000000000001","properties":[{"role":"probe","index":1,"field":"property.temperature","value":31.5,"quality":"good","sampledAt":1780000000000,"stale":false}]}
```

断开后仅带最后一个已处理并保存的游标续读。使用能显式设置授权头的流式 HTTP 客户端，参见 [SSE 帧及续读规则](https://html.spec.whatwg.org/multipage/server-sent-events.html#server-sent-events)。

```http
GET /open/v1/events HTTP/1.1
Host: control.example.org
Authorization: Bearer <短期令牌>
Accept: text/event-stream
Last-Event-ID: cursor_0000000000000001
```

```text
id: cursor_0000000000000001
event: ready
data: {}

id: cursor_0000000000000002
event: change
data: {"role":"probe","index":1,"field":"property.temperature","kind":"sustained","at":1780000060000,"sampledAt":1780000000000,"stale":false}

```

- 新订阅从当前日志末尾开始。`change` 仅含角色、序号、字段及事件元数据。设备事件为 `event`，数值属性按已配置的阈值策略产生 `sustained`、`recovery`、`expired` 和 `fresh`。不会推送每条采样、原始设备载荷或调用结果。`keepalive` 不推进游标。
- 每份授权最多并行 4 条连接，单个服务实例最多 128 条。每次发送前及空闲轮询时复核授权。权限失效会断开连接。中断后重新检查身份，再用同一授权的有效令牌续读。按事件 ID 去重。
- 游标按授权绑定，保留最近 4096 个位置，每个位置自最近签发起有效 30 分钟。过期或未知游标返回 HTTP 410。若传输中发现策略切换导致旧事件不可重放，先发 `resync_required` 再结束。告知用户存在缺口，重新发起无游标订阅并刷新当前状态，勿把新快照当成完整历史。
- Go SDK 使用 `session.Subscribe(ctx, after)`，建立后可读取 `stream.Cursor()`。每次 `stream.Next()` 返回一条变更，成功处理后持久化新游标，退出时 `stream.Close()`。遇到 `control.ErrResync` 时显式重同步。

## 核对契约

```sh
go test ./protocol/control ./sdk/control ./internal/modules/clients/http
go test -tags rooms -count=1 ./internal/host -run '^TestOpen'
go test -tags complete -count=1 ./internal/host -run '^TestOpen'
```

自动测试对照 [OpenAPI 规范](https://spec.openapis.org/oas/v3.1.1.html)文件与实际挂载的方法和路径，检查响应结构的字段与必填性。可选使用 `python -m openapi_spec_validator docs/openapi.json` 检查规范格式。
