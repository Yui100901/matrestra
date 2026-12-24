# P5 设备、场景和控制端验收

本页覆盖[总工单 #1](https://github.com/Yui100901/matrestra/issues/1) 的八项 P5 工单。逐次安装的源提交、构建 SHA-256、模块清单、输入、预期、实际结果、脱敏关联和清理情况见[逐项记录](verification/p5.json)。这里的 D1、D2、A1 是[验收用例](../testdata/acceptance/scenarios.tsv)编号。

## 最短复跑路径

本次使用 Go 1.27.5、Python 3.12、Node.js 24、npm、OpenSSL 和 Chromium。将 `CHROME` 指向本机浏览器，保留回环网络。在 Windows 使用包含 OpenSSL 的 PATH。首次获取公开依赖或安装浏览器需要网络。无需现成数据库、外部 Broker、客户设备或原系统。

在仓库根目录运行下面的命令。若只复跑十室，执行两条 `TestOpenTenRooms` 命令即可。测试自动生成临时密钥、设备会话和本地证书，时间阈值由受控时钟推进。

```sh
python -X utf8 -B tools/acceptance.py
python -X utf8 -B tools/packages.py --p5
go test -count=1 -tags rooms -v -run '^TestOpenTenRooms$' ./internal/host
go test -count=1 -tags complete -v -run '^TestOpenTenRooms$' ./internal/host
go test -count=1 -tags sensors -v -run '^TestHTTPSObservation|^TestHTTPSActions' ./internal/host
go test -count=1 -tags iot -v -run '^TestWSS|^TestMQTT|^TestBatch' ./internal/host
go test -count=1 -tags complete -v -run '^TestHTTPSObservation|^TestHTTPSActions|^TestWSS|^TestMQTT|^TestBatch' ./internal/host
go test -count=1 ./sdk/control ./examples/tablet ./internal/modules/clients/http
```

`tools/acceptance.py` 只输出无凭据的合成输入和空记录。实际通过与否由测试断言确定。`tools/packages.py --p5` 在七种组合中依次核对可执行文件、页面、依赖、数据库、迁移和启动权限。Windows 需用带控制台的终端，以便向独立进程组发出正常退出信号。不加 `--p5` 时仍检查全部组合。

要定位延迟、撤权和游标问题，可在 `rooms` 或 `complete` 中按 `^TestScene|^TestOpen|^TestClient` 运行全部场景和应用用例。装有支持的 C 工具链时，可加 `-race -timeout 18m` 复跑十室。单独的 `-tags wss` 和 `-tags mqtt` 分别使用 `^TestWSS` 和 `^TestMQTT`。

使用新的工作目录，确保所选组合的 `dist-*` 中没有上一次构建的文件。若出现 `unreferenced asset`，用空输出目录重新构建，参阅[构建检查](web.md)。从仓库根目录进入 `web`。浏览器测试自行构建对应 Go 可执行文件，须先移除指向其他构建的 `MATRESTRA_BIN` 环境覆盖。每项使用不同的数据目录和端口。

```sh
cd web
npm ci --no-audit --no-fund
npm run build:sensors
npm run build:iot
npm run build:flows
npm run build:rooms
npm run build:complete
node tests/asset-files.test.mjs
npm run test:telemetry
npm run test:actions
npm run test:batches
npm run test:device-complete
npm run test:scenes
npm run test:clients
npm run test:oauth
npm run test:rooms
```

[平板示例](clients.md)也可在自备的隔离环境中手动试用。调用者先核实平台、应用、实例和字段，公开协议见[操作与订阅](open.md)及 [OpenAPI](openapi.json)。不要把回环启动地址、授权码、令牌或设备凭据写入证据。

## D1 可信样本、告警和通知

- [上报与观测](telemetry.md)使用显式免许可的探头。`sensors` 没有产品、许可或图引擎。`complete` 用独立空库，只启用同一子集。受限能力另在有许可的完整安装中检查，不能从普通探头继承权限。
- 真实 HTTPS 上报亮度 35%，另记期望值 60%。在报回 60% 之前，两个数值并列且仍待确认。重复、过期、乱序、保留和低质量读数不得覆盖可信值。事件只读用户看不到属性和订阅控制。
- `TestHTTPSObservationAlarmCycles` 在第 59 秒和第 60 秒分别检查告警。连续高温不重复。28 ℃ 维持，27 ℃ 复位。第二个周期验证过期暂停、恢复供数、通知去重和已读隔离。浏览器用较短窗口验证界面，60 秒边界以受控时钟用例核对。

## D2 设备回执和群控

- [单控](actions.md)独立展示接收、业务结果和属性确认。发送前重验授权、身份、路由和商业权益。模拟丢失回执后保留未知状态，迟到结果单列。核实前不得重放。
- [三通道](channels.md)用临时证书和真实回环连接，MQTT 5 使用进程内测试 Broker。`TestMQTTThreeChannelsSharedObservationsAndActions` 让同一终端依次经过 MQTT、原生 WSS 和 HTTPS。相同样本与事件沿用同一记录，三条独立业务动作各自收到两次成功回执，每条均只有一次成功结算审计。换代后旧回执被拒，原操作仍可查。`complete` 额外验证同一商业实例换通道、MQTT over WSS 与席位释放。
- [群控](batches.md)冻结组快照。`TestBatchMixedSettlementAndSafeRetry` 将 HTTPS、WSS、MQTT 各一台和一台离线灯纳入同一组，预期成功、失败、不明、跳过各一项。仅明确失败且可安全重试的目标取得新操作 ID，原记录保留关联。浏览器用两个在线 HTTPS 终端和一个离线终端，分别在发送前和发送后强制终止临时宿主，从同库恢复后核对已发不重发、阈值、权限和安全重试。

## A1 十室联动与应用隔离

[十室夹具](../internal/host/ten_rooms_fixture_test.go)用 `room-01` 至 `room-10`，每间绑定探头、主灯、两盏辅灯和风机。初始共 50 个节点，`side-b-01` 离线。所有实例共享一张不可变规则图。模板的设备角色与 IAM 人员角色各自授权。

| 入口 | 授权和输入 | 断言 |
| --- | --- | --- |
| 温控 | `RESOURCE_EVENT` 专用。首轮温度依次为 31、30、其余八间 27 ℃ | 只有第一间达到持续条件。高于 30 ℃ 满 60 秒开，低于 28 ℃ 关。两轮各开关一次，其他九间无风机调用 |
| 平板 | 仅第一间，可读主灯和温度，订阅温控。会议模式预设主灯 65%、辅灯 30%，单次调光上限 70% | 71% 拒绝。62% 重提不重复发送，同键改参返回 409。换房、冒充事件、借结果 ID 均拒绝 |
| 墙面屏 | 仅第二间，可读主灯，单次调光上限 40% | 35% 成功。41%、会议模式、订阅和第一间数据均拒绝。第一间撤权不影响第二间 |
| 撤权和换灯 | 主灯已接收，首盏辅灯仍排队时撤权。再替换第一间主灯 | 订阅关闭，旧令牌和旧游标无法恢复访问。辅灯被阻止，主灯超时保持不明，迟到成功单列。只更新第一间绑定和操作版本，重新授权后仅新主灯收到 52% |

[浏览器联测](../web/tests/rooms.mjs)另起实际主机与独立的 Go 平板进程，单独复现第一间的灯组。访客在平台完成授权。先确认主灯，等待页面同时显示第一盏辅灯已接收、第二盏离线，再补首盏辅灯回执。综合为部分成功。然后执行第 2 版单次调光，展开上次逐台结果。最后在排队时撤权并检查两台均无指令。十室时钟、双应用和换灯断言由 Go 集成用例执行，浏览器覆盖真实回调、表单、授权目录和进度显示。

## 实测范围和结果

2026-12-24，以 [1f35116](https://github.com/Yui100901/matrestra/commit/1f351167bfe754fed626c8f91dd6e6b3491da2ba) 为业务验收源。实际使用 Windows 10 19045 x64、Go 1.27.5、Python 3.12.4、Node.js 24.13.0、npm 11.6.2 和 Chrome 159.0.8154.113。浏览器通过本地 HTTP 访问隔离的控制台，设备使用单独的回环 TLS 连接。测试签名、回调、设备请求和数据库均为本次创建。

| 场景 | 精简包，编入 / 启用 | 全量包，编入 / 启用 | 对照结果 |
| --- | --- | --- | --- |
| D1 | `sensors` 10 / 9 | `complete` 26 / 9 | 五次告警状态变化。期望与上报先并列，收到新样本后才确认 |
| D2 单控 | `sensors` 10 / 10 | `complete` 26 / 10 | 受理、接收、业务回执、状态确认分开。未知结果保留并可核查 |
| D2 群控 | `iot` 16 / 11 | `complete` 26 / 11 | 恢复两次，发送后无重发。混合组四类结果各一项 |
| A1 | `rooms` 17 / 15 | `complete` 26 / 15 | 十室 39.68 秒和 51.07 秒。第一间两开两关。平板可见离线、延迟和部分成功 |

编入和启用数来自浏览器实际连接的安装，包含 `platform` 和 `iam`。每对安装启用的模块 ID 逐项相同。Go 宿主用例另建独立库，在各自的测试装配中核对三通道、商业权益、规则图与撤权。群控页面使用 HTTPS，跨协议结论来自回环集成测试。十室计时为单次用例墙钟耗时，包含创建和清理。

- `go mod verify`、`go generate ./api ./internal/host`、`sqlc generate`（1.31.1）、`gofmt`、`go vet ./...` 和 `go test -count=1 ./...` 通过。生成文件无差异。七种 P5 组合和 `iot,capacity` 另跑 `go vet`。公开示例无服务端内部依赖，OpenAPI 文件结构检查和 TypeScript 类型检查通过。
- 用 [CI 构建清单](../tools/check-web.sh) 的 20 条构建命令产出 22 份前端包。[产物检查](../web/tests/assemblies.mjs)逐包比对 223 条接口路径和模块标识，均与清单相符。在 [1e8b317](https://github.com/Yui100901/matrestra/commit/1e8b317917d5d8ea3cf990aab2e96180c019aeb5) 的另一个空目录重跑以上构建、资产引用、公开探头向量和 P5 浏览器用例，均通过。
- 用 `go test -c -trimpath` 编译七个宿主测试程序，按模块筛选执行。`sensors` 11、`iot` 36、`rooms` 27、`complete` 69、`flows` 16、`wss` 1、`mqtt` 4，合计 164 个顶层测试通过，无跳过。相同用例在多个组合中分别计次。另以 `-race -count=3` 检查 SDK、平板和相关模块，10 个含用例的包通过。另在 `complete` 中对 12 项涉及 Broker 重启、跨通道、群控恢复、授权、事件续读和控制端 SDK 的集成用例运行 `-race`，耗时 254.179 秒，全部通过。再用 `-race -shuffle=330024` 改变 17 项独立用例的执行顺序，覆盖许可失效、会话恢复、在途撤权和跨轮重试，耗时 290.552 秒，全部通过。
- 在 [789f52f](https://github.com/Yui100901/matrestra/commit/789f52f3f6e43730233513671ba558093f2489d3) 添加 Windows 本地复跑入口。`tools/packages.py --p5` 检查七种组合，默认入口检查全部 22 种组合。两次均通过。`tools/smoke.py` 另核对了空库初始化、登录、正常退出、备份、恢复后冻结和旧会话失效。
- 额外的 `TestBatchCapacity` 测试程序按 `iot,capacity` 编译，SHA-256 为 `5ede34c08ad8a5454fd38f7bd27a998cd0bfc7aeaef03b2586ce8fe4a69f2456`。等价复跑命令为 `go test -count=1 -timeout 18m -tags iot,capacity -run '^TestBatchCapacity$' -v ./internal/host`。本次耗时 99.59 秒。通过回环 TLS 登记 500 个不同的合成终端，以 5 和 500 为每批上限。第二轮在同一批内逐步排入 500 个目标。两轮均在取指前停止，每轮跳过 500 项、实际下发 0 项。此项只验证大组预览、调度和停止。

## 调试中发现的问题

| 失败现象 | 修正与复验 |
| --- | --- |
| #153 的初次检查中，临时 MQTT Broker 退出时卡住 | [e3cef9b](https://github.com/Yui100901/matrestra/commit/e3cef9b) 先取得连接快照再关闭。并发退出、回环收发、竞态检测及 CI 复跑通过 |
| #163 的架构检查拒绝事件查询用到的 `json_each` | [c3d7bb0](https://github.com/Yui100901/matrestra/commit/c3d7bb0) 改为在已授权主题上分别按索引取最早记录。补充交错事件续读测试。架构检查及 CI 复跑通过 |
| Windows 首次运行十室竞态检测，三灯调用收到 HTTP 500，预期 202 | 单室复现观察到重复解析，耗时约 2.82 秒，接近 3 秒写入时限。[9db09fe](https://github.com/Yui100901/matrestra/commit/9db09fe45d208bc7de6c9b87f3b97ea150fa4f7c) 在同一写事务中复用相同空间、实例、操作和版本的 APP 绑定，仍逐项检查调用人、参数、时限和送达资格。保留原时限。单室复测约 1.29 秒。`complete` 下 `TestClientDeliveryResolvesTokenAgain` 和 `TestOpenTenRooms` 均通过竞态检测，后者 353.92 秒 |
| 本机重复构建时，旧的资源文件仍在输出目录，导致摘要包含历史文件 | 在空工作目录重新安装依赖、构建并复跑全部八条记录，采用本轮的程序和页面摘要。[1e8b317](https://github.com/Yui100901/matrestra/commit/1e8b317917d5d8ea3cf990aab2e96180c019aeb5) 增加从入口追溯资源的检查。实测会拒绝残留文件和缺失的引用，22 份干净产物均通过 |

## 复核与清理

1. 在[记录](verification/p5.json)中按 `case`、`configuration` 和提交号选取一次安装。`build` 下的组合名对应宿主包，`host-*.test.exe` 对应 Go 集成测试程序，`tablet.exe` 是平板示例。`dist-*` 的摘要按[浏览器脚本](../web/tests/runtime.mjs)计算，将 `index.html` 和 `assets` 中的相对路径排序，将每个文件的 SHA-256 小写十六进制摘要、两个空格、相对路径和换行拼成一行，再对完整清单计算 SHA-256。已对照四个 Go 测试程序，重新编译四个宿主和 Go 平板示例，并从页面目录重新计算八条记录的摘要。所有比对均一致。不同工作目录的换行设置会影响嵌入文件的字节，跨平台复跑要记录各自的摘要。
2. 对照同一条 `trace` 内的事件、应用、实际授权主体、授权人、调用、运行与逐台操作号。设备确认与业务回执分别核查。浏览器与 Go 夹具各有独立的记录，新一次运行会生成新 ID。单动作可无图运行号。跨库或跨次运行不能按同名房间拼接证据。
3. 十室结束时停用两个应用，核对活跃授权、会话、审批、锁和场景并发占用清零。一个不明结果保留至临时库回收。浏览器关闭控制端、宿主和回环连接，回收一次性身份、证书与数据目录。核查后的本地截图已删除。手工运行的示例应先撤销授权，再关闭示例和服务，只清理本次创建的目录。

**未测范围**　没有使用现场服务器、实体平板、客户灯具、外部生产 Broker 或第三方通知。两次恢复演练强制终止临时宿主进程，物理断电、磁盘损坏、跨机故障和真实设备执行效果均未验证。未运行 #49、#50 规定的混合负载和长稳测试。本页不作发布、生产切换或吞吐量承诺。

## 工单、PR 和 GitHub Actions

下表按依赖列出已合入的实现。每项 CI 链接指向对应功能分支提交通过的 Verify 工作流。两项检查分别执行 [主机检查](../tools/check.sh) 和 [浏览器检查](../tools/check-web.sh)。本页与逐项记录随 [#33](https://github.com/Yui100901/matrestra/issues/33) 的验收 PR 合入，最终工作流见该 PR 的 Checks。

| 工单 | 内容 | PR 与验证 |
| --- | --- | --- |
| [#21](https://github.com/Yui100901/matrestra/issues/21) | 观测、告警、通知与界面 | [#130](https://github.com/Yui100901/matrestra/pull/130) [CI](https://github.com/Yui100901/matrestra/actions/runs/51526422269) · [#131](https://github.com/Yui100901/matrestra/pull/131) [CI](https://github.com/Yui100901/matrestra/actions/runs/51530416507) · [#135](https://github.com/Yui100901/matrestra/pull/135) [CI](https://github.com/Yui100901/matrestra/actions/runs/51531860099) · [#136](https://github.com/Yui100901/matrestra/pull/136) [CI](https://github.com/Yui100901/matrestra/actions/runs/51533764474) |
| [#22](https://github.com/Yui100901/matrestra/issues/22) | 协议、单控和状态确认 | [#137](https://github.com/Yui100901/matrestra/pull/137) [CI](https://github.com/Yui100901/matrestra/actions/runs/51535415406) · [#138](https://github.com/Yui100901/matrestra/pull/138) [CI](https://github.com/Yui100901/matrestra/actions/runs/51538011710) · [#141](https://github.com/Yui100901/matrestra/pull/141) [CI](https://github.com/Yui100901/matrestra/actions/runs/51539596625) |
| [#23](https://github.com/Yui100901/matrestra/issues/23) | 原生 WSS、MQTT 5 和三通道对照 | [#143](https://github.com/Yui100901/matrestra/pull/143) [CI](https://github.com/Yui100901/matrestra/actions/runs/51541214399) · [#145](https://github.com/Yui100901/matrestra/pull/145) [CI](https://github.com/Yui100901/matrestra/actions/runs/51543124715) · [#147](https://github.com/Yui100901/matrestra/pull/147) [CI](https://github.com/Yui100901/matrestra/actions/runs/51545597505) |
| [#24](https://github.com/Yui100901/matrestra/issues/24) | 快照、审批、恢复与大组停止 | [#149](https://github.com/Yui100901/matrestra/pull/149) [CI](https://github.com/Yui100901/matrestra/actions/runs/51548514579) · [#152](https://github.com/Yui100901/matrestra/pull/152) [CI](https://github.com/Yui100901/matrestra/actions/runs/51550438570) · [#153](https://github.com/Yui100901/matrestra/pull/153) [CI](https://github.com/Yui100901/matrestra/actions/runs/51555329500) |
| [#30](https://github.com/Yui100901/matrestra/issues/30) | 固定图版本、实例、调用与管理页 | [#155](https://github.com/Yui100901/matrestra/pull/155) [CI](https://github.com/Yui100901/matrestra/actions/runs/51570505400) · [#156](https://github.com/Yui100901/matrestra/pull/156) [CI](https://github.com/Yui100901/matrestra/actions/runs/51572383785) · [#157](https://github.com/Yui100901/matrestra/pull/157) [CI](https://github.com/Yui100901/matrestra/actions/runs/51574190280) · [#158](https://github.com/Yui100901/matrestra/pull/158) [CI](https://github.com/Yui100901/matrestra/actions/runs/51576071542) |
| [#31](https://github.com/Yui100901/matrestra/issues/31) | 登记、用户委托、机器授权和撤销 | [#159](https://github.com/Yui100901/matrestra/pull/159) [CI](https://github.com/Yui100901/matrestra/actions/runs/51577943403) · [#160](https://github.com/Yui100901/matrestra/pull/160) [CI](https://github.com/Yui100901/matrestra/actions/runs/51580013951) · [#161](https://github.com/Yui100901/matrestra/pull/161) [CI](https://github.com/Yui100901/matrestra/actions/runs/51581865704) |
| [#32](https://github.com/Yui100901/matrestra/issues/32) | 操作、属性、事件、SDK 与 OpenAPI | [#162](https://github.com/Yui100901/matrestra/pull/162) [CI](https://github.com/Yui100901/matrestra/actions/runs/51584066660) · [#163](https://github.com/Yui100901/matrestra/pull/163) [CI](https://github.com/Yui100901/matrestra/actions/runs/51587499812) · [#164](https://github.com/Yui100901/matrestra/pull/164) [CI](https://github.com/Yui100901/matrestra/actions/runs/51589402230) |
| [#33](https://github.com/Yui100901/matrestra/issues/33) | 十室夹具与最小平板 | [#165](https://github.com/Yui100901/matrestra/pull/165) [CI](https://github.com/Yui100901/matrestra/actions/runs/51591330522) · [#166](https://github.com/Yui100901/matrestra/pull/166) [CI](https://github.com/Yui100901/matrestra/actions/runs/51593317654) |
