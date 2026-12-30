# 授权中心的最小 Go 客户端

这是一个临时软件实例。它只使用标准库、[设备协议 v1](../../protocol/device)和[公开 SDK](../../sdk/terminal)。设备私钥每次启动重新生成，进程退出后不保留身份、会话和宽限。实际应用应在操作系统安全存储中分别保管设备私钥、非秘密的身份与安装引用。禁止持久化本例的会话和离线许可。

## 从空库自动复跑

在仓库根准备 Go 1.27.5、Node.js 24 和 OpenSSL，运行以下命令。

```sh
cd web
npm ci
npm run test:license-client
```

该测试在临时目录构建新的 `license` 主程序和本示例，生成本次使用的实例密钥与回环 TLS 证书。仅通过公开接口初始化空间、分配角色、发布版本、登记节点、签发注册码与许可。测试启动真实子进程，在实际服务停机时核对受限宽限，随后重开同一数据库，核对会话、租约、主动断开和重连。所有临时实例和证书在结束后移除。无需预先运行旧系统或 Matrestra 服务。

## 让使用者只填写一个 Key

由受信任的安装程序或管理员先完成下方的设备登记和安装关联。软件负责连接、填写安装与版本标识、生成随机业务请求号。用户只输入商业 Key。不要让用户另填产品号、绑定号或请求号，也不要向设备分发管理端口令。未经登记的新安装仍需完成身份准入。

完成登记并连接后，可以只发 `{"op":"activate","key":"<仅安全交付>"}`。示例在进程内自动生成业务请求号。遇到断线等结果不明的情况，应先查询原绑定。程序只在内存中记录最近一笔结果未明的请求号、安装与版本标识和 Key 摘要，不保存明文 Key。重试时只有安装、版本和 Key 全部相同才沿用待核对的请求号。更换 Key 时自动生成新号。查询到原有绑定并不能证明新 Key 已激活。需要跨进程恢复时，由宿主程序自行生成并保存非秘密请求号，按下方完整示例传递 `requestId`。

用 `{"op":"subscription"}` 读取本安装的条款。也可在重连后单独发出该查询，不需要再传 Key。成功结果中的 `subscription` 包含状态、生效和到期、权益、绑定与并发上限、本次占席截止。示例会取回当前绑定供后续心跳使用。查询本身不占席。

建议把“订阅有效”和“正在占用席位”分开显示。例如并发 2 席已满时，第三台已绑定安装仍能查看到期日。等其他安装释放后由用户重新申请席位，无需重新激活。详见[查询字段和失败行为](../../docs/device-v1.md#客户端查看自己的订阅)。

## 集成顺序

先按[安装说明](../../docs/modules.md)准备授权中心和[独立设备入口](../../docs/device-v1.md)。构建并以私有管道连接标准输入输出，下面的地址和路径用于说明命令参数。

```sh
mkdir -p out
CGO_ENABLED=0 go build -trimpath -o out/license-client ./examples/license-client
out/license-client --origin https://127.0.0.1:7443 --ca ./certs/trusted-root.pem
```

一行一个 JSON 对象，顺序执行。请勿把真实凭据放入 shell 参数、命令历史、终端回显或日志。以下报文均已脱敏。管道示例见 [client-process.mjs](../../web/tests/client-process.mjs) 和 [license-client.mjs](../../web/tests/license-client.mjs)。

1. 读取首行的 `publicKey`。管理员在当前空间发布软件类型的第 1 版，新建节点，将此公钥固定到新身份并取得一次性注册码。在同一设备上登记已发布版本的安装。示例使用密钥版本 1，若选择人工准入，在 `pending` 后先通过审批。
2. 依次登记、连接和激活，再立即首跳。业务重试使用原请求号和原输入。SDK 为每次调用生成新消息号。

```json
{"op":"enroll","enrollment":{"space":"<空间标识>","typeId":"<类型标识>","code":"<一次性注册码>","software":{"installationId":"<安装标识>","releaseId":"<发布版本标识>"}}}
{"op":"connect"}
{"op":"activate","key":"<许可密钥>","requestId":"<本次业务随机标识>"}
{"op":"subscription"}
{"op":"heartbeat"}
{"op":"authorize","feature":{"key":"edit","capability":1}}
{"op":"renew"}
```

3. 以 `code` 判断结果。心跳成功时核对 `startedAt`、`refreshedAt`、`seatUntil`、`licenseUntil`。启用宽限才可能有 `graceUntil`。时间均为 Unix 毫秒。`renew` 仅更新设备会话。示例由测试进程逐次驱动，常驻应用可调用 `RunHeartbeat`，立即发送首跳并每 60 秒刷新。
4. 已登记的免费能力使用 `authorizeFree` 和相同的 `feature` 参数，仅携带安装与发布版本，不携带商业绑定。服务端仍会核对设备会话和产品声明。对 `licensed` 能力发这个请求会被拒绝。
5. 默认关闭宽限。产品端显式启用且标记了受限本地功能时，可以用 `--grace` 启动。已确认后实际失联时，发送 `{"op":"offline","feature":{"key":"edit","capability":1}}`，仅 `allowed=true` 允许这项本地操作。复联后重新心跳。高风险操作始终在线核验。
6. 发送 `{"op":"disconnect"}` 丢弃会话。再次使用时须 `connect` 重新完成挑战，然后 `heartbeat` 重新占位。结束输入会退出进程，正常退出前请先断开。

| 结果 | 处理 |
| --- | --- |
| ok | 读取当前操作结果。查询本地能力时还须判断 allowed |
| session_required、authentication_denied | 身份和准入仍有效时重新连接，封禁或吊销后停止重试 |
| binding_quota、seat_quota | 分别处理绑定和并发占用。不可把设备在线当作占位成功 |
| business_denied | 停止相应能力，检查安装、产品、功能、绑定、期限或版本 |
| unreachable | 服务失联。仅可另行查询已获准的受限本地功能 |
| invalid_message、unavailable | 不能推定成功，检查协议、证书或服务状态 |

其余协议错误和重试边界见[完整错误表](../../docs/device-v1.md)。输出仅选取公开标识、时限和状态，不输出私钥、注册码、许可密钥、会话引用或原始报文。
