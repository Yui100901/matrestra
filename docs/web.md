# 控制台开发

使用 Node.js 24.13 及以上的 24.x 和 npm。根目录运行 `bash tools/check-web.sh`，会按锁文件执行 `npm ci`、严格类型检查、Vite 构建和无头浏览器测试。需要 Go 和本地 Chromium 或 Google Chrome，可通过 `CHROME` 指定浏览器可执行文件。测试在临时目录生成密钥并启动独立服务，子进程 PATH 为空。

`web` 目录运行 `npm run dev` 可热更新，浏览器同源访问的 API 转发至回环地址 7331。生产构建用 `npm run build`，只部署 `web/dist`。使用 [主服务启动命令](host.md) 增加 `--web-dir web/dist`，也支持配置项 `webDir` 与 `MATRESTRA_WEB_DIR`。服务只提供首页、`/console` 下的深链和 Vite 资源，不开放目录列表或任意文件。运行时不需要 Node。未配置目录时只提供 API 和探针。

- `design/theme` 定义字体、配色、留白和控件高度。正文 14 px、标题 20 px，默认控件 36 px。粗指针或窄屏主要控件 44 px。应用全局只设置根变量、外边距和键盘焦点。
- `ui` 管页头、面板、文字状态与缺省状态，`patterns` 管复用布局和交互。`features` 装配页面。Ant Design 6 是唯一通用组件库。业务样式使用 CSS Modules。禁止全局覆盖组件库类名或依赖其他页面先挂载。
- `src/api/generated.ts` 从 Go 生成，升级接口运行 `go generate ./api`。生产入口不得引入合成数据。浏览器测试断开就绪探针后重试，同时检查手机导航、深链和 API 404 边界。
