# 来源核查与迁移去向

[当前功能对照](../legacy-parity.md)按用户操作列出新系统入口、复核方法、后续补齐项与仍有差异的部分。下方索引保留初次核查时的处置记录。

本批核查 [Veyops 82c347c](https://github.com/Yui100901/veyops/tree/82c347cb7f2eb77c7ed391a3223523b17ea15567) 与 [Nexus Core b8734d3](https://github.com/Yui100901/nexus-core/tree/b8734d34946219e3947725309e0f9288d1a6bc5e) 的公开接口和行为。两个仓库均保持原样。[逐项索引](index.tsv) 的来源列只指这两个提交。位置按从 1 起算的行号，复验列为 Matrestra 工单号。“提取”只保留规则与验收目标。“合并重写”只保留业务目的。“淘汰”要求新包中不存在该入口。“延期”默认关闭。原核查列保留首次盘点结论。#277 复验的 8 个邮件入口已映射到[选装邮件通知](../notifications.md)，设置页改用 `/console/notifications`。#278 的 7 项工具见[逐项评审](../assistant-controls.md)，仅接入 3 项受限能力。

[容器 SDK、许可与目标环境核查](docker.md)列出 #42 参考的旧行为和实际选用的通信接口。

## 复核

使用 Python 3.11+ 和 Git，从仓库根目录运行。旧仓库可处于任意分支，但须持有上述 Git 对象。脚本不加载旧代码、不访问服务。

```sh
python3 tools/inventory.py --sources .. --edges /tmp/matrestra-edges.tsv
```

默认逐字核对索引，来源缺失、条目重复、无法分类、基数不符或内容漂移时退出非零。更新规则后用 `--write` 重新生成并逐项审阅 diff。`other.tsv` 为手工补充的符号锚点。边明细按旧位置、类型、调用方、对象、新负责方、交互方式和复验工单输出，避免把旧实现复制入库。

- Veyops 的 manifest 共 21 个模块，566 个不同方法与路径组合，重复 0，未处置 0。旧依赖只用于对照。`entries.txt` 另外覆盖了 10 类任务、25 个定时入口、13 项订阅、28 个工具、27 个 UI 入口以及表、资源、旧开关。命令行分支与模块子命令另列。
- Nexus 的 99 个注册点包括有开关的 Swagger 以及已退役的带密钥地址。单数路由 `/license`、`/node`、`/product` 与复数资源路由共用处理行为，淘汰前者。注册、激活、心跳、控制和结果按消息另查；两种长连接和 MQTT 接入共享身份与动作流水。定时版本发布、席位回收、保留期、备份及演练工具不依赖页面。
- Veyops 的 1,976 条边中域内导入 248 条，跨域导入 307 条、读 1,211 条、写 210 条。这是源位置与资源的组合数，未乘静态出现次数。导入改契约，读走所有者的查询，写走命令，复合用例由装配层协调。源表归属与新模块不同的地方按对象重判。

## 必须解开的冲突

| 固定位置和输入 | 冲突与唯一写入方 | 验证 |
| --- | --- | --- |
| Veyops `internal/control/graph_batch_retry.go#prepareGraphRetry` 和 `graph_batches.go#runGraphBatch` | 三处写批次与成员改为 delivery 接受带幂等键的发布命令。engine 只记录步骤结果 | #40、#41 重试不得生成重复发布 |
| `internal/control/graph_run_start.go#insertControlRun` | 两处写环境和服务改由 projects、services 各自维护。图运行引用已授权的版本 | #25、#27、#35 纯图不创建服务和环境 |
| `internal/control/graph_first_release.go#firstGraphRelease`、`internal/taskworker/graph_image_build.go#graphImageBuild` | 两处反向写图和节点运行改由 engine 校验版本及租约后写入。delivery 不能代替 engine 确认 | #27、#40 失租后迟到结果无效 |
| Veyops `internal/control/node_action_submit.go#confirmNodeAction`、`node_action_receipts.go#receiveNodeReceipt` 与 Nexus `domain/service/control_websocket.go#registerPending` | nodes 拥有节点，identity 拥有凭据代次与设备会话，actions 唯一写指令、目标和回执。通道只是投递适配器 | #15、#22–#24 同一 ID 切换通道后只结算一次，未知结果先查 |
| Veyops `internal/control/release_approval.go` 与 `release_approvals.go` | 初次按 #41、#43 验收独立审批。#508 后[生产部署和原件恢复](../production-releases.md)统一走项目执行图，旧审批入口已移除 | 当前复核运行人权限、目标策略和健康检查。需要双人审批的现场须单独办理 |
| Nexus `domain/service/heartbeat_admission.go#readSignedHeartbeat`、`license_control_scope.go#loadServiceScope`、`domain/entity/license.go` | products 定义版本，licenses 独占安装绑定、功能范围与席位。缺范围即拒绝，截止点无效，保活不续租 | #16–#20 三实例抢两席，等于截止时间失效，重启对账 |
| 两个管理端的 `styles.css`、固定角色分支与路由白名单 | web 统一主题，IAM 输出当前权限点；业务模块不能依赖角色显示名 | #9–#12 换访问次序、改名、跨空间均不越权 |

禁止旧库导入、旧会话、旧客户端和旧协议兼容、Nest 网关、双后端及迁移桥。旧产品配置、数据库、日志、截图、私有标识和凭据不进公开仓库。

## 权属与资产台账

| 固定来源 | 审核结果与使用条件 |
| --- | --- |
| Veyops 根目录、`apps/agent`、`internal`、样例与文档 | Git 历史有多名署名者。未找到根许可，公开可读不等于可再许可。只记接口事实，Agent 报文实现复用前须单独确认权利，否则独立按契约实现 |
| Nexus Core 根目录、`secureclient`、`deviceidentity`、`cmd/*-product`、`examples` | 未找到根许可。署名和仓库归属不能替代授权。不分发旧 SDK、演示客户端或样例数据 |
| Veyops `go.mod` 的 docker-manager SDK、Moby、go-git、Mochi 与驱动 | 仅登记服务能力，不捆绑 SDK。选装时按锁定版本核验上游 LICENSE、NOTICE、再分发和传递依赖条件 |
| Nexus `go.mod` 的 Gin、GORM、Paho、go-jose、Swagger 与驱动 | 不引入旧栈。协议用途按新接口验证，后续独立选型与核权 |
| 两端 `package.json` 中的 Lucide 图标、Radix、React、Vue 及路由 | 不搬运图标、组件或样式。新依赖只从正式包安装，交付时保留适用许可和版权声明 |
| 两份样式表引用的 DM Sans、Inter、系统字体 | 基线未检出捆绑的 WOFF、TTF、OTF。新界面使用系统字体栈，不下载或转发字体文件 |

本表未批准移植任何旧实现。原创部分的 MIT 选型不变，发行前逐项保留上游通知，来源未决项不进入发行物。
