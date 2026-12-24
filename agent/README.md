# matrestra-agent

选装的一次性 TypeScript 适配进程，独立于主机任务 Worker。主服务构建不调用 npm。Agent 无运行时依赖，不访问模型、凭据、数据库、管理会话或业务命令。按[来源核查](../docs/sources/README.md)保留标准流转换方式，协议和实现独立编写，只支持版本 1。

## 构建与安装

仅需本目录。构建使用 Node.js 24.13 至 24.x、npm 11.6.2 及锁文件中的 TypeScript 5.9.3。安装目录仅供运行账号读取。保留随包的 LICENSE。

```bash
npm ci --ignore-scripts --no-fund --no-audit
npm run build
npm test
npm pack
tar -xzf matrestra-agent-0.1.0.tgz
node --permission --no-addons --disable-proto=throw package/dist/worker.js --stdio
```

最后一行等待第一帧。在无管理端、源码、node_modules 或编译器的机器上，Node.js 和解压后的包即可运行。npm 包的命令名为 `matrestra-agent`。使用新目录安装新版本，对照握手、一次完整问答和取消结果后再切换平台配置。回退时恢复匹配版本，禁止用旧会话重放工具。没有 Node IPC、旧网关和常驻进程模式。

## 版本 1

每帧为 UTF-8 平面 JSON 对象，以单个 LF 结束。每行最多 1 MiB，不含 LF。每帧均携带 `version: 1`、`sessionId`、`requestId` 和 `kind`，两个标识均为 1–64 个 ASCII 字母、数字、下划线或短横线。主机生成临时关联标识，不传登录令牌。以下字段为各自的额外字段。重复键、附加字段、无效 UTF-8、乱序和标识不一致均失败。

| 方向 | kind | 额外字段 |
| --- | --- | --- |
| 主机 → 进程 | hello | `budgetMs` 为 1–60000 的整数。等待握手最多 5 秒，握手后所有步骤共享剩余预算 |
| 进程 → 主机 | ready | 无 |
| 主机 → 进程 | prepare | `mode` 为 chat、diagnosis 或 draft，`question` 至多 16 KiB 非空文本，`context` 至多 64 KiB 已授权脱敏文本 |
| 进程 → 主机 | request | `system` 与 `user` 两段文本。主机负责模型选择、网络访问与授权 |
| 主机 → 进程 | complete | `content` 至多 128 KiB 的非空模型回复 |
| 进程 → 主机 | result | 问答与诊断返回 `text`，草稿只返回 `draft` 原始 JSON 对象文本，留给主机做严格校验和预览 |
| 主机 → 进程 → 主机 | cancel → cancelled | 握手后可以取消，无额外字段 |

示例输入逐行发送。平台应在读到对应应答后再发下一帧。

```jsonl
{"version":1,"sessionId":"s1","requestId":"r1","kind":"hello","budgetMs":3000}
{"version":1,"sessionId":"s1","requestId":"r1","kind":"prepare","mode":"chat","question":"下一步检查什么？","context":""}
{"version":1,"sessionId":"s1","requestId":"r1","kind":"complete","content":"核对运行记录。"}
```

每进程只接受一轮。成功和正常取消退出码 0，参数错误 64，报文或提前 EOF 错误 65，输出流故障 70，超时 75。主机另行强制截止和回收。标准错误只有固定摘要，不记录报文、提示词、回复、异常堆栈或凭据。不可信的进程输出必须由主机单独校验，不能充当批准、执行请求或业务回执。
