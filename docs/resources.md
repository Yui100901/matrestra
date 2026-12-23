# 资源目录与作用范围

目录只保存空间内的资源标识、提供方、类别、名称、完整范围、修订和历史标记。端点、地址、属性值、凭据和业务明细不进入索引。提供方在自身写事务里调用目录接口。目录拒绝更换来源、改写已绑定的范围、跨空间引用、旧修订以及复活墓碑。引用由原提供方按修订撤回。存在引用时禁止删除，列表不展示其他域的引用细节。

## 只安装目录

运行 `CGO_ENABLED=0 go build -tags directory -trimpath -o out/matrestra ./cmd/matrestra`，按[初始化说明](identity.md)启动并启用 `catalog`。给成员授予完整对象范围的 `catalog.read`，导出时同一角色还需 `catalog.export`。空间管理员不自动有权查看明细。未接入资源提供方的新库目录为空。

在 `/api/v1/catalog/` 下使用 POST JSON。`search` 返回授权后的 `items` 和 `total`。`suggest` 永远排除历史条目。`export` 复核独立权限，使用相同的筛选和分页并写审计。三者都支持 `keyword`、`kind`、`offset`、`limit`，默认每页 50 项，最多 200 项。关键字按空白分词，忽略大小写，所有词均需匹配。名称相同时按稳定标识排序。`includeRetired` 默认关闭。无权的资源不占分页名额，不增加计数。

`me.scoped` 仅用于可见入口。调用时模块从数据库解析目标和完整授权范围。业务提供方向 IAM 提供对象清单以支持授权和试算，示例部署、操作和审批接口不接受这些对象。

`go test -tags directory -count=1 ./internal/host -run TestCatalog` 覆盖过滤顺序、试算、跨空间、引用修订与历史。`python3 -B tools/packages.py` 独立启动各组合，核对代码、迁移、初装表和接口。

## 节点类型、版本与端点

使用 `-tags inventory` 仅装 platform、iam、catalog 和 nodes。按顺序启用目录与节点，即可登记设备、服务器、软件实例和自定义节点。无需协议、凭据、项目、执行链或商业许可。端点只是元数据，登记不会拨号或发起网络操作。

- 类型定义权限为 `nodes.types` 与 `nodes.define`。属性、事件载荷与动作输入输出分开校验。字段键使用小写字母开头的英文标识，支持整数、数值、布尔、字符串。数值上下界均含边界，整数使用安全范围内的十进制整数格式，禁止重复字段，字符串按字符限制长度，可选枚举。动作需明确 `free` 或 `licensed` 和 `normal` 或 `high`。声明本身不授予控制权。
- 用 `POST /api/v1/nodes/types/compare` 以当前版本为基线比较，`/publish` 重新计算差异并核对完整的已审阅列表。收紧输入、扩大输出、改变上报范围、移除能力、修改风险或许可条件均需审阅。旧版本和已有安装保持原状。通过 `/api/v1/nodes/types/version` 读取指定历史版本。
- 登记需要 `nodes.create` 和 `nodes.types`。详情与管理分别按 `nodes.read`、`nodes.manage` 和完整范围核对。节点的范围固定为 inventory、节点类别、节点 ID、节点 ID。目录权限需要另外分配。端点的主机和端口分开填写，禁止用户名、口令、路径或查询串。每个端点可选该版本已发布的能力，例如 `property.temperature`、`event.alert`、`action.reset`。保留已有端点 ID 即可改地址，不能移入其他节点的端点。
- `/api/v1/nodes/preview` 预览登记、更新、删除影响。更新和删除在 `/review` 再次认证，`/save` 在写入前重验对象和影响。升级类型版本需另有类型查看权，不能降低版本或更换类型。删除保留历史修订和目录墓碑。引用未解除时禁止删除。节点与索引更新失败会一并回滚。
