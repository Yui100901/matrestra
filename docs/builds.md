# 项目 Shell 构建

可按需[试算交付容量](delivery-capacity.md)，了解源码归档和各项构建产物的占用。作业秘密与产物导出的隔离规则始终有效。

安装 delivery 或 complete，启用依赖。系统管理员用 `MATRESTRA_BUILD_HOSTS` 显式登记隔离的 Linux 构建机，默认没有任何机器可运行 Shell。例中的空间标识和指纹应替换为安装环境的实际值。

```json
[{"space":"space-id","fingerprint":"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","user":"ci"}]
```

要求 Python 3.10+、/bin/sh、可用的 /proc 和 memfd 封印。拒绝 root。使用低权限独立执行账号和独立网络，按需要进一步隔离到一次性虚拟机，限制进程、CPU、磁盘与外网。只允许运行受信任代码。临时工作目录和固定命令保护控制端，无法阻止同一账号的恶意程序访问其他同账号文件或主动外传数据。不要把生产权限、容器套接字、共享 SSH 密钥交给构建机。避免从不受信任的分支执行脚本。

1. 将已核对指纹的服务器以含 `summary` 的引用关联至项目环境。执行账号需要项目与资源读权、`projects.automate`、`nodes.read`、`ssh.read`、`ssh.use`、`vault.use` 和对应连接引用。授予维护人员 `delivery.configure`，授予运行人员 `delivery.build` 和图运行权限，均需要 `delivery.read`。
2. 「保存构建配置」直接登记项目引用、SSH 配置、脚本和超时（1–1800 秒），不会排队或运行脚本。修改时在「预览配置变更」中比对原配置与新配置，包括主机、脚本、重试条件和产物。确认一次后生成新修订，无需再次验证身份。构建图使用 `delivery.shell@1` 的 `profile` 输入，值为配置标识加 `@修订号`。修订变化或连接更新后，旧图拒绝发送。重新检查配置并明确发布更新的图。
3. 纯 Shell 可以省略 `repository` 和 `credential`。需要代码时使用[仓库锁](repositories.md)，运行主体必须具有 `delivery.checkout`，且与锁定人一致。[变更投递](gitea.md)的锁变量可绑到同名 repository 类型入口。凭据输入仅接受凭据标识加版本，必须为该成员附加 delivery 用途、job 类型、目标 `build.配置标识` 的当前引用。绝不把明文写入脚本、参数、输出或仓库。
4. 退出码为 0 且输出有效才算成功。步骤输出 `build` 是构建标识，`exit` 是整数，`value` 是单行非敏感文本（最多 1024 字符）。在结束节点显式绑定需要的输出。无须产物。不要把任意日志当成输出。普通构建保存最多约 16 KiB 合并日志并逐行脱敏，凭据构建禁止回传日志与文本输出。脱敏规则只能防止常见误操作。
5. 发送前先提交任务标记。断线、进程重启或回执不可确认时只查已存结果，`review` 表示需核对，请按任务标识和主机检查实际副作用。取消图只能阻止余下步骤，已发送脚本仍可能执行。确认无在途工作后才可重新发起独立运行。

### 保存接口与重试

新建配置直接向 `/api/v1/delivery/builds/apply` 提交 `profile`。编辑已有配置时，用 `/preview` 核对主机、连接修订与凭据版本，确认后向 `/review` 提交 `profile`，再用同一配置和返回的 `token` 调用 `/apply`。兼容先请求确认再新建的旧客户端。提交时提供的票据必须与本次操作匹配，不能用于其他修订。

新建构建配置、部署目标或首次登记迁移作业时，控制台为表单生成一个 UUID v4 作为 `requestId`。自行调用接口时也可提供此字段。响应丢失后重试同一表单请沿用原编号。若服务端已收到并保存，重试会返回冲突，请刷新列表核对，避免另建重复记录。

## 只重试已确认的临时失败

