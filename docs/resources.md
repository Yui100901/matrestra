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

## 分组与冻结目标

- 维护分组需要 `nodes.groups` 和全部原、新成员的 `nodes.manage`。场景角色是节点在场景中的描述，不参与人员授权。每组最多 500 台，列表仅显示拥有全部成员读取权的组。空组可编辑，不可冻结。
- `/api/v1/nodes/groups/preview` 给出新增、移除、场景角色变更和高风险目标。提交前在 `/review` 确认，再带票据调用 `/save`。每次变化递增修订，删除使用原名称、空成员和 retired 标志。移除组成员前，节点删除会被引用检查拦截。
- `/freeze` 必须提交刚查看的整组。冻结后，组修订、成员列表、角色和每个节点修订都被锁定。保守处理任何带高风险动作的节点，均要求另一人具备 `nodes.approve` 与全部读取范围，在 `/snapshots` 查看当前组最近 100 次请求内可见、仍匹配的快照，再用 `/approval/review` 和 `/approval` 确认。申请人不可自批。
- 申请人用 `/validate` 复验目标。复验同时检查实时人员状态、成员修订、有效期及双方授权，旧批准记录仅作历史证据。变更节点、成员或角色后重新冻结。该接口只检查目标，不能发出命令。后续执行器必须在执行事务内重新调用 RequireTargets，另行检查动作权限、许可与设备身份。

## 管理端

在 web 目录运行 `npm run check` 和 `npm run build:inventory`，依次生成 dist-directory 和 dist-inventory。使用 `npm run build:resources` 的 dist-resources 还可管理凭据。用与后端相同组合的目录作为 `--web-dir`。成员直接访问时仍需完整授权。

| 路径 | 用途 |
| --- | --- |
| /console/catalog | 搜索、历史状态、引用建议及当前页 JSON 导出。导出权限单独校验 |
| /console/node-types | 编辑属性、事件、动作与参数，预览兼容性，查看旧版本 |
| /console/nodes | 登记、多端点能力绑定、详情、更新与删除影响 |
| /console/node-groups | 增删成员、分配场景角色、冻结、独立审批和复验 |

`node tests/inventory.mjs` 在独立浏览器上下文与真实临时服务中发布两次，登记并更新双端点实例，完成一轮双人审批，验证改动使旧快照失效、引用阻止删除、导出不包含地址，并核查 320 像素视口。
