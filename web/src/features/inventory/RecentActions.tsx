import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import { actionName, actionStates } from '../../patterns/deviceFields'
import { NodeLink, PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Status } from '../../ui'
import s from '../../patterns/Fields.module.css'

const stages: Record<string, string> = { accepted: '受理', received: '送达', finished: '结束', late: '迟到回执' }

// Unlike the action console, the node profile is a read-only snapshot. No
// polling, preflight, payloads, or inputs from previous commands.
export default function RecentActions({ client, node }: { client: Client; node: string }) {
  const { data, error, reload } = useQuery(client, 'actionReceipts', { id: node })
  const items = data?.nodeId === node ? data.items : undefined
  return <section aria-label="近期动作回执" className={s.stack}>
    <div className={s.actions}>
      <strong className={s.grow}>近期动作回执</strong>
      <NodeLink to="actions" node={node} label="设备动作" />
    </div>
    {error ? <Alert type="warning" title={error} action={<Button onClick={reload}>重试</Button>} /> :
      !items ? <LoadState state="loading" /> : !items.length ? <span className={s.muted}>暂无动作记录</span> :
        items.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <strong>{actionName(v.action)}</strong>　
            <Status tone={v.state === 'succeeded' ? 'success' : ['failed', 'blocked'].includes(v.state) ? 'danger' :
              ['unknown', 'overdue'].includes(v.state) ? 'warning' : 'neutral'}>{actionStates[v.state] ?? v.state}</Status>
            <div className={s.muted}>
              {stages[v.stage]} · {new Date(v.at).toLocaleString('zh-CN')}
              {v.checked ? ' · 已人工核对' : v.confirmed ? ' · 回报已确认' : ''}
            </div>
          </div>
          {v.source === 'manual' ? <PageLink to="actions" params={{ node, operation: v.id }} label="查看回执" /> :
            <span className={s.muted}>{v.source === 'group' ? '群控动作' : '场景动作'}</span>}
        </div>)}
  </section>
}
