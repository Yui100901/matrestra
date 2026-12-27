import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

const status: Record<string, string> = {
  success:'成功', failed:'失败', review:'待核对', running:'执行中', pending:'等待执行',
  paused:'已暂停', cancelled:'已取消', skipped:'已跳过', queued:'排队中', timeout:'超时',
}

export default function ProjectSummary({ client, projectId, environment }: { client: Client; projectId: string; environment?: string }) {
  const { data, error, reload } = useQuery(client, 'deliveryOverview', { projectId, accessOnly: false })
  if (error) return <Alert type="warning" title="无法读取项目记录" action={<Button onClick={reload}>重新读取</Button>} />
  if (!data || data.projectId !== projectId) return <LoadState state="loading" />
  const recent = [...data.builds.map(v => ({ ...v, key:'build', kind:'构建' })),
    ...data.deployments.map(v => ({ ...v, key:'deployment', kind:'部署' }))].sort((a,b) => b.at - a.at)
  if (!recent.length) return null
  return <Panel title="最近运行">
    {recent.map(v => <div key={v.key + v.id} className={s.row}>
      <div className={s.grow}>{v.kind}　<Tag color={v.status === 'success' ? 'green' : v.status === 'failed' ? 'red' : 'default'}>
        {status[v.status] ?? v.status}</Tag>
        <time dateTime={new Date(v.at).toISOString()}>{new Date(v.at).toLocaleString()}</time>
      </div>
      <PageLink to="projects" params={{ project:projectId, tab:'delivery', [v.key]:v.id, ...(environment && { environment }) }}
        label={'查看' + v.kind + ' · ' + v.id.slice(-6)} />
    </div>)}
  </Panel>
}
