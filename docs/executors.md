# SSH 目标机执行器

## 从源码打包

在控制端**构建机**的仓库根目录运行以下命令。已有发行包的使用者可以直接检查目标机。

```sh
go generate ./internal/host
CGO_ENABLED=0 go build -trimpath -tags delivery -o out/matrestra-delivery ./cmd/matrestra
```

生成步骤用 Go 交叉编译 Linux 静态程序，默认包含 `amd64` 和 `arm64`。交付执行器随 `delivery`、`containers` 和 `complete` 打包。主机日志和运维共用另一个程序，随 `ops` 和 `complete` 打包。基础包与不含 SSH 的 `logs` 包均不携带这两个程序。切换代码版本、变更执行器或目标架构后，重新生成再编译控制端。生成的压缩文件不提交到 Git。打包检查 `python3 -B tools/packages.py` 在构建机校验实际二进制内的模块与执行器。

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

[主机文件日志](logs.md)使用现有文件权限，只读取 `/var/log/` 内获准的单链接普通文件。文件读取使用缓存的 Go 程序，逐级打开目录并核对文件描述符，保留历史偏移量、摘要与长行跳过标记。系统日志通过固定 SSH 脚本调用 `journalctl`，只读取消息及必要的游标、时间和启动标识。正常续读不上传程序。若目标机缺少 `env`、`timeout`、`head` 或 `journalctl --output-fields` 能力，在发送选择器之前改用缓存程序。两种路径均需可读取该单元的 `journalctl`。同一采集窗口的订阅者复用同一批数据。

[运维](operations.md)仅执行管理员配置的可执行文件和参数，沿用已有策略摘要和历史记录。内置诊断使用 `/usr/bin/uptime`、`/usr/bin/uname`、`/usr/bin/df`。提供 `env` 和 `timeout -s KILL` 时直接通过 SSH 执行这三条固定命令，预检与执行均无需上传程序。扩展命令仍由 Go 执行器运行。仅启用生命周期管理时才需 `/usr/bin/systemctl` 和对应权限。读写文件需要先准备指定根目录。文件读写不超过 16 KiB，写入前重验原件和基线。进程超时后终止进程组，标准输出与错误流分别限制，只有已确认的退出码 75 可进入人工重试流程。

完整装配中的[容器日志](logs.md#容器日志)使用 SSH 转发的 Docker Engine 只读接口。执行图任务、服务观测和运维事件从控制端记录读取。这些来源均无需传送执行器。

## 版本缓存

执行账号拥有可写的绝对路径 `$HOME`，且组和其他用户都不能写入该目录时，目标机可以复用程序。另需 `id`、`stat -c`、`mkdir`、`mv -fT` 和 `flock`。普通 Linux 及提供这些命令的 BusyBox 即可。家目录可以挂载为 `noexec`，实际启动仍需可执行的私有临时目录。

- 目录为 `$HOME/.matrestra-executors-v1/{delivery,ops}-<架构>/`，两级目录均为执行账号所有、权限 0700。构建与部署复用交付程序，需要执行器的主机日志与运维复用运维程序。每类每架构最多保留最近上传的两份程序 `current` 和 `previous`，权限为 0600。只存程序字节，不存凭据、请求、产物或日志。缓存不代表授权。
- 程序版本取决于解压后的 SHA-256。同账号、同类型和架构的并发调用在目录锁内检查版本。命中任一版本就跳过程序传输。首次使用、版本未命中或内容损坏时上传，校验通过后在同一目录内重命名发布。锁在业务执行前释放，执行结束后没有常驻进程。
- 家目录不可用、缓存路径或文件权限异常、缺少缓存工具时，仍可使用每次传送的私有临时副本。不要给共享目录放宽写权限。若重复传输，使用实际 SSH 账号检查上述工具、所属用户、权限、磁盘空间及目录锁支持。停用并确认没有在途任务后，可清理该账号的专用缓存目录。下次需要时会自动补传。

## 运行与故障处理

1. 控制端在已认证的 SSH 会话中运行固定的 `/bin/sh` 引导脚本。根据 `uname` 提供的平台选择包内程序，在控制端解压，发送长度、SHA-256、架构和模式。仅当目标机明确请求同一摘要时发送程序字节。请求内容不会拼到命令行。
2. 无论命中缓存还是首次上传，引导脚本都在私有临时目录检查本次副本的长度和 SHA-256，授予仅当前用户可执行权限。程序核对实际架构和操作类型，回报就绪版本。控制端收到匹配的回报后，再次检查业务授权、绑定与任务状态。只有复核成功才发送任务输入。结束时引导脚本清理本次副本和临时目录。强制断电后应先确认无在途任务再清理残留目录。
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
