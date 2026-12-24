# 项目、环境与资源授权

在仓库根执行 `go build -tags projects -o out/matrestra ./cmd/matrestra`，按[初次启动](identity.md)建立空间，依次启用 catalog 和 projects。空目录也可以建项目和环境。添加节点等提供方时改用 complete，先启用目录和项目，再选择需要的提供方。无需授权中心、SSH 或设备协议。资源摘要与原值的边界见[资源目录](resources.md)。

在 web 目录运行 `npm ci` 与 `npm run build:projects`。服务启动时指定 `--web-dir web/dist-projects`。访问 `/console/projects`，新建项目后添加环境。选择环境并搜索目录，填写入口和字段，预览并验证身份后建立引用。在角色管理中配置用途和引用范围。具备成员与绑定查看权限的管理员可以从引用反查授权。工作台不会自动启用其他模块。

`node tests/projects.mjs` 在精简包和全量包分别创建临时实例，验证窄屏编辑、深链刷新与删除确认。全量包额外启用节点，另一个账号登记共享主机，再由项目维护人建立和解除引用。

项目只保存引用，不接管共享资源。在授权界面选择 projects，项目范围为项目 ID、workspace、workspace、项目 ID。引用范围为项目 ID、环境 ID、目标 ID、引用 ID。复制角色时不要用不必要的全范围授权。仅授予必要的用途和目录摘要读取权。

| 操作 | 所需权限 |
| --- | --- |
| 创建 | 空间级 projects.create |
| 查看、修改工作区 | 项目级 projects.read、projects.manage |
| 建立与移除引用 | 项目级 projects.link，建立还要对目标有 catalog.read |
| READ、LOG、SUBSCRIBE | 引用级 projects.inspect、projects.log、projects.subscribe |
| CONTROL、AUTOMATE | 引用级 projects.control、projects.automate |

创建引用不会自动分配使用权。使用时同时检查当前成员、目标目录、提供模块、环境、入口、允许字段、资源修订、能力版本与分组修订。授权反查沿用 IAM 的权限试算。关闭某个提供者不会删除历史引用。若节点已改版或分组发生变化，核查后解除并重建引用，按新标识重新授权。

## 管理接口

以下均为 `/api/v1/projects` 下的 POST 请求。

- `search` 先过滤权限，再分页。按 `keyword` 搜索，`offset` 从 0 开始，`limit` 上限 200。用 `detail` 读取当前项目、环境与授权可见的摘要。
- `preview` 接收 create、rename、environment、link、unlink 或 delete 变更。环境变更引用项目 revision 和环境 environmentRevision。工作区内任意变更都会提升项目修订。
- 建立引用、解绑和删除前，核对受影响的环境、引用和授权绑定，再用 `review` 进行二次验证。若选装的场景提供方报告仍有引用，须先处理这些关联。当前 P4 不包含场景提供方。用 `apply` 提交相同变更和一次性 token。权限撤销、目标修订或影响变化都会拒绝旧确认。多人编辑冲突返回 409。
- `check` 对单个入口、字段和用途做当前授权校验。它既不返回属性原值，也不发送指令。后续执行器必须在自己的事务中调用 RequireUse，并核查提供方自身的授权和风险策略。

解除关联保留其他项目的引用和目标。删除项目保留墓碑，仅清理本项目环境与引用。审计使用项目、引用、环境和修订标识。旧角色绑定不随项目删除，新对象不会复用旧 ID。可通过 `go test -count=1 ./internal/host -run '^TestProject'` 复验共享资源、范围隔离、修订与撤权。
