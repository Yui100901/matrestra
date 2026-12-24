import { Alert, Button } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { actionName } from '../../patterns/deviceFields'
import { Panel, LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import { phase } from './Results'
import s from '../../patterns/Fields.module.css'

export default function Overview({ client }: Context) {
  const { data, error, reload } = useQuery(client, 'batchList', { groupId: '', before: 0 })
  const pending = data?.items.filter(v => v.state !== 'finished' || v.counts.unknown > 0 || v.counts.retryable > 0)
  return <Panel title="近期需跟进的群控" extra={<Button onClick={reload}>更新进度</Button>}>
    {error ? <Alert type="error" title={error} /> : !pending || !data ? <LoadState state="loading" /> :
      <div className={s.stack}>
        <span className={s.muted}>最近 {data.items.length} 条中，有 {pending.length} 条未结束、待核对或可重试。</span>
        {pending.slice(0, 3).map(v => <div className={s.row} key={v.id}>
          <div className={s.grow}><strong>{v.groupName} · {actionName(v.action)}</strong>
            <div>{phase(v)} · 成功 {v.counts.succeeded} / {v.counts.total} 台 · 待核对 {v.counts.unknown} 台</div>
          </div>
          <PageLink to="batches" params={{ batch: v.id }} label="查看进度" />
        </div>)}
        <div><PageLink to="batches" params={{ view: 'history' }} label="全部群控记录" /></div>
      </div>}
  </Panel>
}
