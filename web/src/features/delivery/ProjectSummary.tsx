import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeliveryActivity } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import css from './Delivery.module.css'
import s from '../../patterns/Fields.module.css'

const activity = {
  builds: { title: '近期构建', label: '构建配置', param: 'build', detail: '查看构建' },
  deploy: { title: '近期部署', label: '跨机部署', param: 'deployment', detail: '查看部署' },
  releases: { title: '生产审批', label: '全部申请', param: 'release', detail: '查看申请' },
}
const status: Record<string, string> = {
  success: '成功', failed: '失败', review: '待核对', running: '执行中', pending: '待独立审批',
  approved: '待本人执行', rejected: '已驳回', withdrawn: '已撤回', expired: '已过期',
  paused: '已暂停', cancelled: '已取消', skipped: '已跳过', queued: '排队中', timeout: '超时',
}

function Recent({ project, panel, items }: { project: string; panel: keyof typeof activity; items: DeliveryActivity[] }) {
  const { title, label, param, detail } = activity[panel]
  return <section aria-label={title} className={css.source}>
    <header><h3>{title}</h3><PageLink to="delivery" params={{ project, panel }} label={label} /></header>
    {!items.length && <span className={s.muted}>暂无可见记录</span>}
    {items.map(v => <div key={v.id} className={css.item}>
      <Tag color={v.status === 'success' ? 'success' : v.status === 'failed' ? 'error' :
        ['pending', 'review', 'paused'].includes(v.status) ? 'warning' : 'default'}>
        {v.rollback && '回滚 · '}{panel === 'deploy' && v.status === 'pending' ? '待部署' : status[v.status] ?? v.status}
      </Tag>
      <time dateTime={new Date(v.at).toISOString()}>{new Date(v.at).toLocaleString('zh-CN')}</time>
      <PageLink to="delivery" params={{ project, panel, [param]: v.id }} label={detail + ' · ' + v.id.slice(-6)} />
    </div>)}
  </section>
}

export default function ProjectSummary({ client, projectId }: { client: Client; projectId: string }) {
  const { data, error, reload } = useQuery(client, 'deliveryOverview', { projectId, accessOnly: false })
  if (!data && !error) return <LoadState state="loading" />
  if (error || data?.projectId !== projectId) return <Alert type="warning" title="无法读取当前项目的交付概览。"
    action={<Button onClick={reload}>重试读取</Button>} />
  return <Panel title="交付概览" extra={<PageLink to="delivery" params={{ project: projectId }} label="进入项目交付" />}>
    <div className={css.summary}>
      <div className={s.muted}>{data.canBuild || data.canReadArtifacts ?
        '每类显示最近三条可见记录。' : '可在项目交付中查看代码来源。'}</div>
      {data.canBuild && <Recent project={projectId} panel="builds" items={data.builds} />}
      {data.canReadArtifacts && <Recent project={projectId} panel="deploy" items={data.deployments} />}
      {data.canReadReleases && <Recent project={projectId} panel="releases" items={data.releases} />}
    </div>
  </Panel>
}
