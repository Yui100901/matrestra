import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import { AttemptLink, AttemptStatus } from './ReleaseStatus'
import s from '../../patterns/Fields.module.css'

export default function ProjectSummary({ client, projectId, environment }: { client: Client; projectId: string; environment?: string }) {
  const { data, error, reload } = useQuery(client, 'deliveryOverview', { projectId, accessOnly: false, environment })
  if (error) return <Alert type="warning" title="无法读取项目记录" action={<Button onClick={reload}>重新读取</Button>} />
  if (!data || data.projectId !== projectId) return <LoadState state="loading" />
  const recent = [...data.builds.map(v => ({ ...v, key:'build', kind:'构建' })),
    ...data.deployments.map(v => ({ ...v, key:'deployment', kind:'部署' }))].sort((a,b) => b.at - a.at)
  if (!recent.length) return null
  return <Panel title="最近运行">
    {recent.map(v => <div key={v.key + v.id} className={s.row}>
      <div className={s.grow}>{v.kind}　<AttemptStatus value={v.status} />
        {v.name && <span>{v.name} · </span>}
        <time dateTime={new Date(v.at).toISOString()}>{new Date(v.at).toLocaleString()}</time>
      </div>
      {v.run ? <AttemptLink project={projectId} item={v} build={v.key === 'build'} /> :
        <PageLink to="projects" params={{ project:projectId, tab:'delivery', [v.key]:v.id, ...(environment && { environment }) }}
          label={'查看' + v.kind + ' · ' + v.id.slice(-6)} />}
    </div>)}
  </Panel>
}