默认只执行一次。对没有外部写入、可安全重复的构建，先在「项目交付」复核配置并勾选允许重试（`retrySafe`），再在执行图的 `delivery.shell@1` 节点勾选「退出码 75 时重试」（`retryExit75`）。固定填写配置标识和修订，保持执行次数为 1，关闭失败后继续，不绑定作业凭据。发布、部署和设备指令不能使用此策略。脚本作者负责证明脚本可重复执行。

首次尝试加最多三次重试全部计入图预算。只在当前尝试有已落库的失败结果、退出码为 75 且没有产物时，依次等待 1、2、4 秒。运行详情显示等待状态、下一次尝试和每次操作编号。新尝试沿用原图版本和主体，重查权限、配置、主机和仓库锁。撤权、取消或修订改变时停止。超时、失租、结果不明及从查询恢复的回执不会触发下一次重试。

[模拟验收与复跑](pilot-completion.md)覆盖默认关闭、成功、用尽次数、撤权和重启。

## 变量字典

| 变量 | 值 |
| --- | --- |
| `MATRESTRA_RUN_ID`、`MATRESTRA_GRAPH_ID`、`MATRESTRA_GRAPH_VERSION` | 本次运行与封存的图版本 |
| `MATRESTRA_STEP_ID`、`MATRESTRA_ITERATION`、`MATRESTRA_TASK_ID` | 图内节点名、从 1 开始的迭代序号、全局作业标识 |
| `MATRESTRA_UPSTREAM_RUN_ID`、`MATRESTRA_SOURCE`、`MATRESTRA_PROJECT_ID` | 上游或父运行（无则空）、触发来源、构建所属项目 |
| `MATRESTRA_WORKSPACE`、`MATRESTRA_REPOSITORY_ID` | 本次独立目录、仓库锁标识（无则空） |
| `MATRESTRA_REPO_APP_DIR`、`MATRESTRA_REPO_APP_COMMIT` | 示例别名 app 的绝对目录和提交。每个别名独立大写 |
| `MATRESTRA_PARAM_count` | 名为 count 的单值参数，大小写保留，缺省且无默认值时不注入 |
| `MATRESTRA_MANIFEST` | 封印的只读 JSON 文件，含 parameters 与 repositories。保留类型、多选数组、带连字符的名称及空值。省略凭据 |
| `MATRESTRA_SECRET_FILE` | 仅显式绑定授权凭据时提供的只读文件，仅在子进程内可用 |
| `MATRESTRA_OUTPUT` | 供脚本写入单行非敏感结果的文件，禁止符号链接 |

```sh
cd "$MATRESTRA_REPO_APP_DIR"
python3 -c 'import json,os; print(json.load(open(os.environ["MATRESTRA_MANIFEST"]))["parameters"]["suites"])'
./test.sh
printf '%s\n' "$MATRESTRA_TASK_ID" >"$MATRESTRA_OUTPUT"
```

构建脚本通过文件描述符传入，使用 `/bin/sh -eu`。对子进程仅设置受控 PATH、HOME、TMPDIR、LANG 和上述业务变量。不要依赖旧系统的全局别名，禁止用 eval 拼接参数。多条并行分支按步骤区分结果，可以分别连接结束节点。

## 项目向导

在项目交付的构建配置页保存配置，可在项目向导选择 `BUILD_ONLY`。允许先保存未绑定配置的草稿，再从执行图绑定版本。勾选仓库锁后，入口要求传入 repository 类型的标识。只有装有部署步骤时，向导才提供 `BUILD_DISTRIBUTE` 和 `HISTORY_DEPLOY`。前者在同一执行图内连接构建和分发，后者只有历史产物入口与部署步骤，不会运行构建脚本。镜像功能属于选装模块，不随基础构建提供。

可选择新建或追加到已有的可编辑图。表单列出新增节点和实际绑定，重名节点与内部引用一起改名。点击「仅保存草稿」按当前修订直接保存。新入口默认暂停。请另行核对执行权限和实际步骤，在图上选择允许来源，预检并发布，按需要单独启用触发规则。
