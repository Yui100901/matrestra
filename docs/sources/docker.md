# 容器接口与依赖核查（#42）

2026-12-24 对照 [Veyops 固定基线](https://github.com/Yui100901/veyops/tree/82c347cb7f2eb77c7ed391a3223523b17ea15567) 的 `go.mod`，用 Go 1.27.5 的 `go mod download -json 模块@版本` 在临时缓存取回下列三个模块，核对 Origin、Sum、模块内 LICENSE 和 Go 版本。归档根目录均未发现独立 NOTICE 文件。

| 模块 | 标签与来源提交 | 模块校验和 | 许可、最低 Go |
| --- | --- | --- | --- |
| github.com/Yui100901/docker-manager/sdk | [sdk/v0.6.2](https://github.com/Yui100901/docker-manager/tree/332fc7a9b2c2bb36907322b64a89fabf977355c6/sdk) | `h1:wzrhc9oVYso1LSEdtQWEkd0yaOUnU73VehhVyvrtQKU=` | MIT，2025 Yui100901，1.27.0 |
| github.com/moby/moby/api | [api/v1.55.0](https://github.com/moby/moby/tree/b6c53c270450e3a0fd47c276ce1008f525e76884/api) | `h1:2/sexvQyqIWS8pRSCFddBfpW2qE7vR7FCL+vN8pxwMc=` | Apache-2.0，1.24 |
| github.com/moby/moby/client | [client/v0.5.1](https://github.com/moby/moby/tree/455591864a6e1b24d490f37b7041e730bfe03387/client) | `h1:tYNaJno4c0HXz12y5BiqEDy0rVTYkWzI26lGvnTMiJw=` | Apache-2.0，1.24 |

SDK 的 LICENSE SHA-256 为 `f165b91f18014f48a808da387ee5e2a3b6136969be86529a4aa39b53dc2aee25`。两个 Moby 模块均为 `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30`。若将来分发 SDK，需保留版权、许可、上游归属和适用的变更说明，并另查所有传递依赖。

## 选型与边界

- 旧版 `dockerendpoint` 提供已验证连接上的 socket 选择思路，`dockerinventory` 提供全量盘点思路，`registryapi` 提供独立 CA 信任思路。`apptransfer` 的停止态助手、`dockerrecreation` 的所有权与中断核对和 SSH 验收脚本的受限身份作为行为参照。未移植旧项目代码。
- SDK 的通用客户端、诊断、重建、清理及其依赖不进入新程序。只需固定能力集，选装模块使用 Go 标准库实现 [Engine API 1.48](https://docs.docker.com/reference/api/engine/version/v1.48/) 与 [Distribution v2](https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md) 的受限子集。SSH 使用项目已有的 `golang.org/x/crypto/ssh`。本次未增加第三方 Go 依赖。
- 目标为支持 1.48 的 Linux Docker，要求专用引擎、固定引擎 ID、平台、SSH 身份及 Unix socket。支持 linux/amd64 与 linux/arm64（默认或 v8），只验证实际运行过的环境。构建还要求 Engine 启用 v1 构建接口。只接受一个已核验的静态可执行原件，固定 `FROM scratch`、入口 `/app`、健康检查 `/app health`，无 RUN 和网络。
- 经典存储使用配置摘要，containerd 存储可使用清单摘要。导入保留无标签 OCI 布局与兼容的 docker-save 索引，校验实际引擎标识。私库使用单平台 OCI 或 Docker schema 2 清单摘要，校验配置、每层的大小与摘要、解压总量和 diff IDs。支持原始层和 gzip，最多 128 层，镜像与解压层分别限 64 MiB。导入重建无标签归档。镜像索引、外部层、自动重定向、Bearer 挑战和明文 HTTP 均不在支持范围。
- 受限 SSH 测试用一次性密钥和回环地址上的 Go SSH 服务，仅放行指定 socket 的 direct-streamlocal 请求。使用本地 Docker 作为测试环境，测试机需准备 Docker CLI、OpenSSL 和固定摘要的 Distribution 镜像。镜像仅供独立测试，不随程序分发。

在专用、可丢弃的非 root Linux 测试环境从仓库根复验。普通测试无需 Docker。集成测试会创建并删除临时镜像和回环私库，首次执行可能拉取约定摘要的 registry 镜像。

```sh
go test ./internal/modules/containers/... ./internal/architecture
MATRESTRA_TEST_DOCKER=isolated go test -count=1 -race -run '^TestPrivate$' ./internal/modules/containers/acceptance
```
