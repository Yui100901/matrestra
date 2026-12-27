# 控制端应用接入

适用于含 `clients` 的 `iot`、`flows`、`rooms` 和 `complete` 组合。启用项目、场景及其依赖，再启用控制端应用。应用登记、项目发布和实例授权分别管理。业务操作先按[场景指南](scenes.md)发布为 `APP` 入口。设备心跳、商业许可、管理端 cookie 均不能作为外部访问令牌。

## 先准备一个最小范围

1. 在「场景与操作」找到项目内的实例，记录绑定修订。确认只向应用开放需要的版本，例如 `meeting` 第 1 版。选定用于读取或订阅的角色字段。属性和事件可以单独授予。
2. 在「控制端应用」填写名称和类型。公共客户端填写完整的固定回调，同一空间内不能重复登记名称与回调都相同的公共客户端。机器应用绑定专用的 `application` 成员，每个机器成员只绑定一个应用。点击「保存」即定位到新应用，初始停用，无密钥或实例授权。机器应用先轮换密钥，再启用。
3. 在「授予实例范围」中选择主体、项目和实例，勾选操作版本、输入限制、输出字段、属性和订阅。无成员列表权限时填入成员 ID。设置起止时间、每分钟调用次数、总配额和超时秒数。预览后输入自己的登录密码，已绑定验证器时还需新的动态码，验证后确认执行。把应用 ID 和授权 ID 交给接入方。两者都是标识符。
4. 同一应用、主体和实例同时保留一份未撤销、未过期的授权。不同实例分开授予。修改范围时先核对影响，撤销旧授权，再分发新的授权 ID。每个令牌只对应一份授权。

| 职责 | 所需权限 |
| --- | --- |
| 查看应用 | 空间级 `clients.read` |
| 登记、启停、轮换密钥 | 分别增加 `clients.create`、`clients.manage`、`clients.keys` |
| 授予、撤销 | `clients.grant`。授予还需要 `scenes.share`、下列主体权限与对应的资源读取和订阅权限 |
| 受托人员或机器 | 项目 `projects.read`、实例 `scenes.read`。有操作、属性、订阅时分别增加 `scenes.run`、`scenes.observe`、`scenes.subscribe` |

先由成员管理员创建机器成员，由有权分配角色的另一名人员授予必要范围。机器成员不会获得人员登录或审批会话。只授予实际需要的项目和实例。绑定人、发布人、授权人以及使用者的权限都会参与复核。输入只能在发布范围内收紧，必填字段不可删，类型和单位不可变。每次最多选 16 个操作版本，各 32 项属性或订阅。速率为每分钟 1 至 6000 次，总配额为 1 至 10 亿次，时限为 1 至 3600 秒。

## 控制台与登记接口

在 `/console/clients?app=<应用ID>` 核对指定应用。同名的应用按 ID 与回调地址区分。链接不附带授权范围、密钥或身份凭证。链接参数重复或应用不可见时，返回应用列表重新选择。

管理接口位于 `/api/v1/clients`，均使用当前空间的登录会话。登记时向 `/apply` 提交 `change`，仅包含 `action=register` 与 `registration`。旧客户端显式传入登记票据时，服务端仍核对并消费该票据。其余动作先调用 `/preview` 核对影响，再根据操作获取一次性票据。

| 操作 | 向 `/review` 提交 | 后果 |
| --- | --- | --- |
| `enable`、`disable`、`revoke` | `change` | 启用、停用或撤销对应授权。取消确认不会改变现有会话 |
| `rotate`、`grant` | `change` 和 `proof` | 返回机器密钥或允许应用以受托主体身份访问实例，须验证本人 |

获取票据后向 `/apply` 提交同一 `change` 与 `token`。预览后若应用修订、授权或受影响会话发生变化，须重新核对。两类票据不能互换，撤权、换会话或更换应用后也不能继续使用。

## 手机与平板

登记自有 HTTPS 回调或应用专属的反向域名协议，例如 `com.example.room:/callback`。回环演示允许显式端口的 `127.0.0.1` 或 `[::1]`。所有地址逐字匹配，不使用通配、用户信息、查询、片段、模糊路径或动态端口。服务端请求使用 TLS，本机回环联调可用 HTTP。

