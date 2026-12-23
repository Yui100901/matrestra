# 资源目录与作用范围

目录只保存空间内的资源标识、提供方、类别、名称、完整范围、修订和历史标记。端点、地址、属性值、凭据和业务明细不进入索引。提供方在自身写事务里调用目录接口。目录拒绝更换来源、改写已绑定的范围、跨空间引用、旧修订以及复活墓碑。引用由原提供方按修订撤回。存在引用时禁止删除，列表不展示其他域的引用细节。

## 只安装目录

运行 `CGO_ENABLED=0 go build -tags directory -trimpath -o out/matrestra ./cmd/matrestra`，按[初始化说明](identity.md)启动并启用 `catalog`。给成员授予完整对象范围的 `catalog.read`，导出时同一角色还需 `catalog.export`。空间管理员不自动有权查看明细。未接入资源提供方的新库目录为空。

在 `/api/v1/catalog/` 下使用 POST JSON。`search` 返回授权后的 `items` 和 `total`。`suggest` 永远排除历史条目。`export` 复核独立权限，使用相同的筛选和分页并写审计。三者都支持 `keyword`、`kind`、`offset`、`limit`，默认每页 50 项，最多 200 项。关键字按空白分词，忽略大小写，所有词均需匹配。名称相同时按稳定标识排序。`includeRetired` 默认关闭。无权的资源不占分页名额，不增加计数。

`me.scoped` 仅用于可见入口。调用时模块从数据库解析目标和完整授权范围。业务提供方向 IAM 提供对象清单以支持授权和试算，示例部署、操作和审批接口不接受这些对象。

`go test -tags directory -count=1 ./internal/host -run TestCatalog` 覆盖过滤顺序、试算、跨空间、引用修订与历史。`python3 -B tools/packages.py` 独立启动各组合，核对代码、迁移、初装表和接口。
