# 开发与运行

Go 1.27.5，使用与 `go.mod` 一致的补丁版本，避免自动漂移可设 `GOTOOLCHAIN=local`。主服务只有一个模块，Go 依赖由 `go.sum` 验证。以下命令在仓库根目录执行。

```sh
CGO_ENABLED=0 go build -trimpath -o out/matrestra ./cmd/matrestra
out/matrestra modules
out/matrestra keygen ./master.key
out/matrestra migrate --data ./data --key-file ./master.key
out/matrestra serve --data ./data --key-file ./master.key --listen 127.0.0.1:7331
```

`keygen` 只在首次安装运行。请将主密钥安全托管在数据目录及构建目录之外。`migrate` 仅执行迁移。首次 `serve` 默认创建空间 `default` 和安装超级管理员 `root`。可由部署工具向首次启动进程注入 `MATRESTRA_ROOT_PASSWORD`，兼容 `ADMIN_PASSWORD`。未提供时从本机 `./data/initial-root-password.txt` 领取随机密码。要在网页操作，请构建配套控制台并在启动命令中增加 `--web-dir web/dist`。完整包和许可包请使用各自的前端构建目录。

如需用引导码创建普通管理员，在首次 `serve` 前运行 `setup-code`。已初始化的实例需要停机执行 `install-root` 才会增加安装账号。具体操作与恢复限制见[身份与会话](identity.md)。

`GET /healthz` 返回存活状态 `ok`，`GET /readyz` 返回接流量状态 `ready`。Ctrl+C 或 SIGTERM 停止接流量，给在途请求 15 秒完成。错误响应含 `code`、`requestId`，以服务端生成的 `X-Request-ID` 关联。启动诊断只返回安全类别，不回显配置、请求或内部错误。

安装超级管理员可在「模块管理 → 宿主配置自检」查看[实例运行指标](instance-metrics.md)。可用独立的只读采集令牌开启 Prometheus，默认关闭。

配置按命令行、环境、JSON、默认值依次取优先项。`--config FILE` 接收 `data`、`listen`、`keyFile`、`webDir`。对应 `MATRESTRA_DATA`、`MATRESTRA_LISTEN`、`MATRESTRA_KEY_FILE`、`MATRESTRA_WEB_DIR` 与 `--data`、`--listen`、`--key-file`、`--web-dir`。数据目录必填，监听默认 `127.0.0.1:7331`。检查目录权限、IP 和端口占用。未知字段、重复参数、无效端口在监听前失败。禁止将私密配置提交到仓库。

设备端另有一组需同时提供的可选参数 `deviceListen`、`deviceCert` 和 `deviceKey`，对应的命令行参数和环境变量见[独立设备入口](device-v1.md)。安装授权中心时请使用[对应的主程序和网页组合](license-center.md)。

## 变更与回归

- `api` 描述端点与 JSON 类型，`go generate ./api` 更新 `web/src/api/generated.ts`，提交生成物。管理端静态资源和可选 Agent 分别构建，服务端无需 Node、旧仓库、旧网关或外部模型。
- `internal/platform` 不导入业务实现。`internal/modules/<id>` 声明 manifest、domain、app、store、http、contract，按需要创建各层。领域和应用不依赖 HTTP，跨模块只能引入契约，通过 `internal/host` 装配。更换可选清单后先运行依赖检查。必需依赖决定顺序，可选依赖不主动安装。新增实现须重新编译。
- `internal/architecture` 检查各构建标签下的 Go 源、模块 SQL 文件和 SQL 字面量。表名在 manifest 中声明，跨模块只容许指向直接硬依赖的外键。使用静态参数化 SQL，禁止动态拼接标识符。SQL 解析器只用于检查，不随主程序运行。静态检查不能证明所有运行时行为，需同时审阅新契约和反例。
- 从源码打包含交付或 SSH 运维模块的控制端前，先在构建机运行 `go generate ./internal/host` 准备[目标机执行器](executors.md)。执行器随控制端交付，远端不进行编译。
- Linux x86_64 上运行 `bash tools/check.sh` 需要 Python 3.11+、Bash、Go、Git 和 sqlc 1.31.1。数据库迁移按模块分目录，`sqlc generate` 生成 `dbgen`，验证时一同检查。它执行来源与夹具测试、格式、生成物比对、架构反例、Go 回归、Linux 和 Windows amd64 无 CGO 构建，并在 PATH 为空的临时目录验证 Linux 进程。交叉编译不代表实际 Windows 启动测试。
