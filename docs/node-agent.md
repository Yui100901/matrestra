# 服务器节点代理

在内网主机上由管理员明确安装、启动 `matrestra-node`。它向指定的[设备 HTTPS 入口](device-v1.md)发起 TLS 1.3 请求，不开监听端口，不接收管理密码、SSH 凭据、商业 Key 或 AI 配置。仅登记连接不会申请席位、运行命令或声明主机健康。原有 SSH 可独立使用。

## 前台接入

1. 先更新服务端并启用 catalog、nodes、identity 和 https。检查独立设备端口、域名和证书有效期，校准两端时间。管理端口不能代替设备端口。使用已有服务器或登记一台服务器，记下节点编号。可没有 SSH 端点。
2. 用 Go 1.27.5 从仓库根目录构建。选择低权限专用账户，在它独占的本地文件系统中初始化。下例只展示命令格式。内网 CA 用 `--ca` 指定仅含可信证书的 PEM 文件，使用系统信任根时省略它。用受管理员保护的绝对路径，禁止让其他用户替换 CA、上级目录或程序。

   ```sh
   CGO_ENABLED=0 go build -trimpath -o out/matrestra-node ./cmd/matrestra-node
   out/matrestra-node init --state ./node-data --origin https://device.example:7443 --ca /etc/matrestra/ca.pem
   out/matrestra-node public --state ./node-data
   ```

3. 在「设备接入」选择该服务器，粘贴公钥。核对预览中的节点、修订、SHA-256 指纹前 16 个十六进制字符和连接影响。管理员完成复核后，安全交付一次性注册码及同屏四项参数。已签发的公钥不能重用。按实际值替换下例中的参数，注册码在提示后输入，终端不回显。非交互场景由受保护的管道写入单条注册码后关闭输入，禁止将码放进参数、历史、环境变量或日志。

   ```sh
   out/matrestra-node enroll --state ./node-data --space SPACE_ID --type builtin.server --capability 1 --key-version 1
   out/matrestra-node run --state ./node-data
   ```

4. 若选人工准入，等另一位有权人员在有效期内批准后再运行 `run`。刷新详情核对同一设备、HTTPS、会话代次、最后通信和截止。每分钟续签一次。Ctrl+C 或 SIGTERM 停止，最多用 3 秒尝试断开。正常重启只需 `run`，重新挑战取得新代次。

## 状态、兼容和恢复

- Unix 目录限运行账户所有，权限 0700，状态文件 0600。Windows 先在 NTFS 配置专用目录，所有者与允许访问的主体仅限运行账户、SYSTEM 和本机管理员，子项继承。目录只存必要配置、设备私钥与身份、登记阶段及锁。私钥以文件权限保护，建议使用加密卷。校验和仅检测损坏。勿上传、共享或复制目录到其他主机。状态损坏先停机核对，原件不可恢复时先撤销再换新目录和新密钥。
- 仅向服务器类型发出带 `server: true` 的登记。服务端在消费前检查实际节点类型、传输和登记绑定。连接时带 `exclusiveServer: true`，拒绝抢占有效会话。旧服务端会拒绝未知字段，需先升级服务端。普通客户端不发送这两个可选字段，继续使用原协议。一个目录只能运行一个实例。进程崩溃后请等待 15 分钟空闲截止或由管理员核对后强制下线。
- 网络不可用时随机退避，最长 60 秒，单次请求最多 10 秒。短暂失联先续签，超过空闲期须重新挑战，期间代次改变立即停止。身份被拒绝时不反复登录。强制下线后核对原因，确需恢复时手动启动。撤销、封禁、轮换或恢复备份后先按[身份规则](devices.md)处理。轮换时用新目录初始化并登记新公钥，保留同一服务器记录。
- 证书或协议错误时核对独立端口、服务证书链、主机名、时钟与版本，不关闭验签。登记结果不明时禁止重复发送，先在服务端核对证明和审计。若无法取得已登记的身份引用，撤销或轮换后使用新目录重新发码。明确拒绝时核对空间、类型、能力和密钥版本、公钥及码有效期。
- 服务端故意统一返回认证拒绝，实际原因以管理端的身份状态、最后变更和审计为准。不要将原始报文或状态文件附到工单。

## 复跑

```sh
go test -count=1 -tags resources ./internal/host -run '^TestHTTPSNode|^TestDeviceRegistration|^TestDeviceSessions'
go test -race ./internal/nodeagent ./sdk/terminal
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o out/matrestra-node.exe ./cmd/matrestra-node
```

主机测试使用临时 SQLite、真实回环 HTTPS、临时证书和独立账号。命令测试通过同一入口函数跑两次启动和退出，SDK 测试推进服务时钟验证续签、过期、抢占、强制下线和撤销。节点单测用模拟传输验证退避、取消及代次变化，另用不受信任的真实 TLS 服务验证拒绝。交叉构建不代表 Windows 实机、系统服务或客户网络验收。

## 从服务器管理进入

