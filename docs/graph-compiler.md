# 执行图编译与步骤契约

编译器只读 `api.GraphDraft` 与装配层声明的步骤。运行 `go test ./internal/modules/engine/domain ./internal/architecture` 即可复验，无需项目、节点、SSH、设备或容器。`TestDeterministicCalculation` 给出一个完整示例。入口参数 n 与 0 比较，按 true 或 false 路径加一或减一，汇合后输出比较结果 positive。

开始节点显式声明来源，空数组表示暂停。每个入口的参数按名称、类型、必填标记、默认值和允许覆盖的来源声明。字面值用字符串传递，按端口解析，空字符串、0、false 与未提供各有独立语义。凭据值仅接受带版本引用，如 `credential_id@3`。禁止把明文密钥写入草稿。敏感字样检查只拦截明显错误，不能替代凭据管理。

节点 ID 在图内唯一。按有向无环图编译，每条路径须从开始节点到结束节点。条件节点须同时连出 true 与 false，多路选择必须提供 default，并行连出至少两条边，汇合至少有两条入线。读取命名变量要求声明类型一致，且生产者出现在抵达该节点的每条路径上。多个入口共享下游时不能假设某个入口已运行。结束节点的输出逐项显式绑定。

重复使用步骤上的 `repeat`，0 表示默认一次，最多 100 次。全图最多 256 个节点、1024 条边、1024 次步骤。禁止用回边实现无界循环。编译时保留声明的连线次序，节点按 ID 排序。计划摘要包含草稿、拓扑顺序与实际用到的步骤契约，增加无关版本不会改变结果。

## 选装步骤

由宿主装配已安装的提供者，示例见 `TestVersionedProviderAndSharedTail`。目录项包含模块、稳定类型、版本、输入与输出字段、权限、超时秒数和恢复策略。表单按字段的标签、类型、可选值与默认值生成。提供者必须拥有类型前缀，不能替换内置步骤。

```go
r, err := domain.NewRegistry(api.StepSpec{
    Provider: "demo", Type: "demo.echo", Version: 1, Title: "转发",
    Permissions: []string{"demo.use"}, Timeout: 5, Recovery: "query",
})
```

恢复方式 `recompute` 只适合可安全重算的步骤。`query` 应先按原操作标识核查结果，`manual` 等待人工核对。版本与完整声明冻结在计划中，缺失提供者、同版本变更声明或摘要损坏都会使 `Available` 拒绝使用。描述本身不授予任何权限，也不会加载外部代码。
