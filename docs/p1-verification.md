# P1 工程基础验收

2026-12-23 · [规划总览 #1](https://github.com/Yui100901/matrestra/issues/1) · [验收工单 #11](https://github.com/Yui100901/matrestra/issues/11)

本次验收覆盖工程基础、三个开发安装组合、真实管理员控制台、合成对象上的授权与独立审批。[逐项记录](verification/p1.json) 包含 R1–R7 和 U1–U3 的输入、反例、实际结果、测试名及构建摘要。R 与 U 的结论只覆盖 P1，后续里程碑需用对应真实模块复验。

## 构建和环境

验证提交 [`694ceba`](https://github.com/Yui100901/matrestra/commit/694cebab52b121f440c515d38edc045925e3ec02) 来自 [#67](https://github.com/Yui100901/matrestra/pull/67)。见 [GitHub 验证记录](https://github.com/Yui100901/matrestra/actions/runs/51323365510)。历史提交均由合并提交保留。下表为本地干净检出的构建记录，摘要包含当次构建的版本信息。

- Linux x86_64，Go 1.27.5、sqlc 1.31.1、Python 3.12.14。主程序使用 `CGO_ENABLED=0` 和 `-trimpath`。服务进程在空 PATH、临时目录、随机回环端口和独立密钥下运行。
- Node.js 24.22.3、npm 11.19.1、Chromium 156.0.8078.79，无头模式。使用独立浏览器配置、合成身份与临时数据库。Node.js 只参与控制台构建和测试。
- 三包均从空库启动。基础包只含 platform 和 iam。notes 增加样例模块，full 再编入 reports。对比时仅启用 notes，reports 保持停用。

| Linux 程序 | 字节 | 初装表数 | SHA-256 |
| --- | ---: | ---: | --- |
| core | 19,872,787 | 29 | `ab549a1e54b5e789831d5ccb5e73f94e21c15545e4ce0286e14362d189506a16` |
| notes | 19,893,959 | 33 | `b7720df5191a0b826ac61860a547f8d69fa5ec57cbbffeb1ce91c03cab17dc1c` |
| full | 19,895,184 | 35 | `6008dc79505942b2d850645b0f0d36601cd69ac7b6947c05e82eda55106b5b42` |

表数按 SQLite 的 `sqlite_schema` 统计，包含版本表及内部表。基础包未链接两个可选模块，不含其页面描述、实现和初装表。样例包完成登录、首次改密、角色复制、分配、可见范围查询、真实后台作业落库与停用后拒绝。全量包只开启相同模块时结果一致。

## 工单和复验依据

| 范围 | 本轮结果 | 实现与测试 |
| --- | --- | --- |
| #2–#4 来源和约束 | 固定基线重建 1,161 条索引。Veyops 21 个模块、566 个路由项，Nexus Core 99 个 HTTP 注册点。1,728 条跨域边完成归属核对。合成输入与反例可独立生成 | [来源清单](sources/README.md)、[决定](decisions.md)、[样例](acceptance.md)，PR [#51](https://github.com/Yui100901/matrestra/pull/51)–[#52](https://github.com/Yui100901/matrestra/pull/52) |
| #5 主程序 | Linux 实际启停与探针成功。缺失配置提前失败。Windows amd64 交叉编译成功。架构检查含跨域表访问和 HTTP 依赖反例 | [工程约束](host.md)、[边界测试](../internal/architecture/boundary_test.go)，PR [#53](https://github.com/Yui100901/matrestra/pull/53) |
| #6 数据 | 空库、重复启动、迁移、锁等待、并发读写、外键与事务回滚通过。损坏备份、错误密钥或缺文件不能恢复。隔离恢复后需显式对账，旧会话失效 | [存储测试](../internal/platform/store)、[独立进程验证](../tools/smoke.py)，PR [#54](https://github.com/Yui100901/matrestra/pull/54)–[#55](https://github.com/Yui100901/matrestra/pull/55) |
| #7 作业与审计 | 写入失败回滚，重启后重新投递可去重。旧租约、外部结果未知和队列满各有对应处理。满队列的部署请求返回 429，不追加作业 | [后台测试](../internal/platform/work)、[接口测试](../internal/host/objects_test.go)，PR [#56](https://github.com/Yui100901/matrestra/pull/56)、[#64](https://github.com/Yui100901/matrestra/pull/64)、[#66](https://github.com/Yui100901/matrestra/pull/66) |
| #8 模块 | 三包裁剪和相同启用集合对比通过。依赖阻塞、过期确认、排空重启、原回执和不补跑定时触发均有反例 | [模块测试](../internal/host/modules_test.go)、[成包验证](../tools/package_access.py)，PR [#57](https://github.com/Yui100901/matrestra/pull/57)–[#58](https://github.com/Yui100901/matrestra/pull/58)、[#67](https://github.com/Yui100901/matrestra/pull/67) |
| #9 设计系统 | 两种样板共 96 项原生页面缩放检查。首访、强刷、交叉导航、错误恢复、键盘、触控模拟、焦点和普通文字对比度均通过 | [浏览器验证](web.md)、[交互步骤](../web/tests/flows.mjs)，PR [#59](https://github.com/Yui100901/matrestra/pull/59)–[#60](https://github.com/Yui100901/matrestra/pull/60)、[#67](https://github.com/Yui100901/matrestra/pull/67) |
| #10 身份 | 并发初始化仅一次成功。空间切换、同名成员隔离、临时口令、禁用、撤销、退出与订阅失效均已验证 | [身份控制台](identity.md)、[HTTPS 测试](../internal/host/account_http_test.go)、[浏览器测试](../web/tests/accounts.mjs)，PR [#61](https://github.com/Yui100901/matrestra/pull/61)–[#62](https://github.com/Yui100901/matrestra/pull/62) |
| #11 权限 | 11 个内置角色、复制改名、完整范围、组变更、委派上限、并发管理员、授权来源、到期撤权和升级拒绝通过。合成审批 8 路并发仅消费一次 | [角色与委派](roles.md)、[审批测试](../internal/host/reviews_test.go)、[分组测试](../internal/host/groups_test.go)，PR [#63](https://github.com/Yui100901/matrestra/pull/63)–[#67](https://github.com/Yui100901/matrestra/pull/67) |

## 升级与并发

从 [#62](https://github.com/Yui100901/matrestra/pull/62) 的 `305f9a1`、[#63](https://github.com/Yui100901/matrestra/pull/63) 的 `350e692`、[#64](https://github.com/Yui100901/matrestra/pull/64) 的 `9870609`、[#65](https://github.com/Yui100901/matrestra/pull/65) 的 `5e1e342` 四个合并提交分别构建 `lab_full`。逐一用 `go version -m` 确认版本和干净检出后，用旧程序建库、创建初始管理员并登录，再换到本次程序连续启动两次。四次均保留成员和空间，原有权限不变，角色、授权及委派上限不重复创建。升级测试使用 [upgrade_iam.py](../tools/upgrade_iam.py)，不涉及旧产品的数据库导入。

主服务、IAM、存储和工作队列通过 Go 竞态检测。队列反馈和角色复制改名的后续改动分别复跑 R2 和 R1 竞态检查。两种可选编译标签各运行 62 个 Go 测试，无跳过项。另将本次提交编译为独立的主服务测试程序和 IAM 测试程序，34 项和 1 项均通过，摘要随 R1–R7 记录保存。

## 浏览器

五档宽度为 390、568、1280、1440、1920，原生页面缩放为 100%、125%、150%。每包的每页另测 320 宽。对比了三种访问顺序、表单焦点、危险操作文字提示和异常状态。许可样板在 320 宽的触控模拟中完成输入复核和续期，画布缩放限定在内部视图。

| 构建 | JS 与 CSS 字节 | 各文件 gzip 后合计字节 | 2,000 项筛选到末条 |
| --- | ---: | ---: | ---: |
| 管理端 | 779,271 | 264,830 | 不适用 |
| 基础样板 | 812,588 | 270,704 | 135 ms |
| 全量样板 | 812,806 | 270,776 | 124 ms |

筛选耗时仅代表此次本地交互。U1–U3 的摘要按构建目录中所有文件的相对路径升序生成。每行拼接文件 SHA-256、两个空格、相对路径和换行符，再计算整份清单的 SHA-256。

## 复验命令

在验证提交上执行。来源核对需要两个固定版本所在的并列仓库。其余检查不需要旧项目。工具和环境要求见[主程序](host.md)及[浏览器](web.md)说明。

```sh
python3 -B tools/inventory.py --sources ..
bash tools/check.sh
bash tools/check-web.sh
CGO_ENABLED=0 go test -count=1 -tags lab_notes ./...
CGO_ENABLED=0 go test -count=1 -tags lab_full ./...
go test -race -count=1 -timeout=20m ./internal/host ./internal/modules/iam/app ./internal/platform/store ./internal/platform/work
```

复核逐项记录时，在同一干净提交上分别编译主服务和 IAM 的测试程序。主服务使用 `lab_full`，IAM 人员标识单测使用默认构建。将下列输出保存在临时目录，测试后清理。

```sh
tmp=$(mktemp -d)
CGO_ENABLED=0 go test -trimpath -tags lab_full -c -o "$tmp/p1-host.test" ./internal/host
CGO_ENABLED=0 go test -trimpath -c -o "$tmp/p1-app.test" ./internal/modules/iam/app
sha256sum "$tmp/p1-host.test" "$tmp/p1-app.test"
(cd internal/host && "$tmp/p1-host.test" -test.v -test.count=1 -test.timeout=20m)
(cd internal/modules/iam/app && "$tmp/p1-app.test" -test.v -test.count=1 -test.timeout=20m)
```

升级复验时，分别在四个旧合并提交和验证提交的干净检出中执行 `CGO_ENABLED=0 go build -trimpath -tags lab_full -o "$output" ./cmd/matrestra`。每次将 `output` 设为仓库外不同的绝对路径。用 `go version -m "$output"` 确认提交和 `vcs.modified=false`。随后在验证提交上对每个旧程序执行 `python3 -B tools/upgrade_iam.py "$previous" "$current"`，其中两个参数分别为旧程序和验证程序的绝对路径。

## 未实测与后续复验

- Windows amd64 只完成交叉编译，未运行。基础程序为 20,022,784 字节，SHA-256 为 `4f605e9620f87ab8558b79c848d898bafd8737ace102ec8d4701a2a01c16dd36`。未测其他操作系统、处理器或浏览器，也未测实体触控和系统字体缩放。
- P1 的对象、审批、许可续期和画布使用合成场景。同人校验覆盖同一账号的独立会话和共享人员标识的身份反例。未接入外部身份系统。角色编辑与试算界面归 #12，真实许可、图执行和生产发布分别由 #20、#29、#41 复验。
- 本次未接生产资源，未验证最终五种业务精简包、外部设备、AI Agent 或长稳负载。未发布版本，未切换流量。
