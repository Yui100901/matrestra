# P2 通用资源平台验收

复验提交为 [37dbb02](https://github.com/Yui100901/matrestra/commit/37dbb029fde186343b9065c88c25d111e43856f8)，对应 [#82](https://github.com/Yui100901/matrestra/pull/82) 的三个原始提交和 [两项持续集成检查](https://github.com/Yui100901/matrestra/actions/runs/51364979146)。[逐项记录](verification/p2.json)附输入、角色、步骤、预期、结果和测试名。P1 的基础能力另见[前置验收](p1-verification.md)。

## 范围和结果

| 工单与变更 | 实测结果 | 复验入口 |
| --- | --- | --- |
| #12 角色与授权，[#69](https://github.com/Yui100901/matrestra/pull/69) 至 [#70](https://github.com/Yui100901/matrestra/pull/70) | R1–R3、R5–R7 通过。空白与复制、按资源反查、完整范围试算、部分撤回及后台重验一致。U1–U3 使用真实 IAM，续期和图编辑的数据为合成样板 | [授权页面](../web/tests/authorization.mjs)、[样板接入](../web/tests/live-lab.mjs)、[试算](../internal/host/permissions_test.go) |
| #13 凭据，[#71](https://github.com/Yui100901/matrestra/pull/71) 至 [#74](https://github.com/Yui100901/matrestra/pull/74) | 受控使用、固定版本、轮换影响与暂停经过验证。换主体、换目标、撤权、超时和重复消费失败。持有引用不能查看原文。缺失或错误主密钥不会覆盖原始数据 | [凭据边界](vault.md)、[事务验证](../internal/host/vault_test.go)、[浏览器](../web/tests/vault.mjs) |
| #14 资源与节点，[#75](https://github.com/Yui100901/matrestra/pull/75) 至 [#79](https://github.com/Yui100901/matrestra/pull/79) | 双端点、类型升级、身份稳定、范围过滤、跨空间拒绝、引用回滚以及组变更后快照与审批失效通过。真实可执行文件切换后，获准读者仍能看历史摘要，恢复后引用可核对 | [节点与组](resources.md)、[裁剪复装](../tools/retention.py)、[浏览器](../web/tests/inventory.mjs) |
| #15 设备，[#80](https://github.com/Yui100901/matrestra/pull/80) 至 [#82](https://github.com/Yui100901/matrestra/pull/82) | 不编入产品及许可。八个并发登记只通过一个。错空间、错类型、错误持有证明、过期和旧消息均拒绝。相同路由信息不能代替身份。人工准入、轮换、断开、重连、续签、下线、撤销、封禁和重启后重放均符合预期 | [接入与权限](devices.md)、[独立客户端](../internal/host/device_demo_test.go)、[会话反例](../internal/host/device_sessions_test.go)、[浏览器](../web/tests/devices.mjs) |

## 构建和复跑

Linux 6.18.64 x86_64，Go 1.27.5，sqlc 1.31.1，Python 3.12.14，Node 24.22.3，npm 11.19.1，Chromium 156.0.8078.79。独立程序使用 `CGO_ENABLED=0` 和 `-trimpath`。下表记录本次本地构建的 SHA-256，编译标签由第一列给出。

| 标签 | 编入组合 | SHA-256 |
| --- | --- | --- |
| directory | platform、iam、catalog | `c6f440021c8d7de21eba04266887b20489a21da439b2b40d2929dcd151b44cb3` |
| inventory | directory 加 nodes | `2b1f5793d4cf82c9711d06cbd3b1b4865e1c199ddedb3591c80e581db6c181b6` |
| resources | inventory 加 identity、vault | `a2368277a5bb6b2c7bfa1b4539c2eb9248c6d7b706b07675479b640f6838345c` |
| lab_full | platform、iam、notes、reports | `40ec559cd68e882acf9b85d601a5f1152143a78939482f50f2324d71472e40c6` |

从上述提交的干净检出运行。前两条分别执行后端全套检查与管理端构建、浏览器测试。最后一条在 resources 测试程序中按名称复跑 32 项，程序还链接了 notes、reports 测试夹具，各用例使用独立数据库和对应子集。

```sh
bash tools/check.sh
bash tools/check-web.sh
CGO_ENABLED=0 go test -tags resources -trimpath -count=1 -v ./internal/host \
  -run 'TestR[123567]|TestChangePreview|TestPermissionPreview|TestSensitive|TestAuthenticator|TestVault|TestCatalog|TestInventory|TestDevice|TestIndependentDeviceDemo'
```

管理端在独立 Cookie 和回环服务上验证，样板另跑两包合计 96 项页面与视口组合，包含原生页面缩放。逐项记录的前端摘要从 web 目录对每个输出目录运行 `find 目录名 -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum` 取得。#79 的一次本地整套浏览器测试在等待禁用成员退出时超时，同提交重跑通过，#82 再次完整复验。设备会话与协议还在 [#81](https://github.com/Yui100901/matrestra/pull/81) 运行了 Go 竞态检查。

## 本次未测

- #15 使用进程内签名传输，未连接客户设备。真实 HTTPS 商业许可流程由 #18–#20 验证，普通节点温度上报和跨协议通道留给 #21、#23。
- 生产交付的 R4、真实图执行与外部系统不在本次验证范围内。审批与凭据影响使用本地合成对象。未使用生产数据、开放外网端口或执行生产部署。
- Windows 完成交叉编译，未在 Windows 启动。浏览器触控为模拟输入，未做实机测试或 #50 两档长稳测试。
