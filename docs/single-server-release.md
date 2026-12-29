# 从空项目到同机测试部署

对应 [#337 追加交付路径](https://github.com/Yui100901/matrestra/issues/337)。使用隔离 Linux 或 WSL 中的临时目录，从桌面控制台把一个合成站点部署到同一台测试机。原有[分机、生产审批和回滚演练](pilot-release.md)仍单独保留。

## 复跑条件

使用非 root Linux 账号、Go 1.27.5、Git、Node.js 24.13 以上的 24.x 和 Chromium。需要可执行的私有临时目录、`/bin/sh`、`/usr/bin/cmp`、[交付执行器要求的系统工具](executors.md)和允许封存 memfd 的内核。浏览器不在默认位置时设置 `CHROME`。在独立检出的仓库根目录执行。

```sh
set -eu
export CGO_ENABLED=0
export GOMAXPROCS=3
MATRESTRA_EXECUTOR_ARCHES="$(go env GOARCH)" go run ./tools/executors
cd web
npm ci
npm run build:delivery
npm run build:complete
node tests/single-server-release.mjs
node tests/single-server-release.mjs --preset
node tests/single-server-release.mjs --reject-probe
```

默认场景使用临时 Git SSH 地址及文件内容探针。`--preset` 在另一套空库中使用预置本地来源，不配置健康探针，对照[原 Docker 演练](../web/tests/pilot-ops.mjs)的设置。`--reject-probe` 故意使探针所需内容与站点不同，验证文件切换后健康检查失败的情况。各轮均使用临时密钥、独立数据目录和回环端口。脚本不接受服务器地址和真实凭据。

默认和探针拒绝两轮使用仓库已有的 `delivery,gitsshfixture` 测试构建，仅允许局部测试使用的回环 Git 来源。该构建不能交付。预置来源一轮使用普通 `complete`。正式程序拒绝在控制台登记回环 Git SSH 地址，不需要也不应修改正式配置。交叉编译时，用 `MATRESTRA_BIN` 指定对应轮次的 Linux 宿主程序，用 `MATRESTRA_TEST_DELIVERY_HOST` 指定同版 `go build` 生成的 `./web/tests/testdata/delivery-host` 测试程序。

[受限 SSH 服务](../web/tests/testdata/delivery-host/main.go)只接受平台内置的固定引导命令，执行实际传输的 Linux 交付程序。Git 端只对合成仓库提供只读访问。控制台登录、模块启用、测试凭据与个人引用、变量集合由夹具调用管理接口准备。以下业务操作由[浏览器](../web/tests/pilot-ops-release.mjs)完成，另用管理接口及[目录检查](../web/tests/single-server-release.mjs)比对结果。

## 核对顺序

1. 创建项目，设置构建目录和超时。添加 Git SSH 地址，核对指纹后保存，选用测试凭据并锁定主分支。记录锁标识与完整提交。随后把分支推进到内容不同的新提交。
2. 登记一台服务器，使用其端点专属凭据配置 SSH。核对独立读取的主机指纹，确认信任前不能发起连通测试，信任后只读连通成功。选择生产用途时应清除并禁用构建。保存“构建 + 测试部署”，核对主机指纹、目录和探针。默认场景另在接口层验证生产与构建兼任被拒，设置修订不变。
3. 登记目录产物和项目服务，创建测试环境，关联该服务器并绑定实例。在服务卡创建部署链，检查工作目录、变量集合与锁定版本，发布预检后手动启动一次。
4. 比较构建节点、部署节点、主机指纹、运行号、锁标识和原件提交。目标只应有一个版本，`sample/current` 应为指向 `versions/<部署号>/payload` 的相对链接。检查实际文件、执行位、目录摘要与环境变量文件。探针只读取当前站点并与批准内容逐字节比较，调用次数单独记在测试目录。
5. 从服务卡重新打开历史，核对激活版本和健康状态。定位部署步骤，导出原运行记录，在运行图分别定位构建与部署。回看不得新建运行、触发检出、重新连接执行器、重写链接或再次运行探针。
6. 若探针拒绝，服务卡应显示新版本已经激活、健康检查失败。回看时构建成功且部署失败，确认原切换仍在，不自动回退或重试。该轮在此结束。
7. 在成功场景中，另用一条仅构建的链引用历史目录继续构建。核对历史原件编号、新增文件与构建输入。部署数量、当前版本及原锁保持不变。

## 隔离演练记录

2026-12-29 04:10 UTC 起，使用 `0b00bd93` 的宿主与控制台，在 Ubuntu 24.04 WSL2、Linux amd64 非 root 账号上依次运行三轮。Windows 用 Go 1.27.5 交叉编译。浏览器为 Chromium 158，桌面视口 1344 × 870，Node.js 24.24.0。表内提交为前 12 位，临时运行号和部署号为末 8 位。

| 来源与检查 | 锁定提交 → 后续分支 | 运行号 / 部署号 | 实际结果 |
| --- | --- | --- | --- |
| 预置来源，无探针 | `f1cf1bea85d9` → `e73bfaccce25` | `NBVZF5XT` / `EJX5GPZ5` | 已切换，部署成功，健康未检查 |
| Git SSH，内容匹配 | `83099c27acf1` → `d2727714a51e` | `ZFLX43WN` / `5PK3X3EF` | 已切换，探针通过一次，部署成功 |
| Git SSH，内容不匹配 | `114d70e875ea` → `3ea56cd38c08` | `ZUS2RVUO` / `CGCT2DNL` | 已切换，探针拒绝一次，部署失败，未重发 |

三轮实际文件都来自锁定提交，按单文件目录格式独立计算的 SHA-256 均为 `a4e1f034acd171e80a7160be7fa8bc8ba476dc8fcbd7856666837e38dd590bb9`。回看时新建部署、Git 读取和执行器调用均为零。两轮成功后继续构建，部署数量仍各为一次。两轮带探针的测试均在接口层拒绝了同机生产与构建兼任。未对外部系统发令，无现场回切。

## 结果边界

遇到 SSH 指纹、提交、摘要、版本或探针记录不一致时，停止后续动作。保留脱敏证据并按运行号和部署号核对，不能靠重发使记录看起来一致。脚本退出后关闭测试服务并移除本轮私有目录。

这条路径验证合成文件站点、实际构建执行器和本地文件切换。同机账号能写构建区和部署区，只能运行受信任的脚本。夹具没有验证独立运维账号安装探针、外部 OpenSSH 配置、进程重载、真实业务健康接口、流量切换或生产审批。现场仍按 [#337](https://github.com/Yui100901/matrestra/issues/337) 逐项记录。