在本机演示时，先登记 `http://127.0.0.1:7357/tablet/callback`，再从仓库根目录启动[公共客户端](../examples/tablet)。把尖括号内的内容替换为自己的标识符。

```sh
go run ./examples/tablet -origin https://control.example.org -app '<应用ID>' -grant '<授权ID>'
```

用系统浏览器打开终端输出的一次性本机链接，勿转发或录入日志。点击「前往授权」，仅在平台域名登录，核对应用、回调、项目、操作和字段后同意或拒绝。示例通过回环回调换码，短令牌只在 Go 进程内存中使用。选择「撤销本次会话」退出，再停止进程。切换端口时需同步调整登记地址和 `-port`。客户端不接收管理员密码、设备凭据或永久密钥。

### 在平板上查看灯组进度

仅验证登录时可使用上面的启动命令。要实际控制灯组，指定已授权的实例 ID。`-room` 仅用于本机显示，不能选择控制目标。

```sh
go run ./examples/tablet -origin https://control.example.org -app '<应用ID>' -grant '<授权ID>' -instance '<实例ID>' -room '东区一室'
```

- 示例只识别目录中无参数的 `meeting` 和仅有一个必填整数输入 `brightness` 的 `dim`。调光单位为 `%`，必须有上下限。每个操作取获准且符合约定的最高版本，显示版本号。授权范围与 0 至 100 取交集，使用最近的有效主灯读数作为表单默认值。若授权还包含 `front/property.brightness` 或 `probe/property.temperature`，显示首个对应角色的读数、时间和过期提示。
- 点击「启动会议模式」后按角色和序号观察灯组。一次调光使用「应用亮度」。平台受理后显示调用 ID，等待时每 1.5 秒只查进度。离线跳过、已接收、执行结果、属性确认和迟到回执分别显示。可点击「刷新状态」复查，最近四次历史快照可展开。
- 回应丢失时，只能用原请求重试。结果待核实或请求冲突时停止提交，管理员按调用 ID 在场景历史和审计中核对。撤权或到期后停止读取。幂等键、最近记录与令牌均只保留在当前示例进程的会话内。进程异常退出时，先在控制台检查原调用，再决定是否重新操作。正式客户端应按[业务接口指南](open.md)持久保存请求标识。
- 可以在没有任何现成应用和设备时运行 `npm run test:rooms`。先在 `web` 中完成 `npm ci`、`npm run build:rooms` 和 `npm run build:complete`，设置 `CHROME` 指向本机 Chromium。脚本创建两套独立临时服务和合成灯具，分别完成真实浏览器授权、部分成功、调光与撤权，再回收临时目录。

### 自建客户端

自建客户端可使用 [Go SDK](../sdk/control)。`Config.Begin(redirect)` 为每次尝试生成独立 state 和 verifier，在系统浏览器打开 `login.URL()`。操作系统交付完整回调后调用 `login.Complete(ctx, callback)`。不要记录完整 URL。回调状态不符时拒绝，用户拒绝或已兑换时销毁这次尝试。退出调用 `session.Revoke(ctx, "")`。

| 步骤 | 请求与结果 |
| --- | --- |
| 系统浏览器 | `GET /open/v1/oauth/authorize` 携带 `response_type=code`、`client_id`、`redirect_uri`、单个授权 ID 作为 `scope`、随机 `state`、`code_challenge_method=S256` 和 `code_challenge`。无效地址不重定向 |
| 交互确认 | 5 分钟内在平台完成。允许时回调携带 `code` 和原 `state`，拒绝为 `error=access_denied` 与原 `state` |
| 兑换 | `POST /open/v1/oauth/token`，表单字段 `grant_type=authorization_code`、`client_id`、`redirect_uri`、`code`、`code_verifier`。授权码最多 60 秒且仅成功消费一次 |
| 登出 | `POST /open/v1/oauth/revoke`，表单字段 `client_id` 和 `token`。成功返回 200 |

