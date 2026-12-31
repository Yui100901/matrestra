# 节点代理的独立交付与撤回

适用于主动安装的 matrestra-node 1.x、设备协议 v1、状态格式 v1。主服务、许可客户端和 AI 助手不随包安装。先在隔离环境按[前台接入](node-agent.md)验证网络、身份和可信证书，确认旧进程已退出。不要复制另一台主机的身份。下文需管理员主动运行，脚本不会自行提权或开启入站端口。

## 构建和核对

在 Linux 构建机的仓库根目录执行 `bash tools/package-node.sh 1.0.0`。使用 Go 1.27.5、Python 3 和 sha256sum，生成 out/node/1.0.0 下 Linux 和 Windows 的 amd64、arm64 四个独立 ZIP 与 SHA-256 清单。每版用新目录。通过可信发布渠道独立取得并核对包摘要，解压后再校验 SHA256SUMS 和脚本。摘要不能证明来源。不要把未知包内附的摘要直接当成信任依据。以下 DIGEST 均为已核对的**可执行文件**摘要。构建不自动上传。

## Linux systemd

使用专用系统用户和同名组，不能登录、不能使用 sudo。以下为管理员会话示例，运行账户此前不存在时才执行第一行。脚本仅管理指定服务、程序和状态目录，不创建或删除账户。程序位于 /opt/matrestra-node，状态位于 /var/lib/matrestra-node。若使用内网 CA，放在单独的管理员只写路径，允许服务用户读取。服务启用 PrivateTmp 和 ProtectHome，不能从 /tmp、/var/tmp 或个人主目录加载 CA。

```sh
useradd --system --user-group --home-dir /var/lib/matrestra-node --no-create-home --shell /usr/sbin/nologin matrestra-node
sha256sum -c SHA256SUMS
bash manage.sh install ./matrestra-node DIGEST
runuser -u matrestra-node -- /opt/matrestra-node/matrestra-node init --state /var/lib/matrestra-node --origin https://HOST:PORT
runuser -u matrestra-node -- /opt/matrestra-node/matrestra-node enroll --state /var/lib/matrestra-node --space SPACE --type builtin.server --capability 1 --key-version 1
bash manage.sh start
bash manage.sh status
journalctl -u matrestra-node -n 30 --no-pager
bash manage.sh restart
bash manage.sh stop
```

安装后启用开机运行，首次手动启动前完成登记。已保留身份时跳过初始化和登记。v2 指标在安装命令末尾追加 `--metrics`，登记时按实际版本填写。需要明确开放只读诊断时再追加 `--diagnostics`，与采集相互独立。单位文件限制写入路径并禁用提权和自动重启。状态目录权限 0700，身份文件 0600。使用 journald 的容量、保留与轮转策略，限制日志组成员，不修改其他单元的全局设置。

## Windows 服务

使用 64 位 PowerShell 7.4 或更新版本的管理员会话和 NTFS。独立虚拟账户 NT SERVICE\MatrestraNode，无需交付账户密码。按组织要求签名和验证脚本。使用 Get-FileHash 的 SHA256 核对包与解压文件。

```powershell
.\manage.ps1 install -Binary .\matrestra-node.exe -Sha256 DIGEST
$exe = Join-Path $env:ProgramFiles 'MatrestraNode\matrestra-node.exe'
$state = Join-Path $env:ProgramData 'MatrestraNode'
& $exe init --state $state --origin https://HOST:PORT
& $exe enroll --state $state --space SPACE --type builtin.server --capability 1 --key-version 1
.\manage.ps1 grant
.\manage.ps1 start
.\manage.ps1 status
Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='MatrestraNode'} -MaxEvents 20
.\manage.ps1 restart
.\manage.ps1 stop
```

初装时不启动。仅管理员和 SYSTEM 可准备状态。登记完成后 grant 授予服务账户专用目录修改权并设为延迟自动启动，不授予程序修改权限。保留状态重装时跳过 init、enroll。启用指标时给 install 加 `-Metrics`，另选只读诊断时加 `-Diagnostics`。应用程序事件日志由系统管理，按站点策略设置最大容量、覆盖或归档，卸载不清除共享日志。服务只报告预定义状态，不记录凭据和原始请求。

## 升级、回退和卸载

1. 先在模拟终端核对本机回执。旧版本无法识别新增选项时，停机并保留身份卸载，按旧版参数重装，勿丢弃待核对的 diagnostic.json。核对当前账户、程序版本、原节点、设备身份、服务状态和待核对任务。先检查新版本兼容范围与可信摘要，备妥上一版。受保护的状态目录独立于程序。不得并行启动两份。
2. Linux 执行 `bash manage.sh upgrade ./matrestra-node DIGEST`，Windows 执行 `.\manage.ps1 upgrade -Binary .\matrestra-node.exe -Sha256 DIGEST`。校验失败不停止旧进程。替换前保留上一版与摘要。原先运行时，替换后尝试启动并检查服务状态，启动失败恢复旧程序。停止状态下只替换文件。服务存活不能证明已接入，必须刷新控制台确认新代次、最后通信、可选首报及无异常审计。主动下线或撤销后不要反复启动。
3. 应用层检查未通过时停止、核对回执，运行 `bash manage.sh rollback` 或 `.\manage.ps1 rollback`，按原状态启动并再次核对。回退仅替换节点二进制，不降级平台数据库或节点能力。改变采集或诊断选择需保留状态卸载再重装。
4. 执行 `bash manage.sh uninstall` 或 `.\manage.ps1 uninstall` 停止并撤除服务、移除受管程序，默认保留本机身份。确认永久退役时，先在控制台撤销并确认旧会话失效，再执行 `bash manage.sh uninstall --purge-after-revocation` 或 `.\manage.ps1 uninstall -PurgeAfterRevocation`。该选项表示管理员已核对撤销，不会代为请求管理 API。检查状态目录、账户、外部 CA 与备份的保留策略。删除文件不保证介质不可恢复。
5. 核对 Linux 的 systemctl、ss 或 Windows 的 Get-Service、Get-NetTCPConnection，检查没有残留进程和新增监听。仅在受控环境查看日志。对外只交付版本、架构、错误类别和匿名记录号。

## 验证边界

CI 的 Node service lifecycle 在临时 Ubuntu 24.04 和 Windows Server 2025 执行，仅接受 GitHub 托管的一次性运行器。测试用临时服务端、独立账号、随机注册码和本地 TLS。以对应提交的两项工作流结果为准。交叉构建和脚本语法检查不能代替服务验证。arm64、实际内网、现场账户策略、机器重启与长期保留另按 #586 验收。
