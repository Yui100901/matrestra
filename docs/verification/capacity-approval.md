# #49　交付执行、节点组审批与持久席位同库检查

2026-12-29 在 Windows amd64、Go 1.27.5 上连续两次通过。每次用五个业务账号、一份临时 SQLite 和三个回环客户端，验证操作重放、权限撤回与席位对账。此处的**独立审批只针对高风险节点组**。文件交付的生产权限另行验证。

## 本次验证的权限

- [P4 B1](../p4-verification.md) 记录的是 2026-12-24 的旧构建。[生产发布文档](../production-releases.md) 中的申请、独立审批和回滚授权属于这条历史路径。[#508](https://github.com/Yui100901/matrestra/issues/508) 的 `0f15d1a1` 移除了公开审批和单独部署路由，`4cec48a6` 随后移除了旧决策定义。`TestNoStandaloneDeliveryOrProductionReviewAPI` 检查这些入口不会重新出现。
- 当前文件交付通过已发布的项目执行图启动。[权限清单](../../internal/modules/delivery/manifest.json) 将测试部署和生产执行分别授予 `delivery.deploy`、`delivery.execute`。[计划解析](../../internal/modules/delivery/app/plan.go) 要求生产策略有探针，[传输前检查](../../internal/modules/delivery/app/transfer.go) 还核对图任务、权限和绑定目标。独立节点组审批无法授权部署。
- [#47 的安装矩阵](https://github.com/Yui100901/matrestra/pull/553) 引用 B1 的历史审批记录。[#337](https://github.com/Yui100901/matrestra/issues/337) 验证同机构建与测试部署。本次连跑 `TestDeliverySettingsSharedHost`，复核生产主机及其指纹别名不能兼任构建。生产目标使用另一份合成指纹和根目录。

## 两次运行各自的结果

[测试](../../internal/host/capacity_approval_test.go) 复用宿主登录、角色绑定、项目图、内嵌 Worker、许可与[节点组复核](../../internal/modules/nodes/app/snapshots.go)，沿用[决策 D5](../decisions.md) 的单写 SQLite。开发、测试、发布、节点组申请、独立复核各用一个账号。初始化、撤权和许可签发另用夹具账号。三台合成设备分别使用 HTTPS、WSS、MQTT 5 over TLS，每台一个许可、一个绑定、席位上限一。

| 时点 | 有效心跳回执 | 有效席位 | 累计续期 | 同期业务 |
| --- | ---: | ---: | ---: | --- |
| 登记并激活 | 0 | 0 | 0 | 3 个有效绑定 |
| 构建执行器内 | 3 | 3 | 0 | 开发员获准调用一次 |
| 测试目标暂存时 | 3 | 3 | 1 | 同时提交同一续期两次、同一审批两次 |
| 模拟生产目标暂存时 | 3 | 3 | 1 | 发布员获准执行一次，回执反映续期后的有效期 |

每轮核对数据库和 SDK 回执中的绑定、代次、设备、安装实例、租约起点、刷新与到期时间。9 次心跳均有效，租约起点未改变。续期一次生效、一次返回重复，付费时间只增加 60 秒。独立审批一次生效、一次拒绝。六次执行图启动各重放一次，分别返回原运行编号。测试和模拟生产各暂存及切换一次，两条成功记录的运行编号、阶段、执行成员和原件均匹配。

预期拒绝单列核验。测试员不能构建或执行生产图，发布员第二次生产任务已入队后撤回执行授权，三个操作均在对应步骤以 `denied` 取消。申请人即使有审批权限也不能自批。未获批的快照不可用。撤回审批员授权后，未提交的确认票被拒，已批快照也不能再通过校验。独立用例把另一临时库的时钟推进至确认票的 `ExpiresAt`，该票被拒且未改变审批状态，重新取票后通过。这里检查的是**确认票到期**，没有给已批快照假设固定有效期。

## 复跑与局限

仓库根目录需有 Go、Git 和已缓存的依赖。以下 PowerShell 命令各跑两次所选用例。

```powershell
$env:GOMAXPROCS = '2'
$env:CGO_ENABLED = '0'
$env:GOPROXY = 'off'
go test -p 2 -count=2 -tags complete -run '^Test(CapacityApprovalOverlap|CapacityApprovalExpiry|DeliveryProjectGraphDeploy|DeliverySettingsSharedHost|NoStandaloneDeliveryOrProductionReviewAPI|InventoryGroupsFreezeAndRecheck|InventoryApprovalNeedsIndependentCurrentFactor|CapacityMixedReceipts)$' -timeout 3m -v ./internal/host
```

八个顶层用例各通过两次，包内总耗时 36.184 秒。`TestCapacityApprovalOverlap` 两次分别用时 3.81、3.64 秒，包含夹具初始化与清理。未连接外部仓库或生产环境。实际运行的是宿主授权、图任务和本机 TLS 业务请求。构建执行器只返回合成结果，两个部署图使用同一预置原件。机器引用、SSH、传输、探针结果由夹具替代，没有执行脚本或实际切换文件。

这三轮心跳由操作触发，未按 60 秒周期计时。五个账号按流程分工，未模拟五名持续并发的操作员。结果独立于[授权阶梯和混合窗口](../capacity.md)，不能推算排队开销、心跳分位、正式容量或长稳表现。后续应在隔离环境保持授权背景流量，分别叠加真实构建、交付和当前审批业务，记录队列等待、各协议延迟及资源变化。旧生产审批流程未重演。
