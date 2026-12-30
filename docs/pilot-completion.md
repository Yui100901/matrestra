# 执行图与商业许可的模拟验收

[四项试点总览](https://github.com/Yui100901/matrestra/issues/306)按模拟结果结项。本文更新 [#303](https://github.com/Yui100901/matrestra/issues/303) 和 [#305](https://github.com/Yui100901/matrestra/issues/305) 的替代范围。交付包、客户台账、在用作业、真机、流量切换和现场回退统一在 [#337](https://github.com/Yui100901/matrestra/issues/337) 追加记录。模拟结果没有授权停用任何现网入口。

## 四条 veyops 路径

旧样本固定在 `82c347cb7f2eb77c7ed391a3223523b17ea15567`。详见 [#328 的逐步对照](https://github.com/Yui100901/matrestra/blob/811c3a3073088617dabaddc1fd92848df6ec77bd/docs/pilot-flows.md)。下表更新该轮尚需保留旧链的部分。每条路径只保留一方执行写入或发送通知。

| 路径 | 当前处理 | 已验证的边界与回退 |
| --- | --- | --- |
| 构建、发布和回滚 | 仓库锁和构建配置需改写。测试与生产均通过[执行图](production-releases.md)部署，生产另需执行权限和健康检查 | [#302](https://github.com/Yui100901/matrestra/issues/302) 验证 A/A → B/A 停批 → A/A。原件回滚没有第三次构建。回执不明先读回，禁止重复切换。 |
| 质量门禁和分流 | 条件、多路选择可直接替代。[安全构建](builds.md)需在配置和图两处明确开启重试 | 模拟 SSH 构建的退出码为 75、75、75、0。测试时钟分别推进 1、2、4 秒，只有最后一次生成 1 份产物。退出码 74、未授权、失租、取消和超时均无自动重发。停规则后核对各尝试再回切。 |
| 温度质量与告警 | 用 [telemetry.quality](graph-runtime.md) 分出缺失、异常、过期和正常。越限周期和恢复交由事件策略，设备指令交给场景或群控 | 60 秒时效和告警持续时长分别设置。保留消息不会让异常恢复正常。旧作业依赖瞬时阈值时，先核对持续时间和恢复阈值再切换。 |
| 日志筛查和通知 | 改写为 [logs.window](logs.md)，固定设备日志源修订、ERROR、overheat、90 秒、最多 3 条 | 同一事件的 3 次并发运行只有 1 条通知，另 2 次去重。静默结束不补旧记录。未同意、投递前撤权、修订改变时停止。512 条预算用完仍无法确定结果时明确失败。任意文件搜索和外部通知仍走原有受控通道。 |

[API 规则](graph-rules.md)沿用试算和实调两个入口。旧样本的模拟复跑在精简包、完整包各产生 6 条触发记录，分别是 3 次启动、1 次参数拒绝、1 次同键重放和 1 次异参冲突。试算不产生运行。以输入和运行号核对审计，审批仍独立。

## Noetic Atlas 产品接入

[集成代码](../integrations/noetic-atlas/licensing.mjs)装在 Noetic Atlas `de6f3ab0a88ede59479bfe5388da047693fa7cc3` 的 Fastify 服务内。每台模拟安装各自运行一份内存题库和一个 [Go 终端](../examples/license-client)。直接请求回环 HTTP 接口，终端通过 HTTPS 连接临时许可中心。没有改动产品仓库、读取用户题库或导入旧客户凭据。

- 免费能力为质量概览。GET 和 HEAD 仍要核验安装、版本和免费能力。其余 12 条质量接口按 Pro 计席，含任务创建、每批处理、取消、问题查看和批量处置。服务端按匹配到的路由决定能力，忽略客户端自报的功能或放行标记。
- 3 个安装绑定同一许可，2 席用满后第 3 端的受限接口全部拒绝。自动心跳每 60 秒续席。显式断开后第 3 端可申请。中心中断时不接受旧判定，恢复后重新联机核验。撤权时扫描停在第 1 条，续跑和取消均未改变存储，席位和绑定归零。跨产品、席位过期、并发争抢、续期、换机与吊销另见 [#322 的生命周期演练](https://github.com/Yui100901/matrestra/blob/d1d09018fcd259311241342c502086525482c8a4/docs/pilot-license.md)。
- [客户端冷启动模拟](../internal/host/https_cutover_test.go)另起一个 SDK 实例，只从测试夹具取得设备身份、设备私钥和绑定引用。新实例没有旧会话或离线授权。重新认证后旧实例失效，第三端可以先取得空出的席位，新实例仍要等席位释放。全程最多占用 2 席，3 个绑定和原许可截止不变。正式安装的密钥持久化留待现场。
- [会话与续席回归](../integrations/noetic-atlas/licensing.test.mjs)分别检查保留原会话、重新认证、重连中断和排队中的旧心跳。另用合成路由、后台批次、临时许可中心和三个 Go 终端按真实时间复核。中心重启后，A 调用 `connect()` 释放旧席，B 调用 `renew()` 保留会话。跨过 60 秒后只有 B 续席。A 可查免费概览，处理、取消和两次后台批次均被拒绝，C 可申请空席。正式交付包仍需现场验证。
- [旧许可转入](licenses.md)按停用窗口计算。[七份虚构台账](../internal/modules/licenses/domain/cutover_test.go)中 S01 在第 1 小时可转 3,600 秒，S02 在第 24 小时可转 518,400 秒。S03、S04 在切换时已到期，S05 未激活，S06 已撤销，S07 期限未知，均不发放。
- [事务测试](../internal/host/license_cutover_test.go)中 S01 预览后等待 7.525 秒，提交时剩 3,592 整秒。8 分钟后首次绑定，截止仍比旧截止早 475 毫秒。两个操作人使用不同请求和复核凭证争用同一编号，只签发一份。新流程在转入时即固定截止，替代早期模拟的激活后手工缩期。

## 复跑

从仓库根目录运行。使用项目指定的 Go、Node.js 24.13 以上的 24.x、npm、Chromium。SSH 演练使用本机 Docker 套接字，构建镜像后只启动一台临时容器，不接受现有主机地址。产品演练从指定本地仓库归档固定源码到临时目录，使用锁文件安装并编译。

```sh
(cd web && npm ci && npm run build:complete && npm run build:license)
go test -count=1 -tags complete ./internal/host -run '^TestBuildRetry|^TestGraph(DeviceLogSignals|PropertyQuality|SignalCatalog)$|^TestLicenseCutover|^TestHTTPSCutoverClientColdStart$' -v
go test ./internal/modules/licenses/domain -run '^TestRemainingAtSimulatedWindows$'
(cd web && node tests/graph-signals.mjs && node tests/licenses.mjs)
docker build -t matrestra-pilot:batch3 - < testdata/acceptance/p4/Dockerfile
bash tools/pilot-retry.sh
node --test integrations/noetic-atlas/licensing.test.mjs
bash tools/atlas-licensing.sh /path/to/noetic-atlas
```

[产品接入说明](../integrations/noetic-atlas/README.md)列出了上线前仍需验证的安装身份、旧端拒绝凭据和各批次停用条件。
