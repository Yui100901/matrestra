# Noetic Atlas 质量模块接入

本示例用于[隔离模拟](../../docs/pilot-completion.md)。产品的引导代码在 `buildApp` 返回后、调用 `ready`、`inject` 或 `listen` 前安装钩子。监听前任何初始化失败都应停止启动并关闭已创建的资源。不要把登记、激活、续期或断开入口暴露给浏览器。

1. 从 [licensing.mjs](licensing.mjs) 导入 `features` 和 `attachLicensing`。将功能清单发布到测试产品，受限权益使用 `pro`，启用并发席位，关闭离线宽限。
2. 使用 `openTerminal({ binary, origin, ca })` 启动[私有管道](terminal.mjs)。参数为可信 Go 客户端绝对路径、HTTPS 源和测试中心 CA 证书绝对路径。每个安装独立进程。登记其 `publicKey`，把设备与对应产品版本关联。一次性登记信息、许可密钥和会话不得进入命令行、日志或工单。
3. 调用 `const gate = attachLicensing(app, terminal)`。按顺序等待 `gate.enroll(enrollment)`、`gate.connect()`。联机后已登记的免费能力可用。商业功能由用户输入一次 Key。安装程序先调用 `gate.activate(key)`，默认由新版终端生成请求号。需要跨进程核对时显式传入 `gate.activate(key, requestId)` 并妥善保留原请求号。要使用付费功能再调用 `gate.acquire()`。每一步核对返回的 `ok`。若满席，保留免费功能，待释放后显式重新申请。
4. 成功占席才启动 60 秒定时器。任何一次续席失败均停止定时器。原会话仍有效时，`renew()` 只更新会话，保留正在运行的定时器。重新认证用 `connect()`，它先停掉旧定时器，已排队的旧心跳也会失效。新会话或续席失败后，需要商业功能时须显式调用 `acquire()`。退出调用 `disconnect()`，服务关闭时钩子自动清理终端。连接中断时须按中心租约截止核对剩余占位。
5. 每条质量路由在处理前独立调用在线授权。拒绝时返回 403，无法确认时返回 503。非 HTTP 工作进程必须把每一批处理放入 `await gate.runScan(processBatch)`。不得凭任务创建时的授权连续处理后续批次。见[直接请求和中途撤权用例](../../web/tests/atlas-licensing.mjs)。

## 显示本机订阅

受信任的安装代码可以用 `const { code, subscription } = await gate.subscription()` 查询本机订阅。先更新授权中心和 Go 终端。旧服务可能返回 `unsupported_operation`。查询进入原有有序队列，不需要 Key 或请求号，不申请席位，也不新增浏览器接口。不要绕过接入层直接并发调用终端管道。

- 只有 `code === 'ok'` 时才显示期限、权益、绑定和并发上限、当前会话占席截止。返回对象不含设备、安装、绑定和会话标识。满席可见有效订阅，`seatUntil` 为 0 表示本会话没有席位。时间和额度见[设备订阅字段](../../docs/device-v1.md#客户端查看自己的订阅)。
- 查询确认已失去席位或权限时会停止旧心跳。用户再次需要付费功能时显式调用 `acquire()`。订阅信息不用于替代在线鉴权。
- 失败时只返回状态码。未知回执、终端中断或关闭过程都不回传旧数据。订阅回执单独使用设备控制消息的 16 KiB 上限，以覆盖 128 项权益，其余终端回复仍限 4 KiB。

示例的设备私钥仅保留在进程内。许可中心重启演练保留了模拟终端进程。另有 [SDK 冷启动用例](../../internal/host/https_cutover_test.go)从测试夹具恢复设备身份和绑定，并重新认证和申请席位。正式交付还需核对产品自身的安全存储、安装重启与重装、签名交付包、在用旧系统的拒绝证据、客户合同和回退窗口，集中记录到 [#337](https://github.com/Yui100901/matrestra/issues/337)。转入规则见[商业许可](../../docs/licenses.md)。
