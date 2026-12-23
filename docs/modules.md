# 安装包与能力边界

在项目根运行 `go generate ./internal/host`。生成器同时生成互斥的 Go 装配文件和 `web/assemblies` 下的前端、迁移索引。每个模块独立嵌入迁移和可选页面描述。仅选入的包进入主程序，服务器只从当前装配获取模块。`matrestra modules` 供离线查看依赖、提供能力、设置和端口，不代表当前使用者的授权。

| 开发样包 | 编译标记 | 实际内容 |
| --- | --- | --- |
| core | 无 | platform、iam |
| notes | `-tags lab_notes` | 基础包和 notes |
| full | `-tags lab_full` | 基础包、notes 和依赖它的 reports |

P1 只交付机制和合成样例。五组实际业务预设在对应模块实现后接入，在 #47 独立复验。换包重启才能增加未编译模块；首次安装只为已编入的模块迁移。停用不卸载，不删除业务数据，不接受借换小包清表。

在 Linux 上运行 `python3 tools/packages.py`，查看三个实际二进制的 Go 依赖、页面描述字节、命令行清单、全新 SQLite 表和迁移台账。禁止以菜单隐藏代替剪裁。
