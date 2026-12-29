import Controls from './Controls'
import Conversation from './Conversation'
import DraftWorkspace from './DraftWorkspace'
import Models from './Models'
import Catalog from './Catalog'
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
  const { params, links } = useNavigation()
  if (params.has('project')) {
    const ids = params.getAll('project')
    const project = ids.length === 1 ? ids[0] : undefined
    if (!project || !/^[A-Z2-7]{26}$/.test(project) || params.has('control') || params.has('proposal') ||
        !links.some(link => link.id === 'projects')) return <LoadState state="forbidden" />
    const account = props.account
    return <ProjectDiagnosis {...props} project={project}
      key={JSON.stringify([account.viewKey, account.space.id, account.member.id, project])} />
  }
  if (!params.has('control') && !params.has('proposal')) return <AssistantHome {...props} />
  const control = params.has('control')
  const ids = [...params.getAll('control'), ...params.getAll('proposal')]
  const id = ids.length === 1 ? ids[0] : undefined
  const allowed = props.account.permissions.includes(control ? 'ai.review' : 'ai.approve')
  return <div className={s.stack}>
    <PageHeader title="AI 助手" actions={<PageLink to="ai" params={{ section: 'reviews' }} label="查看全部提案" />} />
    {!id || !allowed ? <LoadState state="forbidden" /> :
      control ? <Controls {...props} focus={id} /> : <DraftWorkspace {...props} focus={id} />}
  </div>
}

// A project shortcut carries a locator only. Do not open a previous chat,
// read the project, request a model answer or load tools on arrival.
function ProjectDiagnosis(props: Context & { project: string }) {
  const models = useRead(props.client, 'assistantModels', props.account.permissions.includes('vault.use'))
  return <div className={s.stack}>
    <PageHeader title="项目诊断" actions={<PageLink to="projects" params={{ project: props.project }} label="返回项目" />} />
    <Conversation {...props} active offline={models.data?.state === 'offline'} />
  </div>
}

export type Section = 'chat' | 'reviews' | 'tools' | 'models'

function AssistantHome(props: Context) {
  const { client, account } = props
  const { params, replaceQuery } = useNavigation()
  const has = (key: string) => account.permissions.includes(key)
  const manager = has('ai.manage')
  const [unsent, keep] = useState(false)
  const readGraph = has('engine.read') || account.scoped.includes('engine.read')
  const drafts = readGraph && (has('ai.propose') || has('ai.approve'))
  const controls = has('ai.request') || has('ai.review')
  const reviews = drafts || controls
  const tools = has('ai.tools') || has('ai.configure')
  const sections: { id: Section; label: string }[] = [{ id: 'chat', label: '问答与草稿' }]
  if (reviews) sections.push({ id: 'reviews', label: '提案与复核' })
  if (tools) sections.push({ id: 'tools', label: '工具策略' })
  sections.push({ id: 'models', label: manager ? '模型设置' : '模型状态' })
  const start = has('engine.create') || has('vault.use') ? 'chat' :
    reviews ? 'reviews' : tools ? 'tools' : manager ? 'models' : 'chat'
  const ids = params.getAll('section')
  const section = (ids.length === 1 && sections.find(v => v.id === ids[0])?.id) || start
  function open(next: Section) {
    replaceQuery(query => query.set('section', next))
    window.scrollTo(0, 0)
  }
  const models = useRead(client, 'assistantModels', section === 'chat' || section === 'models')
  const offline = models.data?.state === 'offline'
  return <div className={s.stack}>
    <PageHeader title="AI 助手" />
    <div className={s.actions} role="group" aria-label="助手分区">
      {sections.map(({ id, label }) => <Button key={id} aria-pressed={section === id}
        type={section === id ? 'primary' : 'default'} onClick={() => open(id)}>{label}</Button>)}
    </div>
    {(section === 'reviews' && controls || section === 'tools' && has('ai.configure')) &&
      <Controls {...props} policies={section === 'tools'} />}
    <DraftWorkspace {...props} section={section} open={open} offline={offline} onDraft={keep} />
    <div hidden={section !== 'models'}>
      <div className={s.stack}>
        {unsent && <Alert showIcon type="info" title="问题已保留在本页"
          description={manager && account.permissions.includes('platform.modules') ? '自检将在新标签页中打开，关闭后可回到这里继续编辑。' : undefined}
          action={<Button onClick={() => open('chat')}>继续编辑问题</Button>} />}
        {section === 'models' && <AdapterCheck {...props} separate={unsent} />}
        {section === 'models' && has('ai.catalog') && models.data &&
          <Catalog {...props} models={models.data} changed={() => void models.reload()} />}
        <Models {...props} list={models} separate={unsent} />
      </div>
    </div>
  </div>
}

function AdapterCheck({ client, account, separate }: Context & { separate: boolean }) {
  const manager = account.permissions.includes('ai.manage')
  const status = useRead(client, 'assistantStatus')
  const [probe, setProbe] = useState<AssistantStatus>()
  const { run, busy, error, clear } = useAction()
  const result = probe ?? status.data
  const check = result?.state === 'agent_missing' ? 'agent_file' : result?.state === 'node_unavailable' ? 'node_runtime' : undefined
  const [label, hint] = states[result?.state ?? ''] ?? states.agent_failed!
  return <Panel title="适配器检查" extra={<Button disabled={busy} onClick={() => {
    clear(); setProbe(undefined); void status.reload()
  }}>刷新配置</Button>}>
      {error || status.error ? <Alert showIcon type="error" title={error || status.error} /> : !result ? <LoadState state="loading" /> :
        <div className={s.row}>
          <div className={s.grow}>
            <Status tone={result.state === 'ready' ? 'success' : result.state === 'unchecked' ? 'neutral' : 'warning'}>{label}</Status>
            {manager ? <>
              <span className={s.muted}> · 协议 v{result.protocol}</span>
              <div>{hint}</div>
              {check && (account.permissions.includes('platform.modules') ?
                <PageLink newTab={separate} to="modules" params={{ module: 'ai', check }} label="查看适配器自检" /> :
                <span>请向平台管理员申请核对适配器和运行环境，无需提供安装路径。</span>)}
            </> : result.state !== 'ready' && <div>需要在线问答时，请联系管理员检查模型与适配器。</div>}
          </div>
          <Button type="primary" aria-label="检查适配器" aria-busy={busy} disabled={busy} onClick={() => void run(async () => {
            setProbe(await client.call('assistantCheck', { protocol: result.protocol }))
          })}>{busy ? '检查中…' : '检查适配器'}</Button>
        </div>}
  </Panel>
}
