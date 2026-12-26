import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { shortID } from '../../patterns/identifier'
import Metric from '../account/Metric'
import type { Context } from '../account/Workspace'

export default function Overview({ client }: Context) {
  const { data, error, reload } = useQuery(client, 'actionTasks', { state: 'pending', before: 0, id: '' })
  return <Metric title="单台动作待核对" refresh="刷新待核对" reload={reload} error={error}
    value={data?.total} unit="条" attention={!!data?.total} hint="仅含单台下发">
    <PageLink to="tasks" params={{ source: 'actions', state: 'pending' }} label="查看全部待核对" />
    {data?.items.length === 1 && <PageLink to="actions" params={{ node: data.items[0]!.object, operation: data.items[0]!.id }} label="查看原操作" />}
    {data && data.items.length > 1 && <details>
      <summary>最近待核对</summary>
      {data.items.slice(0, 3).map(v => <div key={v.id}>
        <span title={v.id}>{v.name} · {shortID(v.id)}</span>
        <PageLink to="actions" params={{ node: v.object, operation: v.id }} label="查看原操作" />
      </div>)}
    </details>}
  </Metric>
}
