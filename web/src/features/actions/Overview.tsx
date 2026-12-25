import { Alert, Button } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { Panel, LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

export default function Overview({ client }: Context) {
  const { data, error, reload } = useQuery(client, 'actionTasks', { state: 'pending', before: 0, id: '' })
  return <Panel title="单台动作待核对" extra={<Button onClick={reload}>刷新待核对</Button>}>
    {error ? <Alert type="error" title={error} /> : !data ? <LoadState state="loading" /> :
      <div className={s.stack}>
        <span>待核对 {data.total} 条 · 仅含单台下发</span>
        {data.items.slice(0, 3).map(v => <div className={s.row} key={v.id}>
          <div className={s.grow}><strong>{v.name}</strong>
            <div className={s.code}>{v.id}</div>
          </div>
          <PageLink to="actions" params={{ node: v.object, operation: v.id }} label="查看原操作" />
        </div>)}
        <div><PageLink to="tasks" params={{ source: 'actions', state: 'pending' }} label="查看全部待核对" /></div>
      </div>}
  </Panel>
}
