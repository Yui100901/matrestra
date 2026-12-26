import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { batchLabel, pendingChecks } from '../../patterns/deviceFields'
import Metric from '../account/Metric'
import type { Context } from '../account/Workspace'
import { phase } from './Results'

export default function Overview({ client }: Context) {
  const { data, error, reload } = useQuery(client, 'batchList', { groupId: '', before: 0 })
  const pending = data?.items.filter(v => v.state !== 'finished' || pendingChecks(v) > 0 || v.counts.retryable > 0)
  return <Metric title="待跟进群控" refresh="更新进度" reload={reload} error={error}
    value={pending?.length} unit="条" attention={!!pending?.length}
    hint={pending?.length === 1 ? pending[0]!.groupName + ' · ' + phase(pending[0]!) :
      data?.items.length ? '最近 ' + data.items.length + ' 条中未结束、待核对或可重试' : '暂无群控记录'}>
    <PageLink to="batches" params={{ view: 'history' }} label="全部群控记录" />
    {pending?.length === 1 && <PageLink to="batches" params={{ batch: pending[0]!.id }} label="查看进度" />}
    {pending && pending.length > 1 && <details>
      <summary>最近待跟进</summary>
      {pending.slice(0, 3).map(v => <div key={v.id}>
        <strong>{v.groupName} · {batchLabel(v)}</strong>
        <span>{phase(v)} · 待核对 {pendingChecks(v)} 台</span>
        <PageLink to="batches" params={{ batch: v.id }} label="查看进度" />
      </div>)}
    </details>}
  </Metric>
}
