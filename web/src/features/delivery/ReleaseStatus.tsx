import { lazy, Suspense, useState } from 'react'
import { Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeliveryActivity, DeployTarget, ServiceRelease } from '../../api/generated'
import { LoadState } from '../../ui'
import { ProjectLink } from './ProjectLink'
import DeploymentDetail from './DeploymentDetail'
import s from '../../patterns/Fields.module.css'

const DeploymentHistory = lazy(() => import('./DeploymentHistory'))

const states: Record<string, string> = {
  success: '成功', failed: '失败', review: '待核对', running: '执行中', pending: '等待执行',
  paused: '已暂停', cancelled: '已取消', skipped: '已跳过', queued: '排队中', timeout: '超时',
}
const health: Record<string, string> = {
  passed: '发布时健康检查通过', failed: '发布时健康检查失败', unchecked: '未配置健康检查', unknown: '发布时健康状态未知',
}

export function AttemptStatus({ value }: { value: string }) {
  const color = value === 'success' ? 'success' : ['failed', 'timeout'].includes(value) ? 'error' :
    value === 'review' ? 'warning' : 'default'
  return <Tag color={color}>{states[value] ?? value}</Tag>
}

export function AttemptLink({ project, item, build, service }: { project: string; item: DeliveryActivity; build: boolean; service?: string }) {
  if (!item.run) return null
  return <ProjectLink project={project} service={service} panel="chains" label={build ? '定位构建步骤和日志' : '定位部署步骤'}
    extra={{ chain: item.run.graphId, version: String(item.run.version), run: item.run.runId, attempt: item.id }} />
}

export default function ReleaseStatus({ client, target, release }: {
  client: Client; target: DeployTarget; release: ServiceRelease
}) {
  const { projectId: project, service } = target
  const [history, show] = useState(false)
  const [record, inspect] = useState('')
  const { active, latest } = release
  const same = latest && active?.id === latest.id
  return <>
    <div className={s.actions}>
      {active ? <>
        <span title={active.id}>已激活版本 · {active.id.slice(-8)}</span>
        <span className={active.health === 'failed' ? s.problem : s.muted}>{health[active.health]}</span>
        <time dateTime={new Date(active.at).toISOString()}>{new Date(active.at).toLocaleString()}</time>
        {same && <AttemptStatus value={latest.status} />}
        {same && latest.run ? <AttemptLink project={project} service={service} item={latest} build={false} /> :
          <Button type="link" size="small" title={'产物 ' + active.artifactId} onClick={() => inspect(active.id)}>查看部署</Button>}
      </> : <span className={s.muted}>暂无可见的激活记录</span>}
      <Button type="link" size="small" onClick={() => show(true)}>部署历史</Button>
    </div>
    {history && <Suspense fallback={<LoadState state="loading" />}>
      <DeploymentHistory client={client} target={target} close={() => show(false)} />
    </Suspense>}
    {latest && !same && <div className={s.actions}>
      <span>最近部署尝试</span><AttemptStatus value={latest.status} />
      <time dateTime={new Date(latest.at).toISOString()}>{new Date(latest.at).toLocaleString()}</time>
      {latest.run ? <AttemptLink project={project} service={service} item={latest} build={false} /> :
        <Button type="link" size="small" onClick={() => inspect(latest.id)}>查看尝试</Button>}
    </div>}
    {!!record && <DeploymentDetail client={client} target={{ projectId: project, id: record }} close={() => inspect('')} />}
  </>
}