- 打开「服务器管理 → 接入服务器」，填写名称，勾选「保存后接入节点代理」。仅出站的主机不填 SSH 地址。已有服务器直接打开「节点代理」，无需再建一条。SSH 和代理各自显示状态。
- 「刷新接入」会重新读取接入、权限和可见的监听配置。安装管理员可打开「检查监听与证书」。普通成员请向管理员核对设备入口。具备对应节点的 identity.read 才能看见设备状态。按「核对身份与接入操作」进入同一节点的接入详情，按需签发、人工批准、强制下线、撤销、轮换或封禁。操作前核对固定节点、修订、指纹和影响。失联或提交结果不明时先核对状态及审计。
- 注册码弹窗列出该节点的登记命令，注册码单独显示。关闭后不能再次查看。过期或丢失时请更换密钥后重新签发。设备证明不等于获批准入。只有使用代理独占连接且当前设备通道有效才标为代理在线，其他终端的会话单独说明。最近通信按当前密钥版本保留，连接断开后历史时间不能证明在线。有效读数另按观测权限和新鲜度判断。
- 升级时应用身份模块的 007 迁移。已有会话默认为普通终端，代理重连后显示其通道。关闭代理可停止进程并撤销身份，原 SSH 配置保留。运行网页回归时在 web 目录构建 resources 组合，再执行 `node tests/node-agent.mjs`。

## 可选的只读主机指标

使用 sensors 或 complete，启用 telemetry。身份模块的 008 迁移默认将既有会话标记为未启用采集。在「接入服务器」勾选服务器 v2，或由有节点管理和类型读取权限的人员编辑内置 v1 服务器并核对升级。若已有设备引用，先停止代理并撤销接入身份。升级不改节点编号，不能降回旧版本。复核 SSH 绑定及引用原修订的任务。使用新目录按 v2 发码登记。只需连接时可继续保留 v1。

在节点上明确运行 `matrestra-node run --state ./node-data --metrics`。去掉参数重启即可停采。仅内置服务器 v2 的独占 HTTPS 会话可声明此能力。设备准入不授予属性查看权限。在服务器详情核对「节点代理」，需要目标节点的 telemetry.read 才能查看读数。无数据、未开启、等首报、过期和权限不足单列。失联后时间与值仅代表已收到的样本。

| 观测 | 单位与口径 |
| --- | --- |
| system / architecture | 运行系统与二进制目标架构，只允许枚举值 |
| cpu | %，约 250 ms 两次计数之差。Linux 取 /proc/stat，扣除 idle 和 iowait，guest 不重复相加。Windows 取 GetSystemTimes，扣除 idle |
| memory | %，物理内存总量减可用量占总量。Linux 用 MemAvailable，Windows 用 GlobalMemoryStatusEx |
| disk | %，系统卷总量减总空闲量占总量。Linux 用根文件系统 statfs，Windows 用 Windows 目录所在卷的 GetDiskFreeSpaceExW |
| cpu_status / memory_status / disk_status | ok、permission、reset、empty 或 unavailable。缺失时不上报伪造的零值，页面不拿上轮数值补齐本轮缺项 |

不读取进程参数、用户文件、环境变量和日志。网络流量、非系统卷和服务状态不在本次范围。容器看到的系统计数可能反映宿主机用量。Windows 大型系统的 CPU 口径受处理器组限制。

采集与续签独立。连接后立即采样，每轮结束等待 60 秒。采集预算 3 秒，超过预算丢弃，阻塞的系统调用返回前不再调度该轮。每轮最多 8 个标量请求，总发送预算 8 秒，超过 10 秒的本机样本不再发送。无离线队列，重连先传当前读数。设备 SDK 串行签发请求。服务端复核设备、代次、能力和字段，按观测号去重，按采样时间与序号防倒序。150 秒后过期。服务端使用已有观测历史和审计保留规则，满负载单机每天最多约 11520 条观测，部署前核算存储和备份。采集停用不清空历史。

### 验证范围

Linux amd64 云环境连续四次快照耗时 250.6 至 251.7 ms。与同一秒的 vmstat 1 2、free -b、df -B1 对照，CPU 平均 33.24% 与 33%，物理内存 8.77% 与 8.77%，系统盘 8.52% 与 8.52%。同窗口抽查建议 CPU 误差不超过 5 个百分点，内存、磁盘不超过 1 个百分点。负载剧烈变化时同步采样窗口复查。该记录仅代表本机，不能推断现场容量。

```sh
go test -race -count=1 ./internal/nodeagent/... ./sdk/terminal
go test -tags sensors -count=1 ./internal/host -run '^TestHTTPSNodeMetrics|^TestHTTPSObservations|^TestBuiltinServer'
cd web && npm run build:sensors && node tests/node-agent.mjs sensors
```

浏览器用实际进程和回环 TLS 验证开关、重启、首报、权限与撤销。计数器错误、时间推进和网络中断含合成用例。Windows amd64 只交叉构建，仍需同窗口用系统性能计数器、可用物理内存和系统卷总空闲复测，按 #586 归档。
