# 普通设备上报与查询

## 安装

在独立数据目录初始化 `sensors` 包或 `complete`，启用 catalog、nodes、identity、https、telemetry。配置[独立 HTTPS 入口与设备 v1](device-v1.md)，按[设备接入](devices.md)登记类型和节点、签发注册码并完成认证。精简包包含设备观测和接入，不编入产品、商业许可、执行图或项目。停用 telemetry 后禁止新增上报，原身份仍可续签。再次启用保留已有记录。

```sh
go build -tags sensors -trimpath -o matrestra ./cmd/matrestra
(cd web && npm ci && npm run build:sensors)
```

## 可信样本

- 每次上报只提交一个属性或一个完整事件。空间、设备、节点、能力版本和会话代次由接入服务解析。当前事务内验证类型、范围、时间、质量及许可。登记时不能通过普通报文字段替换身份。
- 同一空间和设备的观测号只对应一份内容。以新签名报文重试时仍复核权限，内容一致返回原记录，内容不同返回 `request_conflict`。签名原文重放由设备入口拦截。写入与消息消费同事务。业务拒绝不产生样本，存储异常可使用原业务号核实。
- 普通项无需商业绑定。受限项要求全量包启用 products 和 licenses，随观测提供有效绑定。按 `property.<键>` 或 `event.<键>` 和节点能力版本精确匹配受限特性，复核当前安装、授权、会话及相应席位。没有匹配授权或同名免费项均不放行。历史重取也不能绕过检查。
- 采样时间以 Unix 毫秒传入，未来时间拒绝。按当前节点类型和版本、属性或事件键维护可信顺序。每个代次内序号严格递增，换代后可从一开始，时间仍须晚于上次可信观测。过期、乱序、低质量、补报和保留消息保留原因，仅存历史。到达新鲜期截止毫秒即视为过期。
- 期望只记录意图，无设备写入。新采样时间须不早于设置时间，写入顺序晚于设置前最后的观测，仍新鲜且值一致才算已确认。期望的变更要求核对节点修订和上次期望修订。

## 管理接口

使用登录会话，按节点完整坐标授权。以下路径相对 `/api/v1/telemetry`，除列举节点为 GET 外均用 POST。类型见 [API](../api/telemetry.go)。

| 路径 | 权限 | 输入与用途 |
| --- | --- | --- |
| `/nodes` | `telemetry.read` 或 `telemetry.events` | 仅返回本人可读的节点，不含端点与凭据 |
| `/read` | `telemetry.read` | 按 `id` 读取属性定义、实际与期望、采样时间、质量和过期标记 |
| `/history` | `telemetry.history` | 按 `nodeId` 和可选 `key` 读取历史属性 |
| `/events` | `telemetry.events` | 按 `nodeId` 和可选 `key` 读取设备事件，无订阅也保留 |
| `/desire` | `telemetry.desire` | 提交 `nodeId`、`nodeRevision`、`key`、`revision` 和 `valueJson`，首次修订为 0 |

历史和事件按入库次序倒排，每页最多 50 项。下次以 `next` 作为 `before`，零表示结束。`valueJson` 为按定义验证的 JSON 文本。属性读权不授予历史、事件、日志、动作和身份管理权限。

## 隔离复跑

```sh
for tag in sensors complete; do
  go test -count=1 -tags "$tag" ./internal/host -run '^TestHTTPSObservation' -v
done
```

使用临时证书、回环 HTTPS、空 SQLite、独立成员和真实签名终端。检查重报、换代、过期、重启、权限隔离和亮度期望 60 与实际 35。全量包另测受限项在首跳前、首跳后与席位到期时的结果。测试结束关闭监听并回收临时目录。
