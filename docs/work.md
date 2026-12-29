# 本地命令、消息与后台任务

## 事务边界

- 使用 `work.Bus.Change` 将本地命令、必需审计和引用型消息写入同一事务。需要从已有事务提交时调用 `Audit`、`Publish`、`Enqueue` 并向外返回所有错误。审计仅使用内部标识、固定动作与结果码。`History` 需同时给出已授权空间和因果标识。
- 一个事件可面向多个消费者，按消费者与消息 ID 去重。重复提交会回滚整个命令。进程提交后退出，重启仍可处理待投递行。消费时在同一事务写入 inbox、本地效果和确认，失败先回滚到保存点，再累加失败并退避。默认最多 4 次，耗尽转人工核对。
- 消费函数和结果提交函数只处理本地数据。取出命令到执行外部调用之间有授权变化的可能，处理器必须在副作用前按有效主体、空间、完整目标和最新授权再判定。不得传入任意用户脚本、秘密或原始请求正文。
- 任务和待投递消息分别最多 1,024 条活跃记录。普通任务给回执和心跳预留最后一个位置。队满返回 `ErrFull` 并回滚命令。优先顺序是回执、心跳、普通工作，同级按到期时间选取。定时器按当前时间安排下一次，停用时不积攒补跑次数。执行器内嵌，进程停止会取消处理器。

## 执行与恢复

领取后按持有者、代次及截止时间续租和写结果，提交本地效果之前和之后均检查。默认租约 30 秒，每 10 秒续租。超时会拒绝迟到的结果。处理器必须遵守取消信号。失败及失租行为按操作本身选择。

| 策略 | 适用范围 | 行为 |
| --- | --- | --- |
| retry | 可重复且有幂等保障的操作 | 有界重试，耗尽转 review |
| query | 目标有独立结果查询接口 | 转 verify，先按原操作 ID 核对，禁止自动重发 |
| manual | 无法从目标查询实际状态 | 转 review，人工核对或补偿，禁止自动重发 |

本地 inbox 只能证明本库的效果提交了一次。外部结果未知时必须查实际对象。

## 离线对账

仅在停止服务后由持有数据及主密钥的本机操作员执行，报告包含状态、待核对项、最长等待、积压、失败与失租次数。没有 Web 旁路。常态仅处理 review / verify，隔离恢复时还要核对历史快照中的排队、在途与待投递记录。用 `list` 返回的 ID、消费者与因果标识比对外部事实。`confirmed` 表示已证实效果，`abandoned` 表示停止处理。两种决策都记录审计，不触发外部调用。

```sh
bin=out/matrestra
"$bin" reconcile list --data ./recovered --key-file ./master.key
"$bin" reconcile job JOB_ID confirmed --data ./recovered --key-file ./master.key
"$bin" reconcile event MESSAGE_ID CONSUMER abandoned --data ./recovered --key-file ./master.key
"$bin" reconcile request REQUEST_ID abandoned --data ./recovered --key-file ./master.key
"$bin" reconcile resume INSTANCE_ID --data ./recovered --key-file ./master.key
```

只对存在的条目执行相应命令。缺少回执的模块请求 `request` 会阻止解冻，仅在实例冻结、模块排空或空间排空时允许显式放弃，不能用通用命令补写成功回执。若实际效果仍未知，保持冻结，保留原记录。所有条目核对完毕且确认实例 ID 匹配后才可恢复。平台定时器从解冻时重新计时，快照中启用的执行图规则需逐项复核并重新启用。按[恢复演练](recovery-drill.md)检查授权、状态与外部目标，原库保持停用。
