# 控制台开发

使用 Node.js 24.13 及以上的 24.x 和 npm。根目录运行 `bash tools/check-web.sh`，会按锁文件执行 `npm ci`、严格类型检查、Vite 构建和无头浏览器测试。需要 Go、支持 Ed25519 的 OpenSSL、Python 3 和本地 Chromium 或 Google Chrome，可通过 `CHROME` 指定浏览器可执行文件。测试在临时目录生成密钥并启动独立服务。常规测试清空子进程 PATH，仓库检出用例保留 Git 所需的可执行路径。

`web` 目录运行 `npm run dev` 可热更新，浏览器同源访问的 API 转发至回环地址 7331。基础包构建用 `npm run build`，部署 `web/dist`。授权中心用 `npm run build:license` 生成 `web/dist-license`，容器版用 `npm run build:containers` 生成 `web/dist-containers`，全量包用 `npm run build:complete` 生成 `web/dist-complete`。各组合要与[对应主程序](modules.md)一起使用。使用 [主服务启动命令](host.md) 增加 `--web-dir web/dist`，也支持配置项 `webDir` 与 `MATRESTRA_WEB_DIR`。服务只提供首页、`/console` 下的深链和 Vite 资源，不开放目录列表或任意文件。运行时不需要 Node。未配置目录时只提供 API 和探针。

验收时使用空的输出目录。若同一组合多次构建，先确认生成目录里没有上一版资源。[资源核对](../web/tests/asset-files.mjs)从首页开始解析动态导入、CSS 和静态资源引用，再与 `assets` 实际内容核对。缺少文件或包含旧构建残留时，装配测试和 P5 摘要记录会报错。可在干净的工作目录复跑对应的 `npm run build:*`，勿把两次构建的资源合并到一起。

构建时按后端生成的装配清单选取接口路径，完整协议只参与类型检查。新接口族须在 [package-routes.ts](../web/package-routes.ts) 标明所属模块。[构建检查](../web/tests/assemblies.mjs)会对每个生成的接口路径检查是否符合装配清单，检索所有实际部署的 JavaScript 文件，包含延迟加载的业务页面。接口路径裁剪不替代后端权限检查。

- `design/theme` 定义字体、配色、留白和控件高度。正文 14 px、标题 20 px，默认控件 36 px。粗指针或窄屏主要控件 44 px。应用全局只设置根变量、外边距和键盘焦点。
- `ui` 管页头、面板、文字状态与缺省状态，`patterns` 管复用布局和交互。`features` 装配页面。Ant Design 6 是唯一通用组件库。业务样式使用 CSS Modules。禁止全局覆盖组件库类名或依赖其他页面先挂载。
- `src/api/generated.ts` 从 Go 生成，升级接口运行 `go generate ./api`。生产入口不得引入合成数据。浏览器用 `tests/accounts.mjs` 驱动真实空库和全量示例主服务，以两个独立上下文验证管理员、成员及跨空间边界。浏览器测试断开就绪探针后重试，同时检查手机导航、深链和 API 404 边界。

## 项目与交付控制台

项目工作台、项目交付、场景与操作、控制端应用、日志、分批运维和我的引用，按当前成员能够读取的结果说明下一步。查询没有命中时先清空条件，读取失败可以重试。只读账号会看到需要申请的权限，不提示其他成员是否已有记录。

例如在空的场景页点击“前往创建项目”，填写“办公区”后手动保存。可以先添加“测试”环境，再点“返回场景与操作并选中”。从项目交付也可以这样创建并返回。只传递项目编号，返回页重新读取该项目并检查权限。来源限于本人可访问的这两个页面。打开链接不会创建项目、分配权限或启动任何任务。

在 `web` 中执行 `npm run build:delivery` 可生成 `web/dist-delivery`，搭配同名 Go 编译标记。将两处 `delivery` 换成 `projects`、`engine`、`ssh`、`services`、`logs` 或 `ops` 即可选择其他组合。

