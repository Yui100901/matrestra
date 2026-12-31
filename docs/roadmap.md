# 迁移里程碑、依赖与验收证据

截至 2026-12-31，[规划总览 #1](https://github.com/Yui100901/matrestra/issues/1)（0.3.1）仍开放。#2–#46 已关闭。#47 和 #48 的仓库与隔离验收记录已更新，**#49 和 #50 的正式规模与长稳条件尚未满足**。各次验收以当时的提交、环境和安装组合为限。

## 按里程碑核对

先按工单查报告中的实现和复跑步骤，再按用例名和安装组合查 JSON 明细。#5–#8 等分项只在报告正文列出，跨阶段用例也会关联其他里程碑的工单。P1–P6 按明细逐条统计，同一用例在不同组合下分别计数。未测为零仍须查看报告中的范围限制。P7 的安装组合、恢复演练与计时窗口分别记录，不合计通过数。

| 里程碑 | 最终验收工单 | 报告与记录 | 通过 / 失败 / 未测 / 不适用 | 当轮结果与限制 |
| --- | --- | --- | --- | --- |
| P1 | #11 | [工程基础](p1-verification.md) · [明细](verification/p1.json) | 10 / 0 / 0 / 0 | 三包空库启动、模块启停与范围判权通过。审批对象和业务页面为合成样例。 |
| P2 | #15 | [通用资源](p2-verification.md) · [明细](verification/p2.json) | 12 / 0 / 0 / 0 | 试算、撤权与设备密钥轮换通过。登记使用进程内签名传输，未接客户设备。 |
| P3 | #20 | [授权中心](p3-verification.md) · [明细](verification/p3.json) | 11 / 0 / 4 / 0 | 双包回环 HTTPS 验证三机争两席、重启与换机。当轮未做独立人工复核、Windows 运行、生产环境和长稳测试。WSS、MQTT 见 P5。 |
| P4 | #41、#43 | [文件交付](p4-verification.md) · [明细](verification/p4.json) | 4 / 0 / 0 / 0 | 五个独立账号、两个作业在隔离环境完成审批、失败停批与原件回滚。未组织五名真人值班，未切流。 |
| P5 | #33 | [设备与场景](p5-verification.md) · [明细](verification/p5.json) | 8 / 0 / 0 / 0 | 免许可上报、三协议回执、十室两应用隔离与撤权通过。未测实体设备。500 个合成终端在取指前停止，实际下发 0 项。 |
| P6 | #46 | [选装 AI](p6-verification.md) · [明细](verification/p6.json) | 10 / 0 / 3 / 0 | 验证停用、降级、诊断与草稿审批。未测真实模型服务、真实同题样本和生产写入。 |
| P7 | #50 | [#42 容器记录](containers.md#验收与复跑) · [#47–#50 分项记录](#选装与待核验范围) | — | #42 已关闭，双机恢复使用合成包。#47、#48 已有双平台隔离证据。#49、#50 保留规模、长稳和推广门槛。 |

## 选装与待核验范围

| 工单 | 已有记录 | 未测与后续条件 |
| --- | --- | --- |
| #47 | 历史 Windows 和 WSL2 Linux [各 12 组](verification/installation-matrix.tsv)通过[安装检查](issue-47.md)，每端核对 375 条启停审计。覆盖五对精简包与全量子集、全量停用 AI 和全量启用。 | [原生双平台复测](issue-47.md#2026-12-31-双平台复核)增加了旧提交升级和每端 20 笔业务建档。现场切换仍待实测。 |
| #48 | Windows [快照演练](recovery-drill.md#演练记录)在隔离库核对备份后的一条模拟设备回执和一次模拟切换，恢复后均未重发。 | [双平台各 39 项](recovery-drill.md#2026-12-31-双平台故障复核)均通过。Linux 另测单文件限制和独立临时卷写满。未验证宿主断电、硬件动作和生产恢复时长。外部结果不明时保持冻结。 |
| #49 授权 | 修正续期事件漏计后，[授权短测](verification/capacity-short.json)覆盖 20、40、100 台。另用[三台客户端](capacity.md#三台客户端的独立进程重启)分别重启主服务与 Broker，核对持久席位和续期重交。 | 进程重启未叠加持续负载。先在独立环境固定硬件和空闲基线复测，达标并完成对账与安全检查后再考虑 1,000 台阶梯。 |
| #49 混合 | 20 台逐波叠加属性、群控和日志。构建 A 因测试夹具触发写入回滚中止。[构建 B 首测](capacity.md#中断记录)单波心跳 P95 达 1,049.6 毫秒，超限中止。同配置[复测](verification/capacity-mixed.json)与[对照](verification/capacity-mixed-repeat.json)整窗 P95 分别为 311、326 毫秒。 | 两次短测达标仍不能排除间歇性退化。[交付和审批同库核对](verification/capacity-approval.md)单独计，五人构建、受保护交付和审批的持续混合负载未测。 |
| #50 | [性能用例 P1](acceptance.md)和[长稳核算方法](capacity.md#原始记录与判定)列出目标，与工程基础里程碑 P1 分开核对。 | 1 万台连续 72 小时、3 万台连续 24 小时均未测。按配置独立保留真实时间的正常、混合与故障窗口，复核[资源和环境条件](capacity.md#资源预算与后续条件)。 |

- **选装**　#42 在 M8 实施，归 P7。P4 只验文件交付。#47 已单独检查无 AI 组合，P6 标记为未选装。选装 AI 时另附 [#46 证据](p6-verification.md)，写工具默认关闭。
- **延期**　[#279 后续里程碑取舍](host-checks.md#后续里程碑取舍)和 [#280 控制台验收边界](issue-280.md#验收边界)记录了本轮结论。Gitea 异步回写、全套 Jenkins 变量、独立 Worker 与多实例继续延期。节点代理由 #580 单列试点。[上次复核](host-checks.md#2026-12-29-延期项复核)保留不同环境的观察与重评条件。
- **节点代理**　[#580](https://github.com/Yui100901/matrestra/issues/580) 单独推进可选的主动接入、只读主机指标和按节点确认的诊断。[隔离记录与现场准入](node-acceptance.md)按 #586 跟踪，不计入 P7 的正式容量结论。
- **现场**　[模拟试点](batch3.md)、[补充演练](pilot-completion.md)和同机构建与测试部署只覆盖各自的隔离环境。交付包、客户台账、在用作业、实体设备、切流与回退仍由 [#337](https://github.com/Yui100901/matrestra/issues/337) 跟踪。
- **未复现**　[#296](https://github.com/Yui100901/matrestra/issues/296) 的现场 400 缺少原请求号与字段。[场景回放与受控故障](scenes-replay.md)能区分校验分支，原始问题仍未复现。

## 分项与直接前置

M0–M10 共 49 项、102 条直接依赖。点击里程碑可查该组工单的验收依据。仅选装时追加的 #46 证据不计入 #47 的通用前置。

| 分项 | 工单 | 里程碑 | 直接前置 | 核对重点 |
| --- | --- | --- | --- | --- |
| M0.1 | [#2](https://github.com/Yui100901/matrestra/issues/2) | [P1] | — | [旧入口与迁移去向](sources/README.md) |
| M0.2 | [#3](https://github.com/Yui100901/matrestra/issues/3) | [P1] | #2 | [D1–D11 及行为差异](decisions.md) |
| M0.3 | [#4](https://github.com/Yui100901/matrestra/issues/4) | [P1] | #2、#3 | [合成输入与反例](acceptance.md) |
| M1.1 | [#5](https://github.com/Yui100901/matrestra/issues/5) | [P1] | #3、#4 | 主程序启停与模块边界 |
| M1.2 | [#6](https://github.com/Yui100901/matrestra/issues/6) | [P1] | #5 | SQLite 迁移与隔离恢复 |
| M1.3 | [#7](https://github.com/Yui100901/matrestra/issues/7) | [P1] | #6 | 事务审计、失租与事件去重 |
| M1.4 | [#8](https://github.com/Yui100901/matrestra/issues/8) | [P1] | #6、#7 | 裁剪、停用和排空重启 |
| M1.5 | [#9](https://github.com/Yui100901/matrestra/issues/9) | [P1] | #5、#8 | U1–U3 角色、许可和画布样板 |
| M2.1 | [#10](https://github.com/Yui100901/matrestra/issues/10) | [P1] | #7、#8、#9 | 管理员初始化、空间隔离与会话撤销 |
| M2.2 | [#11](https://github.com/Yui100901/matrestra/issues/11) | [P1] | #10 | R1–R7 角色范围、委派与独立审批 |
| M2.3 | [#12](https://github.com/Yui100901/matrestra/issues/12) | [P2] | #11、#9 | U1 授权试算与部分撤回 |
| M2.4 | [#13](https://github.com/Yui100901/matrestra/issues/13) | [P2] | #10、#11 | credentials 凭据轮换与二次验证 |
| M2.5 | [#14](https://github.com/Yui100901/matrestra/issues/14) | [P2] | #11、#12 | inventory 节点分组与快照失效 |
| M2.6 | [#15](https://github.com/Yui100901/matrestra/issues/15) | [P2] | #13、#14 | device-admission 独立登记、轮换与撤销 |
| M3.1 | [#16](https://github.com/Yui100901/matrestra/issues/16) | [P3] | #14、#15 | products 版本发布与安装归属 |
| M3.2 | [#17](https://github.com/Yui100901/matrestra/issues/17) | [P3] | #16、#13 | licenses 签发、续期与换机 |
| M3.3 | [#18](https://github.com/Yui100901/matrestra/issues/18) | [P3] | #15、#16、#17 | https 登记、会话与重放拒绝 |
| M3.4 | [#19](https://github.com/Yui100901/matrestra/issues/19) | [P3] | #17、#18 | seats 心跳、降档与断网恢复 |
| M3.5 | [#20](https://github.com/Yui100901/matrestra/issues/20) | [P3] | #19、#12 | L1、L2、U2 双包授权中心与独立客户端 |
| M4.1 | [#21](https://github.com/Yui100901/matrestra/issues/21) | [P5] | #18、#20 | D1 免许可上报、告警与通知 |
| M4.2 | [#22](https://github.com/Yui100901/matrestra/issues/22) | [P5] | #18、#19、#20、#21 | D2 单设备预检、投递与回执 |
| M4.3 | [#23](https://github.com/Yui100901/matrestra/issues/23) | [P5] | #21、#22 | D2 HTTPS、WSS、MQTT 5 身份与回执 |
| M4.4 | [#24](https://github.com/Yui100901/matrestra/issues/24) | [P5] | #22、#23 | D2 群控快照、逐台结算与恢复 |
| M5.1 | [#25](https://github.com/Yui100901/matrestra/issues/25) | [P4] | #12、#14 | 项目环境与分用途授权 |
| M5.2 | [#26](https://github.com/Yui100901/matrestra/issues/26) | [P4] | #8、#11 | 独立图编译与步骤契约 |
| M5.3 | [#27](https://github.com/Yui100901/matrestra/issues/27) | [P4] | #26、#7 | 调度、等待重启与失租恢复 |
| M5.4 | [#28](https://github.com/Yui100901/matrestra/issues/28) | [P4] | #25、#27 | 入口限制与规则触发 |
| M5.5 | [#29](https://github.com/Yui100901/matrestra/issues/29) | [P4] | #25、#28、#9 | U3 画布、模板与发布预检 |
| M6.1 | [#30](https://github.com/Yui100901/matrestra/issues/30) | [P5] | #24、#29 | A1 场景角色与实例绑定 |
| M6.2 | [#31](https://github.com/Yui100901/matrestra/issues/31) | [P5] | #13、#25、#30 | A1 用户委托与机器授权 |
| M6.3 | [#32](https://github.com/Yui100901/matrestra/issues/32) | [P5] | #30、#31、#21 | A1 操作、属性与事件续读 |
| M6.4 | [#33](https://github.com/Yui100901/matrestra/issues/33) | [P5] | #32、#23、#28 | A1 十室联动、应用隔离与撤权 |
| M7.1 | [#34](https://github.com/Yui100901/matrestra/issues/34) | [P4] | #13、#14 | SSH 指纹与凭据版本 |
| M7.2 | [#35](https://github.com/Yui100901/matrestra/issues/35) | [P4] | #12、#14 | 服务探测与告警 |
| M7.3 | [#36](https://github.com/Yui100901/matrestra/issues/36) | [P4] | #34、#35 | 日志共享采集、授权与续读 |
| M7.4 | [#37](https://github.com/Yui100901/matrestra/issues/37) | [P4] | #34、#36 | 分批命令、文件与计划 |
| M8.1 | [#38](https://github.com/Yui100901/matrestra/issues/38) | [P4] | #28、#34 | B1 多仓库检出、轮询与 Gitea 回执 |
| M8.2 | [#39](https://github.com/Yui100901/matrestra/issues/39) | [P4] | #29、#38 | B1 自由步骤、参数与构建 |
| M8.3 | [#40](https://github.com/Yui100901/matrestra/issues/40) | [P4] | #39、#37 | B1 原件台账与部署互斥 |
| M8.4 | [#41](https://github.com/Yui100901/matrestra/issues/41) | [P4] | #40、#12 | B1 独立审批、一次性执行与回滚 |
| M8.5 | [#42](https://github.com/Yui100901/matrestra/issues/42) | [P7] | #40、#41 | [选装容器、私库与双机恢复](containers.md#验收与复跑) |
| M8.6 | [#43](https://github.com/Yui100901/matrestra/issues/43) | [P4] | #41、#35、#36 | B1 两个作业的隔离双跑、交接与撤回 |
| M9.1 | [#44](https://github.com/Yui100901/matrestra/issues/44) | [P6] | #41、#13 | AI1、AI5 独立 Agent 启停与升级 |
| M9.2 | [#45](https://github.com/Yui100901/matrestra/issues/45) | [P6] | #44、#29 | AI2、AI3 诊断、降级与草稿校验 |
| M9.3 | [#46](https://github.com/Yui100901/matrestra/issues/46) | [P6] | #45、#41 | AI4、AI5 审批、回执与恢复 |
| M10.1 | [#47](https://github.com/Yui100901/matrestra/issues/47) | [P7] | #33、#42、#43 | [精简与全量组合、界面和权限](issue-47.md) |
| M10.2 | [#48](https://github.com/Yui100901/matrestra/issues/48) | [P7] | #47、#7 | [灾难恢复与外部副作用对账](recovery-drill.md) |
| M10.3 | [#49](https://github.com/Yui100901/matrestra/issues/49) | [P7] | #47、#48、#20 | 受限 · [单机基线与混合负载](capacity.md) |
| M10.4 | [#50](https://github.com/Yui100901/matrestra/issues/50) | [P7] | #49 | 未测 · 两档长稳、故障恢复与推广评估 |

[P1]: p1-verification.md#工单和复验依据
[P2]: p2-verification.md#范围和结果
[P3]: p3-verification.md#各工单及持续集成
[P4]: p4-verification.md#各工单与回归
[P5]: p5-verification.md#工单pr-和-github-actions
[P6]: p6-verification.md#按工单核对
[P7]: #选装与待核验范围

在仓库根目录运行 `python3 -B -m unittest discover -s tools` 离线核对索引与存档。P7 检查安装矩阵和短测汇总，逐笔核账仍需[原始记录](capacity.md#原始记录与判定)。检查不会查询 GitHub 或重跑业务验收。变更分项时按 #1 复核直接前置，新增实测按[证据要求](acceptance.md#证据)保留原始结果和未测原因。
