# P3 独立授权中心验收

[规划 #1](https://github.com/Yui100901/matrestra/issues/1) · [最终验收 #20](https://github.com/Yui100901/matrestra/issues/20) · [P2 前置结果](p2-verification.md) · [运行步骤](license-center.md) · [逐项记录](verification/p3.json)

2026-12-23，在 [b2a5521](https://github.com/Yui100901/matrestra/commit/b2a5521fb2d47e8f19307aa0b2e9760a0437b243) 的干净检出中，分别从空库启动精简包 `license` 和当前全量包 `complete`。两个包都通过 L1、L2 和 U2。每包单独生成实例密钥、临时证书、设备密钥和合成身份。管理端和设备端使用各自独立的回环端口，设备使用 TLS 1.3。未启动 Nexus Core 或 Veyops。

## 授权中心实测

[场景](../web/tests/license-center.mjs)使用公开管理 API 创建空间和成员，发布软件版本，签发许可。三台终端和换机后的替换终端各运行独立的 [Go 示例](../examples/license-client)。[核对程序](../web/tests/center-check.mjs)逐步比较客户端结果、管理 API、许可与审计页面和只读 SQLite。每次都要求新写入的审计记录，核对主体、动作、目标、时间和结果。两包共通过 26 次对照。

| 顺序 | 两次独立实测得到的有效席位数 | 同步核对 |
| --- | --- | --- |
| 三台争两席 | 2 | 两台首跳成功，第三台收到 `seat_quota`，不能使用受限功能 |
| 停机、同库重启、会话续签 | 2 | 旧租约和商业截止未延长。失联只允许最近确认的受限本地功能 |
| 强制下线、重新证明身份及心跳 | 1 → 2 | 下线回收一席。仅重新认证还不能使用需席位的功能 |
| 扩容、刷新较早的席位、降档 | 3 → 2 | 刷新保留连续起点，只撤掉最后上线者 |
| 缩期至截止、续费并重复提交、再首跳 | 0 → 0 → 1 | 从续费时间加两小时，只有一次成功审计和一条续期事件，需重新占位 |
| 换机、替换安装激活及心跳 | 0 → 1 | 原机旧绑定和重新激活均被拒 |
| 封禁替换终端、另一台心跳后吊销 | 0 → 0 | 封禁后不可重连。两次核对之间另一台重新占位，吊销后所有绑定和席位失效 |

只授予指定产品续期权的运营员，以全新浏览器会话登录直达已到期许可。精简包用 125% 缩放，全量包用 150% 缩放，有效宽度均为 320 CSS 像素。另一产品不可见。缩期、吊销和空间审计在界面和直接请求上都受限。并发修订冲突保留时长，须核对新修订再提交。

[真实页面矩阵](../web/tests/center-layout.mjs)另测每包 16 种视口及缩放组合，覆盖详情、编辑、复核三个阶段，共 96 次布局检查。另测键盘取消、请求中断、重新加载和空列表。八套网页构建逐包比对 88 个独立路径，共 704 次路径核对，均通过[接口和功能清单核查](../web/tests/assemblies.mjs)。在精简版临时副本中分别加入凭据接口路径和移除许可复核路径，两种错误都被检查拦下。P1 样板的 96 个页面与视口组合单独运行，未计入上述 96 次业务布局检查。

## 各工单及持续集成

下表中的每个 PR 均以合并提交保留原始历史。PR 后附其最终分支提交对应的 Verify 运行，包含 host 和 web。下表统计 #84 至 #101 的 59 个原始提交，验收报告另行提交。

| 工单 | PR 与检查 | 覆盖重点 |
| --- | --- | --- |
| [#16](https://github.com/Yui100901/matrestra/issues/16) 产品 | [#84](https://github.com/Yui100901/matrestra/pull/84) [CI](https://github.com/Yui100901/matrestra/actions/runs/51369518805) · [#85](https://github.com/Yui100901/matrestra/pull/85) [CI](https://github.com/Yui100901/matrestra/actions/runs/51371197896) | [版本、权限和安装](products.md)。按发布时间比较 2.0 与后发的 1.9，重启后定时任务只生效一次。两个产品即使功能和权益同名也不能互借绑定 |
| [#17](https://github.com/Yui100901/matrestra/issues/17) 许可 | [#86](https://github.com/Yui100901/matrestra/pull/86) [CI](https://github.com/Yui100901/matrestra/actions/runs/51372792265) · [#87](https://github.com/Yui100901/matrestra/pull/87) [CI](https://github.com/Yui100901/matrestra/actions/runs/51374189677) · [#88](https://github.com/Yui100901/matrestra/pull/88) [CI](https://github.com/Yui100901/matrestra/actions/runs/51376883489) | [签发、归档和期限](licenses.md)。密钥只交付一次，重复续期不加时，最后一个名额和同安装主绑定分别进行并发验证 |
| [#18](https://github.com/Yui100901/matrestra/issues/18) HTTPS | [#89](https://github.com/Yui100901/matrestra/pull/89) [CI](https://github.com/Yui100901/matrestra/actions/runs/51377950968) · [#90](https://github.com/Yui100901/matrestra/pull/90) [CI](https://github.com/Yui100901/matrestra/actions/runs/51379036028) · [#91](https://github.com/Yui100901/matrestra/pull/91) [CI](https://github.com/Yui100901/matrestra/actions/runs/51380252776) · [#92](https://github.com/Yui100901/matrestra/pull/92) [CI](https://github.com/Yui100901/matrestra/actions/runs/51381295557) | [协议和互通向量](device-v1.md)。16 KiB、32 KiB 的完整编码边界及超一字节、消费记录跨重启、配额拒绝与事务回滚。[独立进程自动化复核](verification/device-security.md)另列范围和限制 |
| [#19](https://github.com/Yui100901/matrestra/issues/19) 席位 | [#93](https://github.com/Yui100901/matrestra/pull/93) [CI](https://github.com/Yui100901/matrestra/actions/runs/51383868425) · [#94](https://github.com/Yui100901/matrestra/pull/94) [CI](https://github.com/Yui100901/matrestra/actions/runs/51385114574) · [#95](https://github.com/Yui100901/matrestra/pull/95) [CI](https://github.com/Yui100901/matrestra/actions/runs/51386314279) · [#96](https://github.com/Yui100901/matrestra/pull/96) [CI](https://github.com/Yui100901/matrestra/actions/runs/51387459035) | [真实心跳](../internal/host/https_heartbeat_test.go)和[客户端宽限](../internal/host/https_grace_test.go)。失效立即回收，写入失败不新增或延期，重启客户端不继承宽限 |
| [#20](https://github.com/Yui100901/matrestra/issues/20) 交付 | [#97](https://github.com/Yui100901/matrestra/pull/97) [CI](https://github.com/Yui100901/matrestra/actions/runs/51390030157) · [#98](https://github.com/Yui100901/matrestra/pull/98) [CI](https://github.com/Yui100901/matrestra/actions/runs/51391437908) · [#99](https://github.com/Yui100901/matrestra/pull/99) [CI](https://github.com/Yui100901/matrestra/actions/runs/51392593490) · [#100](https://github.com/Yui100901/matrestra/pull/100) [CI](https://github.com/Yui100901/matrestra/actions/runs/51393775260) · [#101](https://github.com/Yui100901/matrestra/pull/101) [CI](https://github.com/Yui100901/matrestra/actions/runs/51395129976) | 双包从空库复跑。独立 Go 进程、真实管理页面、[跨产品隔离](../internal/host/https_center_test.go)、受限运营员、断线与恢复 |

## 构建与复跑

Linux 6.18.64 x86_64，Go 1.27.5，sqlc 1.31.1，Python 3.12.14，Node.js 24.22.3，npm 11.19.1，OpenSSL 3.5.7，Chromium 156.0.8078.79。Go 程序使用 `CGO_ENABLED=0` 和 `-trimpath`。两包均只启用 platform、iam、catalog、nodes、identity、https、products、licenses。全量包额外编入 vault，保持停用。合成样板和未来阶段的模块不属于当前全量包。

| 本地构建 | SHA-256 |
| --- | --- |
| Linux amd64 · license | `99a4cf9db540cec9ebfa1945b29abe76b2ce07208276983fa5615077c613c3f8` |
| Linux amd64 · complete | `4db049724cdb4deb5371fb1735e04f6c135a9acb43e294178601fdc45a194ad7` |
| Linux amd64 · Go 示例 | `cf379165f8b2ce81e9636fc7bd508eff61c5b6f980e4b1222f04808afb43bd78` |
| 管理端 · dist-license | `24aa9c175a44e802730cc0b740b172a120f5f6a0fa2e683e6f92df6edd41e9ca` |
| 管理端 · dist-complete | `dacf6cf51d1fb30c4a4d9d0d485fd5b0eb6cc0602d823ea4a033b863ebcca375` |
| Linux amd64 · host.test（complete） | `77d65b97d54bb3dfc62e29c7fc960aba2d76fe1bdd89067133cd91f36152170e` |
| Windows amd64 · license | `004e560f13b0c27825eb54c36296bf83bdbed123ceb278d4afb9ea8c9301f7c1` |
| Windows amd64 · complete | `e3f88164f3db1827b19ade6643a12016e5a78002f32582f9d923497d9e2b67f0` |
| Windows amd64 · Go 示例 | `95b81777494539e89f3cb9d20827915e94ebeaf49a382974d8b2da3c6c45a882` |

L1、L2、U2 由浏览器测试直接输出被测主程序、示例和[页面摘要](license-center.md)。已另行构建并比对两套 Linux 程序和示例的摘要。额外导出不含服务端源码的客户端子集，在已有模块缓存且关闭 Go 模块下载时编译和测试。除 Matrestra 公开包和标准库外，示例链接 `go-jose/v4`。临时进程均已退出，场景断言临时数据库和密钥目录已清理。

从上述提交执行全套检查，并可追加下列定向检查。`host.test` 是带测试夹具的程序，按用例启用各自需要的模块。本次定向执行 33 个顶层集成测试，另有 19 个领域、协议、客户端及架构测试。集成测试名称见[逐项记录](verification/p3.json)。

```sh
bash tools/check.sh
bash tools/check-web.sh
CGO_ENABLED=0 go test -tags complete -trimpath -count=1 -v ./internal/host \
  -run '^Test(Product|License|Binding|Seats|HTTPS|Device|IndependentDeviceDemo)'
CGO_ENABLED=0 go test -v -count=1 ./internal/modules/products/... ./internal/modules/licenses/... ./internal/modules/https/... \
  ./protocol/device ./sdk/terminal ./examples/license-client ./internal/architecture
```

以下命令在同一干净提交的 Linux amd64 环境用 Bash 复算本地摘要。本次逐项复算的 9 个结果均与上表一致。先完成网页构建。指定 Go 工具链版本、提交和 `-trimpath` 可减少路径及版本信息导致的差异。其他源码提交、脏工作树或不同工具链可能产生不同摘要。

```sh
(
  set -euo pipefail
  export CGO_ENABLED=0 GOARCH=amd64
  tmp=$(mktemp -d)
  trap 'rm -rf -- "$tmp"' EXIT
  for tag in license complete; do
    go build -tags "$tag" -trimpath -o "$tmp/$tag" ./cmd/matrestra
    GOOS=windows go build -tags "$tag" -trimpath -o "$tmp/$tag.exe" ./cmd/matrestra
    echo "dist-$tag"
    (cd "web/dist-$tag" && find index.html assets -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum)
  done
  go build -trimpath -o "$tmp/license-client" ./examples/license-client
  GOOS=windows go build -trimpath -o "$tmp/license-client.exe" ./examples/license-client
  go test -c -tags complete -trimpath -o "$tmp/host.test" ./internal/host
  (cd "$tmp" && sha256sum host.test license complete license-client license.exe complete.exe license-client.exe)
)
```

## 异常与本次未测范围

- #87 的一次本地竞态检测在准备夹具时超时，同提交单独复跑通过。#97 首次网页检查在产品发布的复核窗等待超时。[修正](https://github.com/Yui100901/matrestra/commit/eef4ccff4c009d7fa03554b88b69e1d90594e96b)后等待动画结束并断言复核请求的实际响应。两次本地产品复跑和更新后的 CI 均通过。
- [#102 首次网页检查](https://github.com/Yui100901/matrestra/actions/runs/51399263711)在 150% 缩放、390 像素窗口下测到了复核窗的入场动画。临时复验在宽屏切换到窄屏时观察到旧缩放中心，导致控件短暂越界。[更新测试](https://github.com/Yui100901/matrestra/commit/a8456ce8dd07e455669fa0a7e7464a4cf03e204f)后等待焦点和入场完成，测量时额外断言弹窗存在且变换已结束。18 次重复测量和两包各 16 种布局均通过。没有放宽边界或修改产品代码，表内摘要对应上述 #101 的被测提交。
- #18 使用独立进程、OpenSSL 与 Node.js 对 Go 服务进行自动化复核。尚无独立人员复核或第三方测评签字。
- Windows amd64 只做交叉编译。页面测试使用 Chromium，未做手机实机测试。未连接客户设备，未测试公网证书轮换、生产反向代理或历史业务库迁移，未切换生产流量。
- 当前结果覆盖 HTTPS 授权流程。WSS 和 MQTT 归 #23。大规模混合负载及两档长稳测试归 #49、#50。