- `node tests/engine.mjs` 在 engine 和 complete 上核对热键、模板、草稿冲突、入口、执行与预检。在首次进入、路由切换后返回和深链刷新后比较画布样式。每种装配以 100%、125%、150% 页面缩放核对 16 组视口下的属性与预检控件。
- `node tests/delivery.mjs` 在 delivery 和 complete 上使用本地测试仓库验证构建向导、审批权限和迁移草稿。`tools/check-web.sh` 另用两次 `TestReleaseConsole` 验证双浏览器会话的审批与回滚。真实 SSH 和 Jenkins 场景须另跑[隔离演练](jenkins-migration.md)。
- `tests/runtime.mjs` 的 `recordBuild` 记录被测程序和页面摘要。对 `index.html` 和 `assets` 文件按相对路径排序，每行写入文件 SHA-256、两个空格、路径和换行，再对整体取 SHA-256。

## 合成设计样板

在 web 目录运行 `npm run build:lab`。两次构建只在 `lab-core`、`lab-full` 模式装配样板入口，分别读取生成的 core 和 full 清单。使用独立测试数据目录，将主服务的 `--web-dir` 指向对应的 `web/dist-lab-core` 或 `web/dist-lab-full`。仅本地测试使用，禁止部署这两个产物。正式 `npm run build` 选择另一入口，自动检查禁止打入样例数据标识。

| 深链 | 验证 |
| --- | --- |
| `/console/roles` | U1 勾选与搜索半选，过滤子项时不可全选隐藏项，切换上级清空旧范围，确认危险权限，冲突时保留输入 |
| `/console/licenses` | U2 固定样板时钟，2,000 条分页检索，续期必须晚于原截止和当天，缩期与错误日期均不得保存 |
| `/console/graph` | U3 选中、编辑、缩放、保存、放弃与离开提醒，窄屏自动改纵向，放大后只在画布内平移 |

数据在当前页面内存中，刷新复位。可附加 `?state=empty`、`?state=disabled`、`?state=forbidden`、`?state=error`、`?role=viewer` 或 `?fault=conflict` 复现分支。默认的编辑和只读切换只模拟权限。全量样板使用 `?access=live` 时，U2、U3 通过真实会话和 `me/capabilities` 检查合成目标 A/test/A1/alpha 的授权，在保存前重新请求权限，并跟踪撤权。此时页面不提供模拟角色切换。`tests/live-lab.mjs` 验证只有 B 权限时不能修改 A。样板的许可和画布数据仍不落库，真实业务另由 #20、#29 验收。

正式控制台的角色、成员和授权与样板分包。`tests/authorization.mjs` 在三个浏览器会话中检查角色复制、筛选半选、冲突保留草稿、授予范围、双向试算、服务端拒绝和撤权。权限与范围来自后端。详见[角色与授权](roles.md)。

`tests/layout.mjs` 在两个构建中逐页检查首访、强刷、三种访问顺序和状态切换。每个倍率使用全新临时 Chromium 配置，分别以浏览器原生页面缩放 100%、125%、150% 检查重排。验证浏览器报告的像素比和实际 CSS 视口宽度，测试完成后删除临时配置。两个样板分别连接基础包和全量样例包。每个样板组合有 3 页 × (5 宽 × 3 倍率 + 320 宽) 共 48 项。校验页面横滚、面板溢出、主按钮可见尺寸、共享计算样式和普通文字在平面背景上的 4.5∶1 对比度。画布放大后的内部平移、隐藏文案与禁用控件另行审查。此方法不覆盖实际硬件触控或操作系统的字体放大。

手动核查时只对合成页面截图，使用仓库外本人独占的临时目录，按包、路由、宽度和倍率命名。核查布局、提示、遮挡和焦点后清理。流水线只记录包体积、交互耗时、断言及环境信息，不上传画面。实测在 Linux x86_64、Node 24.22.3、Chromium 156 完成。角色变更冲突、续期失败和未保存离开均有可重复的交互用例。
