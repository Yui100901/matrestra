# 实例运行指标

安装超级管理员打开「模块管理 → 宿主配置自检 → 查看运行指标」，可以看到整套安装的设备交互、SQLite 连接池和 Go 运行状态。页面只在展开及点击「刷新指标」时读取。每次请求都重新校验当前会话、安装账号和 `platform.modules`。空间管理员即使有模块查看权，也不能读取跨空间计数。

## 选择入口

| 入口 | 用途 | 范围 |
| --- | --- | --- |
| `GET /healthz` | 主进程存活 | 只返回状态 |
| `GET /readyz` | 接收流量前确认未开始停服且数据库可连接 | 只返回状态，不保证写入和外部依赖可用 |
| `GET /api/v1/instance/metrics` | 控制台按需读取 JSON | 当前安装超级管理员的管理会话 |
| `GET /metrics` | Prometheus 文本采集 | 默认关闭，使用独立只读令牌 |

四个路径均在管理监听上。设备端口不提供这些入口。跨主机采集时使用经认证的 HTTPS 管理入口。若管理监听以 HTTP 在回环地址运行，在同机受控反向代理终止 TLS，限制来源并避免记录认证头和请求参数。采集器无需控制台账号、主密钥、数据库文件或 SSH 权限。

## 启用 Prometheus

第一次部署在数据目录和静态站点目录之外创建一个独立的新文件。以下路径仅作示例。先由部署管理员准备私有目录，保护文件权限。Windows 上另用 ACL 限制读取者。不要复用实例主密钥，程序也会核对两者不同。

```sh
out/matrestra keygen /run/secrets/matrestra-metrics
```

把该文件路径传给主服务的 `--metrics-token-file`，也可用 `MATRESTRA_METRICS_TOKEN_FILE` 或 JSON 的 `metricsTokenFile`。文件为 32 字节随机值的十六进制表示，在启动时读取。令牌格式、位置或权限错误会阻止这次启动，错误消息不回显路径或令牌。令牌轮换时，给主服务和采集器分别交付新文件，按原启停流程重启主服务、重载采集器，确认旧令牌失效后移除旧文件。去掉配置并重启即可关闭采集。

给采集器单独分发只读副本。示例配置如下。

```yaml
scrape_configs:
  - job_name: matrestra
    scheme: https
    metrics_path: /metrics
    scrape_interval: 30s
    authorization:
      credentials_file: /run/secrets/matrestra-metrics
    static_configs:
      - targets: ['admin.example.org:443']
```

只接受一个 `Authorization: Bearer` 头。不要把令牌放入 URL。采集令牌不能读取安装管理接口，管理会话也不能代替采集令牌。未启用时路径返回 404，凭据错误返回 401，管理入口拒绝非回环来源的明文连接。

## 如何解读

以下指标均带 `matrestra_` 前缀。累计值在主服务重新启动后归零。采集使用内存计数，不访问业务表，也不触发 WAL 检查点。指标只使用表中固定的维度，不附带空间、设备、主体、产品、文件路径、请求参数或错误内容。

| 指标 | 解读 |
| --- | --- |
| `uptime_seconds` | 本次管理服务初始化至今的秒数 |
| `go_heap_bytes`、`go_goroutines` | Go 堆对象占用与协程数量，另由系统监控采集常驻内存和磁盘余量 |
| `db_limit`、`db_open`、`db_in_use` | 按 `pool="read"` 或 `pool="write"` 分列连接上限、已打开、正在使用 |
| `db_wait_total`、`db_wait_seconds_total` | 各池累计等待次数与所有请求等待时间之和，后者可超过采样间隔 |
| `db_failed_writes_total` | 未提交的写事务，包含业务拒绝、取消和数据库错误。排障时同时核对业务审计 |
| `device_active` | 当前处于统一设备消息处理流程的调用数 |
| `device_exchanges_total` | 按 `result` 记录成功 `accepted`、拒绝 `rejected`、暂不可用 `unavailable` 和处理失败 `failed`。拒绝包含无效消息和重复请求。进入业务层之前已被传输层拒绝的请求不计入 |

例如，比较 `rate(matrestra_db_wait_seconds_total{pool="write"}[5m])` 与 `rate(matrestra_device_exchanges_total{result="failed"}[5m])` 的趋势。持续上升时先核对写池、主机资源和同期故障窗口。需要核实授权时延、席位数及重复执行时，请使用[逐笔对账的容量测试](capacity.md)，单个累计值无法给出容量结论。
