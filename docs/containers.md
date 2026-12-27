# 容器管理、镜像交付与应用迁移

接入一台 Docker 主机即可查看它已有的容器、镜像与卷，检查退出原因并执行启停。容器可以由 Compose、命令行或其他系统创建，无需先在平台部署一次。

[工单 #42](https://github.com/Yui100901/matrestra/issues/42) 支持按摘要交付单平台镜像，以及把一台专用 Docker 主机上的应用恢复到另一台隔离主机。可恢复范围包括镜像、可核对的运行配置和本地命名卷。先在测试环境演练停写、恢复和人工处置，再安排生产窗口。

## 安装

使用 Go 1.27.5 和 Node.js 24.13 以上的 24.x，从仓库根目录构建匹配的主程序和控制台。

```sh
mkdir -p out
go generate ./internal/host
CGO_ENABLED=0 go build -trimpath -tags containers -o out/matrestra-containers ./cmd/matrestra
(cd web && npm ci && npm run check && npm run build:containers)
out/matrestra-containers modules
```

按[主服务启动](host.md)指定 `--web-dir web/dist-containers`。也可使用 `complete` 和对应的前端。依次启用 `catalog`、`nodes`、`vault`、`ssh`、`projects`、`engine`、`delivery`、`containers`。升级已有实例先看[备份与迁移](storage.md)和[委派上限](roles.md#升级后的新权限点)。

- 仅做文件交付时选择 `delivery`，无需 Docker。其二进制、页面、表与步骤目录均不含容器实现。在选装版中停用 `containers` 会隐藏镜像步骤并阻止新操作，已登记的数据保留。
- 控制端运行时无需本地 Docker CLI、守护进程或 Node.js。未配置主机策略仍能启动，页面显示无可用主机。有关 SDK、许可、版本和协议选择见[来源核查](sources/docker.md)。

## 镜像管理

打开「项目与交付 → 镜像管理」并选择项目。未接入服务器时，可先用「配置项目镜像仓库」添加项目默认仓库。项目里已有 Docker 主机时，也可从容器管理或镜像清单跳到这里。

### 浏览仓库并拉取镜像

1. 在「项目镜像仓库 → 项目仓库配置」填写 HTTPS 地址和单个镜像路径，例如 `registry.example.com` 与 `team/orders`。公开仓库可匿名读取。推送时选择用户名和凭据，按页面生成的目标在凭据管理中分配交付凭据。切换仓库、用户名或内网地址后重新核对授权。
2. 保存后可测试连接、分页浏览标签，或输入具体标签核验清单摘要。当前支持单平台 Distribution v2 仓库。暂未支持独立令牌服务登录或多架构索引选择。
3. 测试服务器默认继承本项目仓库，也可在服务器的「仓库配置」单独设置。选择仓库来源，再选择标签，先核验摘要，最后确认拉取。标签变化时需要重新核验。主机预配置的仓库只读。
4. 切换到服务器来源，按名称、镜像 ID 或容器查找镜像。点开镜像查看标签、大小、创建时间和关联容器。可添加标签、移除多个标签中的一个、推送或删除。删除会检查全部容器引用，包括已停止容器，不支持强制删除。

### 离线交付和回收

- 跨机复制时，在来源镜像点击「导出镜像」，确认后在操作记录打开镜像包，选择「导入到服务器」。还可下载 tar 文件。下载需独立的 `containers.archive` 权限。
- 从本机导入时，上传 `docker save` 生成的单镜像 tar。服务端核验配置与镜像层并加密保存。可以选择多个相同平台的项目目标。上传只创建镜像包，确认导入才会写入主机。原归档的标签不会自动覆盖主机标签。
- 「批量导出与回收」可多选镜像，逐项预览。确认后依次执行测试目标的操作。生产目标在操作详情单独提交审批，生产镜像包不可导入测试目标。
- 「创建测试容器」用于试运行内置健康检查、未声明数据卷的镜像，使用默认入口、只读根文件系统和隔离网络，不映射端口。业务服务仍需按项目部署流程发布。

## 在控制台接入 Docker

1. 在[节点管理](ssh.md)为 Linux 服务器配置非 root SSH 账号，核验主机指纹。主机需支持 Docker Engine API 1.48，平台为 `linux/amd64` 或 `linux/arm64`。确认 SSH 服务允许 `direct-streamlocal@openssh.com` 转发，且该账号能访问 `/var/run/docker.sock`。无需开放 Docker TCP 端口。
2. 在项目内为服务选择这台服务器，登记部署目标。打开「容器管理」(`/console/containers`)，选择项目，点击「接入 Docker 主机」。目标列表为空时，可从「管理项目服务」返回补充。
3. 选择部署目标，核对环境和 SSH 指纹。点击「检测引擎」通过 SSH 只读查询 Docker 信息。核对引擎 ID 和平台后点击「确认接入」，立即生效，无需重启主服务。
4. 选择主机并点击「刷新清单」。如果检测失败，先核对部署目标是否仍有效、SSH 用户和套接字权限，再核对引擎是否已被其他项目占用。生产目标还需按[部署规程](deployment.md)配置探针。

**接入范围是整台引擎。** 有相应权限的项目成员可以查看或控制该引擎已有的容器。每个 SSH 指纹和引擎 ID 只能接入一次。普通 Docker 套接字可能授予等同主机管理员的权限，请使用项目专用引擎。如果要指定其他套接字或预置私库，接入前先看下方的宿主预配置，避免在线登记与预配置重复。

## 查看和控制容器

- 清单显示最近一次查询的结果。按名称、ID、镜像标签或端口查找。点击「需关注」筛选健康检查失败、正在重启、状态为 `dead` 或非零退出的容器。
- 点击容器名称查看配置与挂载、完整 ID、端口、重启次数、启动时间或退出码。可以复制当前地址分享给有权限的同事。地址中的 `project`、`target`、`container` 分别指项目、部署目标和完整容器 ID。
- 已创建或已退出的容器可以启动。运行中的容器可以停止或重启。自动删除的容器不提供这些操作。停止和重启会中断服务，Docker 等待 15 秒后可强制终止进程。
- 点击动作先预览，核对主机、容器、状态及影响。测试环境确认一次后执行，生产环境须申请、独立审批后执行。执行前若容器已经重启或状态发生变化，请刷新清单重新预览。如果执行结果不明，先核对主机现场和操作记录，避免重复执行。

## 跨机迁移与宿主预配置

跨机恢复才需要两台独立主机。两端都使用默认套接字且无需私库时，可以按上方步骤分别接入。以下示例适用于自定义套接字或私库。

1. 选择两台独立 Linux 主机，每个项目独占各自的 Docker 引擎。要求 Engine API 1.48，平台为 `linux/amd64` 或 `linux/arm64`，两端一致。镜像构建还需要 Docker 的 v1 构建接口。不要把克隆的引擎 ID、共享数据目录或同一个套接字当作两个目标。
2. 优先使用专用的 rootless Docker 和非 root SSH 账号。访问 Docker 套接字具有控制该引擎的权限，普通 rootful Docker 的套接字可能等同主机管理员权限。严格限制账号来源、可访问的目录和套接字。确保 SSH 服务支持 `direct-streamlocal@openssh.com` 并仅允许需要的转发。仅做容器操作时无需远程 shell。不要暴露未认证的 TCP Docker 接口。
3. 在每台主机的可信控制台获取完整 SSH 主机指纹，并用实际 SSH 账号查询指定套接字。将 `x86_64` 映射为 `amd64`，`aarch64` 映射为 `arm64`。登录另一套 Docker 上下文得到的 ID 不可代用。

```sh
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256
docker --host=unix:///run/user/1000/docker.sock info --format '{{.ID}} {{.OSType}} {{.Architecture}}'
docker --host=unix:///run/user/1000/docker.sock version --format '{{.Server.Version}} {{.Server.APIVersion}}'
```

4. 按[SSH 接入](ssh.md)登记节点和凭据引用，通过独立渠道核验指纹。在[项目环境](projects.md)授权自动化使用该服务器的摘要字段（`AUTOMATE`、`summary`）。在项目内登记两个[部署目标](deployment.md)。下例用 `MATRESTRA_DEPLOY_HOSTS` 预配置部署主机。
5. 在主服务配置 `MATRESTRA_CONTAINER_HOSTS`。部署策略决定主机的测试或生产分类。容器策略进一步限定空间、项目、引擎、平台和套接字。每个指纹和引擎 ID 只能出现一次。下面是对应同一项目的测试配置，所有标识、路径、登录用户和指纹都需换成实际值。环境变量各自接收完整的 JSON 数组。

`MATRESTRA_DEPLOY_HOSTS`

```json
[
  {"space":"space-id","fingerprint":"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","user":"ci","root":"/srv/releases","stage":"test","revision":1},
  {"space":"space-id","fingerprint":"SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB","user":"ci","root":"/srv/releases","stage":"test","revision":1}
]
```

`MATRESTRA_CONTAINER_HOSTS`

```json
[
  {
    "space":"space-id","project":"project-id","revision":1,
    "fingerprint":"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
    "engine":"source-engine-id","socket":"/run/user/1000/docker.sock","platform":"linux/amd64",
    "registry":{
      "id":"team","host":"registry.example.org:5443","repository":"team/app",
      "username":"publisher","caFile":"/etc/matrestra/team-ca.pem",
      "credential":"ABCDEFGHIJKLMNOPQRSTUVWXYZ","version":1
    }
  },
  {
    "space":"space-id","project":"project-id","revision":1,
    "fingerprint":"SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
    "engine":"target-engine-id","socket":"/run/user/1000/docker.sock","platform":"linux/amd64"
  }
]
```

不使用私库的主机省略 `registry`。上例支持在源端使用私库和跨机导入导出。若目标也要从该私库拉取，给第二项添加相同的 `registry`。策略、受信 CA 或凭据版本变更时递增对应 `revision`，重启主服务，复核已登记的部署目标，再刷新清单和预览。旧确认不能转用新配置。

## 角色与生产保护

| 操作 | 所需权限及约束 |
| --- | --- |
| 读取项目记录 | 同一项目的 `projects.read`、`delivery.read`、`delivery.artifacts`、`containers.read` |
| 连接引擎 | 另需项目目标的 `projects.automate`、节点的 `nodes.read`、`ssh.read`、`ssh.use` 及 `vault.use` 和本人可用的当前 SSH 凭据引用 |
| 检测和接入引擎 | 另需项目的 `containers.bind` 和 `delivery.targets` |
| 启动、停止、重启 | 另需 `containers.control`。生产变更还需走申请、审批和执行流程 |
| 镜像和私库 | 另需 `containers.image`。仅在执行图中操作时需要图权限。私库读写需本人的指定版本引用，拉取和推送限测试目标。生产本地镜像操作须独立审批 |
| 停写打包或恢复 | 分别增加 `containers.capture` 或 `containers.restore`。所有打包和生产恢复执行时验证身份，测试恢复只需确认实际影响 |
| 申请和执行生产变更 | 另需 `delivery.request`、`delivery.execute`，仅限人员账号。由原申请人执行一次 |
| 独立审批 | 项目读取权限加 `containers.approve`、`delivery.approve`。审批人须具有不同的人员、成员和主体标识 |
| 核对中断结果 | 项目读取权限加 `delivery.reconcile`。只读核对还需目标连接权限，解除锁前必须独立核实现场 |

生产目标在部署策略中设置 `stage` 为 `production`，并按文件部署规程登记管理员控制的 `probe`。容器本身以 Docker HEALTHCHECK 判定健康。生产变更逐次预览、提交、审批、执行，打包和恢复分开审批。预览自创建起有效 30 分钟，排队不会延长有效期。执行时重验申请人、审批人、授权来源、主机与项目修订。执行图不能替代生产审批。生产包只能恢复到生产目标。

清单查询和预览只读。提交申请不执行远端操作，直接送交独立审批。批准生产操作会授权原申请人执行，需要核验审批人身份。打包可能中止写入并导出业务数据，生产恢复和容器启停会影响生产负载，执行人需在本次操作中验证身份。驳回、撤回、恢复到测试目标和结束跟踪均展示实际对象与后果，可取消或确认一次，无需登录密码。核对不明结果时，「只读核对」直接查询并更新记录，不会重发操作，旧任务仍活跃时不能核对或结束跟踪。

控制台通过 `/api/v1/containers/decision-preview` 校验审批意见和实时准入。需要凭证时，`/review` 根据已保存的目标与动作决定验证方式，`/apply` 在写事务中重新检查并消费凭证。跨对象、旧修订、失效会话或改变意见都不能沿用原凭证。

## 通过统一日志查看容器输出

使用 `complete` 装配并启用服务监控、统一日志及容器管理。在容器旁点击「查看日志」可携带项目、部署目标和容器名打开[统一日志](logs.md#容器日志)。还没有对应日志源时，按需登记并启用后查看脱敏输出。查询经原有 SSH 连接转发到已固定的 Docker Unix 套接字，只调用只读接口。无需开放 Docker TCP 端口或在目标机上传程序。按完整容器 ID 绑定只读取该实例，重建后需要重新登记。选择按名称跟踪后，同一引擎中同名重建的容器可以继续采集。

## 私库

使用独立的 HTTPS Distribution v2 仓库和最小权限 Basic 账号。`host` 只填主机名及可选端口，`repository` 填小写仓库路径。`caFile` 是主服务可读的绝对 PEM 路径，指定时只信任文件中的根证书，省略时使用系统信任库。不跟随重定向，不使用明文 HTTP、Bearer 质询或外部层。

在[凭据管理](vault.md)保存密码，选择交付用途（`delivery`）。将**凭据标识**填入 `credential`，版本填入 `version`。为每名使用人绑定连接类别（`connection`），目标为 `registry.` 加策略中的 `id`，上例为 `registry.team`。同一空间同一私库标识必须保持一致。轮换时重新分配引用并更新策略。不要把密码或认证头写入 JSON、执行图、审批说明或故障日志。

在“容器管理”选择测试主机，展开“私库标签核验”。输入标签，核验后复制 **清单摘要**。解析会读取清单、配置和层并检查平台。若证书、权限、摘要或平台不匹配，先排查配置。重新拉取时沿用原摘要，即使发布标签已经移动也不会切换版本。

## 镜像步骤

每个步骤都填 `project`（项目标识）、`target`（部署目标标识加 `@` 和修订号）、`platform`（目标平台）。从页面复制完整标识。单次步骤超时 300 秒。

| 步骤 | 其他输入 | 输出 |
| --- | --- | --- |
| `containers.build` | `artifact`，同项目同平台的单个可执行文件原件，流式生成构建上下文 | `image`，本机镜像摘要 |
| `containers.push` | `image` 和发布标签 `tag` | `manifest`，上传后核实的清单摘要 |
| `containers.pull` | `manifest`，完整的 `sha256:` 摘要 | `image` |
| `containers.export` | `image` | `package`，已加密的项目镜像导出记录 |
| `containers.import` | `package` | `image` |
| `containers.deploy` | `image`、未使用的名称 `name` | `container`，通过健康检查的隔离测试容器 ID |

在[执行图](graph-compiler.md)中可把构建的 `image` 绑定到推送步骤，再把 `manifest` 绑定到拉取步骤，最后用拉取的 `image` 部署。无私库时使用导出和导入传递镜像。导出的镜像包不含卷，应用包另从清单生成。

- 构建使用固定 `FROM scratch` 配方，原件须为可独立运行的 Linux 程序。入口 `/app`，每两秒执行 `/app health`，单次超时一秒，重试三次。构建过程中不执行项目命令。测试部署使用只读根目录、无外部网络、无挂载的健康检查配置。
- 本机摘要随存储后端可能为配置摘要或清单摘要。平台同时校验两者及层的原始与解压后摘要。只处理单平台 OCI 或 Docker schema 2，支持普通和 gzip 层，最多 128 层。拒绝多平台索引。导入不修改同名标签。
- 执行图的镜像构建、导出导入和私库推拉按流传递内容。清单、配置和控制响应仍需符合协议约束。按项目规模给构建机、主服务临时盘和数据盘、目标 Docker 引擎和私库预留空间。主服务暂存加密层，逐层复算传输摘要与解压后摘要，重新组装无标签归档。导入包在调用引擎前完成校验。传输中断后先核对目标机镜像及任务状态，再决定是否重试。

## 停写与卷备份

1. 打开 `/console/containers`，选定项目、主机并点击“刷新清单”。核对引擎、平台、容器完整 ID、镜像、配置、挂载模式和命名卷的关联容器。启动参数和环境变量仅显示数量。切换主机或查询失败时旧清单会清空。单个引擎限 512 个容器、512 个镜像、1024 个卷。
2. 迁移前排空流量并按应用规程刷新缓冲区、完成事务或做原生备份。另行确认没有宿主进程、外部调度器或共享存储写入。Docker 清单无法证明数据库事务已提交，也无法发现任意宿主进程写入。无法排除外部写入时暂停迁移。
3. 支持无特权、只读根目录、无外部网络、无自动重启、丢弃全部能力且禁止提权的服务。要求能重建入口、用户、工作目录、环境、标签、停止和健康检查配置。使用明确的本地命名卷。拒绝绑定挂载、外部卷驱动、嵌套挂载、隐式镜像卷、设备、资源限制等无法按原配置重建的情况。预检不合格时先在独立环境调整应用。不要直接改变在用服务的隔离设置。
4. 在应用所在行选择“预览打包”，说明停写与恢复安排，点击“预览影响”。预览只读。核对源容器、镜像、配置摘要和全部卷。按对应环境的审批要求完成“停写并打包”。镜像导出后再次核对源和写入者，再按容器 ID 请求停止，给应用 15 秒退出。异常退出、停写后仍有写入者、状态缺失、卷身份变化、短时重启或事件历史不足都会阻止生成可用包。执行中不要在该引擎启动其他服务。
5. 复制通过从未启动的临时容器完成。对每个源卷以只读、`volume-nocopy` 方式挂载，核验后回收助手。最多 8 个卷，合计 32 MiB 普通文件、4096 个条目（含目录）。保留目录、文件内容、普通权限、数值属主与属组、文件的秒级修改时间。拒绝链接、设备、特殊位、扩展属性等。带卷应用快照仍采用内联格式，其中镜像及解压层各限 64 MiB，整个应用包编码后最大 144 MiB。
6. **源容器停止后不会自动启动**。即使中途失败也要先查看实际状态。若取消切换，由值班人员确认只有一个写入端，再按应用规程恢复源服务。

以下是可用于隔离演练的容器参数。先准备未使用的名称、空的本地命名卷 `app-data` 和固定摘要的本机镜像。应用须能在只读根目录下运行、响应停止信号、把数据写入 `/data` 并内置健康检查。

```sh
docker --host=unix:///run/user/1000/docker.sock create \
  --name demo-app --network none --read-only --cap-drop ALL \
  --security-opt no-new-privileges --cgroupns private --ipc private \
  --mount type=volume,source=app-data,target=/data,volume-nocopy \
  "$IMAGE_DIGEST"
```

## 在隔离目标恢复

在成功的打包记录选择“恢复到新主机”。选定另一台已授权的同平台引擎，指定尚未使用的容器名，重新预览。确认源引擎、新引擎、来源应用包、目标名称、镜像和配置摘要，以及每项“源卷 → 目标卷”映射。新卷名由操作标识和序号派生。再次核对生产分类和切换窗口。

恢复前和执行时都校验应用包及其来源。系统验证加密封装、预期摘要、格式、镜像和每棵卷文件树，先检查目标名称可用，再按需导入镜像。仅对本次操作新建且标识、随机预留值和空目录均匹配的卷写入。所有卷写完后再次逐个读回并比对，创建隔离容器，核验运行配置和卷关联，再启动并等待健康检查，最长 60 秒。已有容器或卷即使同名也不能作为覆盖目标。

恢复成功后刷新新主机，核对容器身份、镜像、挂载路径和健康状态。在隔离环境执行应用本身的功能及数据核验。流量切换、外部网络、DNS、业务数据补偿与旧主机下线由现场按变更计划另行执行。切换后产生新数据时，先评估回退所需的数据同步。

## 回执不明和中断恢复

项目记录显示操作 ID、申请人、审批人、修订、时间和执行图运行标识。可用操作 ID 在审计中核对 `containers.*` 事件。禁止将请求体、私库响应、原始 inspect、卷文件或密钥贴入日志。

| 现场情况 | 处理 |
| --- | --- |
| 未开始，授权或策略已变化 | 复核授权、凭据、目标和项目修订，重新预览。原批准不能复用 |
| 已开始后进程退出、断网或租约丢失 | 保留操作 ID 和现场，等待工作进程接管。重启后不会重发已登记的写入。恢复和测试部署可执行“只读核对” |
| 已恢复且健康，回执丢失 | 检查操作标签、摘要、容器配置、挂载、卷归属和健康。运行期间数据可能已前进，只读核对不会把旧包写回 |
| 卷复制中断、健康异常或状态仍不明 | 主机保持锁定。按操作标签 `io.matrestra.operation`、`io.matrestra.package` 和目标清单核对现场。保留未完成卷和异常容器，不要直接重试或批量清理 |
| 打包、镜像推送等缺少可信回执 | 单独核对源容器、卷、私库清单和执行图。旧任务确已停止且处置记录完整后，由有权人员填写现场说明并选择“结束跟踪”。这会解除锁，保留现场，不会将记录改成成功 |

作业仍处于运行或排空状态时先按[作业对账](work.md)处理。残留的 `matrestra-copy-` 助手应在确认从未启动、已无人使用且与本次迁移相关后按完整 ID 单独处置，保留卷。需要再次恢复时重新申请并使用新名称。禁止以修改数据库、删除锁或跳过审批的方式重试。

镜像导出和应用包以实例子密钥和 AES-256-GCM 加密，并绑定空间、项目、操作和摘要。新导出的镜像包分块写入数据目录下的 `files/containers-v1/`，每块绑定顺序，SQLite 保存经认证的引用和总长度。启动时回收没有包记录的残留文件。旧镜像包和带卷应用包仍从 SQLite 读取。恢复时必须包含文件目录。升级前请准备完整快照，旧程序不能读取新分块。包内可能含环境、配置与业务数据。按[离线备份和恢复](storage.md)保护整个数据目录、验证快照并单独托管实例密钥。另行备份服务策略和 CA，预留数据库、WAL、备份和解压所需空间。只有数据库快照无法替代对未打包的 Docker 卷做备份。模块停用不删除包。

## 验收与复跑

- [双机验收记录](https://github.com/Yui100901/matrestra/actions/runs/51605140144)使用两个独立托管运行器，源端 Docker 28.0.4，目标端 Docker 29.4.2。工作流仅传递合成应用包，目标验证引擎 ID 不同、源镜像不存在，拒绝损坏包，恢复后核对卷、配置、镜像与健康，再修改目标数据并验证重连不会覆盖。合成包仅用于协议互通测试，实际项目包还需通过实例加密校验。
- [私库和迁移复验](https://github.com/Yui100901/matrestra/actions/runs/51607414462)覆盖 9、26、71 字节临时密码，验证错误密码、不受信任的 CA 和标签移动。受限 SSH 测试只允许访问指定 Unix socket，拒绝交互会话和其他路径。云环境另用 rootless Docker 29.9.2 验证六步执行图、凭据轮换与健康部署。
- 宿主测试覆盖真实 SQLite、项目权限、生产独立审批、撤权、损坏、过期、失租后重开数据库和只读核对。浏览器用两个会话验证移动与桌面界面，远端由测试替身提供。未在客户生产主机或真实 ARM64 硬件上演练。
- 从仓库根运行 `bash tools/check.sh` 与 `bash tools/check-web.sh`。没有 Docker 时常规验证自动跳过真实引擎用例。仅在可丢弃的非 root Linux amd64 实验机上执行下面的命令。需要 Docker CLI、可用的 `/var/run/docker.sock`、OpenSSL 和固定摘要的 Distribution 镜像。两个命令顺序执行。

```sh
MATRESTRA_TEST_DOCKER=isolated go test -count=1 -race -v -run '^Test(Capture|Private|Deploy)$' ./internal/modules/containers/acceptance
MATRESTRA_TEST_DOCKER=isolated go test -count=1 -race -v -run '^TestContainerGraphOnEngine$' ./internal/host
```

双机复验用 [Container transfer 工作流](../.github/workflows/containers.yml)。仅使用生成的测试应用和临时凭据，禁止把真实项目包作为工作流产物上传。
