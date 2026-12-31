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
