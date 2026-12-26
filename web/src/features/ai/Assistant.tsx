import Controls from './Controls'
import DraftWorkspace from './DraftWorkspace'
import Models from './Models'
import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { AssistantStatus } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const states: Record<string, [string, string]> = {
  unchecked: ['等待检查', '已找到程序。检查将启动一次临时进程，不会向模型发送消息。'],
  ready: ['适配器可用', '握手与消息往返正常。检查未访问模型服务。'],
  node_unavailable: ['Node.js 不可用', '请联系部署管理员安装支持的运行环境，并检查服务账号的执行权限。'],
  agent_missing: ['未安装适配器', '请联系部署管理员在服务端安装 AI 适配器并重启服务。完成后点击「刷新配置」重新检查。'],
  agent_incompatible: ['协议版本不兼容', '请切换到支持当前协议的适配器版本，再重新检查。'],
  agent_invalid: ['适配器响应无效', '请核对安装包完整性和协议版本。已丢弃异常报文。'],
  agent_timeout: ['适配器检查超时', '临时进程已终止。请检查主机负载后重试。'],
  agent_busy: ['适配器繁忙', '并发检查或问答已达到上限，请稍后重试。'],
  agent_failed: ['适配器暂时故障', '请核对运行账号权限和程序版本。可以继续使用手工工作台。'],
}

export default function Assistant(props: Context) {
  const { params } = useNavigation()
  if (!params.has('control') && !params.has('proposal')) return <AssistantHome {...props} />
  const control = params.has('control')
  const ids = [...params.getAll('control'), ...params.getAll('proposal')]
  const id = ids.length === 1 ? ids[0] : undefined
  const allowed = props.account.permissions.includes(control ? 'ai.review' : 'ai.approve')
  return <div className={s.stack}>
    <PageHeader title="AI 助手" actions={<PageLink to="ai" label="查看全部提案" />} />
    {!id || !allowed ? <LoadState state="forbidden" /> :
      control ? <Controls {...props} focus={id} /> : <DraftWorkspace {...props} focus={id} />}
  </div>
}

function AssistantHome(props: Context) {
  const { client, account } = props
  const manager = account.permissions.includes('ai.manage')
  const status = useRead(client, 'assistantStatus')
  const [probe, setProbe] = useState<AssistantStatus>()
  const { run, busy, error, clear } = useAction()
  const result = probe ?? status.data
  const [label, hint] = states[result?.state ?? ''] ?? states.agent_failed!
  return <div className={s.stack}>
    <PageHeader title="AI 助手" description="适配器按需启动。可在模块管理中停用 AI，其他工作台继续运行。"
      actions={<Button disabled={busy} onClick={() => { clear(); setProbe(undefined); void status.reload() }}>刷新配置</Button>} />
    <Panel title="适配器检查">
      {error || status.error ? <Alert showIcon type="error" title={error || status.error} /> : !result ? <LoadState state="loading" /> :
        <div className={s.row}>
          <div className={s.grow}>
            <Status tone={result.state === 'ready' ? 'success' : result.state === 'unchecked' ? 'neutral' : 'warning'}>{label}</Status>
            {manager ? <>
              <span className={s.muted}> · 协议 v{result.protocol}</span>
              <div>{hint}</div>
            </> : result.state !== 'ready' && <div>可直接使用手工工作台和离线模板。需要在线问答时，请联系管理员检查模型与适配器。</div>}
          </div>
          <Button type="primary" aria-label="检查适配器" aria-busy={busy} disabled={busy} onClick={() => void run(async () => {
            setProbe(await client.call('assistantCheck', { protocol: result.protocol }))
          })}>{busy ? '检查中…' : '检查适配器'}</Button>
        </div>}
    </Panel>
    {account.permissions.some(v => ['ai.configure', 'ai.request', 'ai.review'].includes(v)) && <Controls {...props} />}
    <DraftWorkspace {...props} />
    <Models {...props} />
  </div>
}
