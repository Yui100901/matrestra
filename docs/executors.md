# SSH 目标机执行器

## 从源码打包

在控制端**构建机**的仓库根目录运行以下命令。已有发行包的使用者可以直接检查目标机。

```sh
go generate ./internal/host
CGO_ENABLED=0 go build -trimpath -tags delivery -o out/matrestra-delivery ./cmd/matrestra
```

生成步骤用 Go 交叉编译 Linux 静态程序，默认包含 `amd64` 和 `arm64`。交付执行器随 `delivery`、`containers` 和 `complete` 打包。精简的基础包不会携带它。切换代码版本、变更执行器或目标架构后，重新生成再编译控制端。生成的压缩文件不提交到 Git。打包检查 `python3 -B tools/packages.py` 在构建机校验实际二进制内的模块与执行器。

混合架构可按实际机器设置 `MATRESTRA_EXECUTOR_ARCHES`，例如 `MATRESTRA_EXECUTOR_ARCHES=amd64,arm64,arm go generate ./internal/host`。还可选 `386`（i686）、`riscv64`、`ppc64le` 和 `s390x`。`arm` 对应 armv7l。控制端与目标机的架构可以不同。重新生成时会移除未选架构的旧文件。

## 目标机检查

准备 Linux、已核验主机指纹的 SSH 连接和以下基础工具。用实际执行账号运行，可在发起任务前检查命令和临时目录。无需安装 Python、Go 工具链、解压工具或常驻 Agent。

```sh
/bin/sh -eu <<'SH'
PATH=/usr/bin:/bin
export PATH
uname -sm
for bin in uname mktemp head wc sha256sum chmod rm rmdir; do
    command -v "$bin" >/dev/null || { echo "缺少 $bin" >&2; exit 1; }
done
umask 077
d=$(mktemp -d "${TMPDIR:-/tmp}/matrestra-check.XXXXXXXXXX")
trap 'rm -f "$d/probe"; rmdir "$d"' EXIT
printf '#!/bin/sh\nexit 0\n' >"$d/probe"
chmod 700 "$d/probe"
"$d/probe"
SH
```

[构建](builds.md)和[部署](deployment.md)使用专用非 root 账号。构建还需要可写的 `/tmp`、`/proc/self/fd` 和允许创建、封存及复核 memfd 的 Linux 内核与沙箱策略。预留源码、工作区及产物的磁盘空间。可先以无凭据的 `printf 'ok\n'` 步骤试跑，验证实际文件封存。业务脚本、健康探针和产物本身依赖的工具仍由项目提供。

## 运行与故障处理

1. 控制端在已认证的 SSH 会话中运行固定的 `/bin/sh` 引导脚本。根据 `uname` 提供的平台选择包内程序，在控制端解压，发送长度、SHA-256、架构、模式和程序字节。请求内容不会拼到命令行。
2. 引导脚本在私有临时目录检查长度和 SHA-256，授予仅当前用户可执行权限。程序核对实际架构和操作类型，回报就绪版本。控制端收到匹配的回报后才发送任务输入。结束时引导脚本清理程序和临时目录。强制断电后应先确认无在途任务再清理残留目录。
3. 构建执行器封存脚本、清单和可选凭据，复核不可写、不可伸缩和不可更改封存设置后才启动 `/bin/sh -eu`。任一失败都阻止脚本执行，凭据不会降级到普通临时文件。凭据步骤仍禁止回传文本日志、输出和产物。

| 提示 | 处理 |
| --- | --- |
| `executor_platform` | 检查目标系统、处理器架构和控制端包内程序。直接从新检出目录执行 `go build` 会缺少生成文件，请先生成再构建。 |
| `executor_start` | 检查执行账号、基础工具、临时目录可用空间及执行权限。传输不完整、摘要校验失败或缺少就绪回报也会阻止下发输入。 |
| `seal_unavailable` | 检查内核与容器策略是否允许 `memfd_create`、`F_ADD_SEALS` 和 `F_GET_SEALS`。无需切换目标机 Python。 |
| `review` | 回执不明时核对目标实际状态和历史记录。不要自动重发已派发的操作。 |

## #389 旧版环境诊断

仅排查仍运行旧版 Python 执行器的安装时，可用下列命令检查解释器。若缺失常量，旧版需切换到提供这些能力的发行版，或升级控制端。新版不会尝试回退到 Python。仓库开发、CI 的 Python 依赖见[本地检查](host.md)。

```sh
python3 -I -c 'import fcntl, os, sys; print(sys.version.split()[0], hasattr(os, "memfd_create"), [k for k in ("F_ADD_SEALS", "F_SEAL_WRITE", "F_SEAL_GROW", "F_SEAL_SHRINK", "F_SEAL_SEAL") if not hasattr(fcntl,k)])'
```