`state` 取 16 至 256 个 URL 非保留字符，`code_verifier` 取 43 至 128 个。使用校验值的 SHA-256 结果进行无填充 base64url 编码，得到 43 字符的挑战值。服务端采用 [go-oauth2/v4](https://pkg.go.dev/github.com/go-oauth2/oauth2/v4/manage)，客户端采用 [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2)。协议参考 [PKCE](https://www.rfc-editor.org/rfc/rfc7636.html)、[原生应用浏览器授权](https://www.rfc-editor.org/rfc/rfc8252.html) 和 [OAuth 安全实践](https://www.rfc-editor.org/rfc/rfc9700.html)。表中端点与时限为本项目约定。

## 服务端机器

密钥只在轮换成功时展示一次，立即存入接入方的秘密管理服务。通过受保护的标准输入向[机器示例](../examples/machine-client)提供一份 JSON 对象。四个字段为 `origin`、`appId`、`grantId`、`secret`。可用秘密管理工具的输出管道连接 `go run ./examples/machine-client`。示例读取至 EOF，最多 8192 字节，只打印到期时间和撤销结果。不要把密钥写入命令行、仓库、浏览器或工单。

- 自行集成时使用 `cfg.Machine(ctx, secret)`，或向同一个令牌端点提交 `grant_type=client_credentials`、`scope=<授权ID>`。使用 HTTP Basic，以应用 ID 为用户名、独立机器密钥为密码。禁止把主体、回调或人员密码放入表单。
- 登出调用 `session.Revoke(ctx, secret)`，或向撤销端点提交 `token` 并带相同 Basic 身份。服务端对不存在或不属于该应用的令牌也返回成功，防止通过撤销接口枚举令牌。参见[令牌撤销协议](https://www.rfc-editor.org/rfc/rfc7009.html)。

两类 POST 均使用 `application/x-www-form-urlencoded`。成功响应含 `access_token`、`token_type=Bearer`、`scope`、`expires_in`。有效期最多 900 秒，且不超过授权截止时间。没有刷新令牌。失败请核对回调、授权版本和当前权限。授权码兑换失败后重新发起授权，429 按 `Retry-After` 延迟重试。不要转发 OAuth 请求至其他主机。

令牌签发后，按[控制端业务接口](open.md)查询允许的操作、提交调用并接收事件通知。

## 撤销和核查

- 登记只需保存一次。启用、停用和撤销授权时，先核对具体应用和修订，再点击「确认执行」。取消不会改变应用。启用后仍需单独授予实例范围。只有轮换密钥和授予实例范围需要验证身份。
- 停用和撤销会列出将撤销的授权 ID。停用、撤销和轮换都会列出将失效的会话、待确认请求和授权码数量。确认期间如果授权或会话发生变化，请取消并重新核对。服务端在写入时再次核对权限、修订及实际影响。
- 撤销实例授权会终止其会话。机器密钥轮换立即终止该应用的旧会话，保留范围。新密钥部署完毕后重新取令牌。停用应用还会撤销所有授权并清除机器密钥，重新启用不会恢复旧授权。
- 撤销授权、成员失权、角色资源换绑或入口停用后，停止使用旧令牌。已下发动作需要继续核实回执，不能据此认定设备已恢复原状。重新授权前检查授权状态及绑定修订。
- 模块停用清除待确认请求和会话。恢复旧数据库时，恢复钩子会额外停用应用、清除密钥并撤销授权。核查后按登记后的流程重新启用。
- 在审计中用应用 ID、主体成员 ID、授权 ID、会话关联 ID 核对授权、兑换和退出。排查时保留必要的关联标识、状态和时间，过滤回调查询、令牌、请求头、密钥及表单。

## 本地验证

```sh
go test ./sdk/control ./internal/modules/clients/...
go test -count=1 -tags complete -run '^TestClient' ./internal/host
cd web
npm ci
npm run build:flows
npm run test:clients
npm run test:oauth
```

浏览器用例需要可用的 Chromium，可用 `CHROME` 指定路径。测试在临时目录创建应用、账户、主机和新客户端，退出后清理。
