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

## 事件、订阅和站内通知

`sensors` 和 `complete` 还编入两个可选模块。`events` 依赖节点和观测，`notices` 只依赖节点。两者可以分别启停。只使用设备上报时查询 `/telemetry/events` 即可。有订阅需求时启用 events，收件人需要站内消息时再启用 notices。

为数值属性配置上、下界和持续秒数。例如上界 30、下界 28、持续 60 秒。新规则从下一条可信上报开始。第一次高于上界时记录服务端时间，高温持续到截止时只产生一次 `sustained`。等于上界不能开始或延续计时，等于下界不能复位，严格低于下界产生 `recovery`。同一周期用 `cycle` 关联原始观测。

样本过期生成一次 `expired`，打断尚未满足的持续时间。下一次可信样本生成 `fresh`。已触发告警会保留到明确恢复，过期和数据恢复都不应重复启动设备。定时任务每秒检查到期窗口，调度滞后或重启后先核对新鲜期。停用模块时撤销窗口和订阅，重新启用后需要手工确认。设备节点变更、订阅来源撤销后也需要重新确认。

### 管理端接口

下列路径使用 POST 和当前登录会话，前缀为 `/api/v1`。请求和结果见[事件](../api/events.go)及[通知](../api/notices.go)。

| 路径 | 用途与授权 |
| --- | --- |
| `/events/board` | 传入节点 `id`，查询当前策略和本人订阅。要求 `events.read`。属性和事件字段分别要求 `telemetry.read`、`telemetry.events` |
| `/events/window` | 额外要求 `events.manage`。提交节点及修订、属性键、上下界、持续秒数、启停和当前策略修订。首次修订为 0 |
| `/events/follow` | 额外要求 `events.subscribe`。为自己订阅或退订，固定节点修订和 `property.temperature` 等单个字段，使用独立订阅修订 |
| `/events/feed` | 按节点和字段查看事件，`mine=true` 仅返回已投递给本人的事件并复核订阅权。`before` 续查，每页最多 50 项 |
| `/notices/list` | 要求该节点 `notices.read`，只返回本人站内通知。只包含索引、时间和事件类别，不拷贝样本值 |
| `/notices/read` | 按节点和通知 ID 标记本人已读。重复提交保留首次已读时间 |

直接事件和采样时发生的窗口变化随样本一起提交。定时器触发的变化与窗口状态一起提交。后台消费者再检查用户、节点修订和当时的授权来源。订阅不补投已经发生的消息。撤销后再授予等效权限，也不会自动恢复排队中的投递。无收件人时仍保留事件。没有第三方通知通道。

复跑上述 HTTPS 测试，`AlarmCycles` 和 `RevokedBeforeDelivery` 检查实际时间窗、周期、撤权及成员隔离，`NoInboxProvider` 在不安装通知模块的情况下持久化窗口，45 秒时重开数据库，按原截止时间触发。

### 可选的执行图

在 `complete` 中启用项目和执行图后，使用已发布的 `RESOURCE_EVENT` 入口。发布人将规则固定到同一项目、环境、引用、节点修订、能力版本及字段，用途为 `AUTOMATE`。来源填写 `events`。设备事件用 `event`，数值属性用 `sustained` 或 `recovery`。指定最大事件年龄和冷却时间。单独订阅站内消息不会启动执行图。

投递时检查规则所有者对该节点的 `events.read`、`events.subscribe`、对应的属性或设备事件读取权，以及项目订阅、自动化、目录与图执行权限。设备无法提交规则 ID 或指定运行者。过期、恢复供数、低质量、已被恢复取代的高温告警只保留记录，不触发运行。若同一事件再次投递，按规则与事件 ID 去重。

`TestHTTPSObservationTriggersLinkedRule` 通过真实项目引用和 HTTPS 上报验证上述路径，覆盖投递前恢复和撤权。`sensors` 包不链接图引擎。
