import type { Context } from '../account/Workspace'
import Metric from '../account/Metric'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import type { TaskSummary } from '../../api/generated'

const labels: Record<string, string> = {
  running: '执行中', paused: '已暂停', review: '待核对', success: '成功',
  blocked: '已阻断', stopped: '已停止', failed: '失败',
}

function Recent({ title, items }: { title: string; items: TaskSummary[] }) {
  if (!items.length) return null
  return <details>
    <summary>{title}</summary>
    {items.slice(0, 3).map(v => <div key={v.id}>
      <PageLink to="ops" params={{ run: v.id }} label={v.name} />
      <div>{labels[v.status] ?? v.status} · {new Date(v.updatedAt).toLocaleString()}</div>
    </div>)}
  </details>
}

export default function Overview({ client, accessCheck }: Context) {
  const { data, error, reload } = useQuery(client, 'opsTasks', { state: '', before: 0, id: '' }, true, String(accessCheck))
  const rows = data?.items ?? []
  const issues = rows.filter(v => v.state === 'pending' || v.state === 'failed')
  const active = rows.filter(v => v.state === 'running')
  return <Metric title="近期运维异常与待处理" refresh="刷新近期运维" reload={reload} error={error}
    value={data ? issues.length : undefined} unit="条" attention={!!issues.length}
    hint={'我的最近 ' + rows.length + ' 条运维任务 · 进行中 ' + active.length + ' 条'}>
    <PageLink to="tasks" params={{ source: 'ops' }} label="全部运维任务" />
    <PageLink to="tasks" params={{ source: 'ops', state: 'pending' }} label="待处理运维" />
    <PageLink to="tasks" params={{ source: 'ops', state: 'failed' }} label="失败运维" />
    <Recent title="异常与待处理" items={issues} />
    <Recent title="最近运维任务" items={rows} />
  </Metric>
}
