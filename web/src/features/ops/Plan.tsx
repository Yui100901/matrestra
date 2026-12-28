import { useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import type { Node, OpsDefinition, OpsPage, OpsPlan, OpsSummary, OpsTick } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import NextStep from '../../patterns/NextStep'
import { Panel } from '../../ui'
import { actions } from './Definition'
import { OldPause, Recent, Schedule, recentRuns } from './Directory'
import Order from './Order'
import Versions, { manualCopy } from './Versions'
import s from '../../patterns/Fields.module.css'

const time = (at: number) => new Date(at).toLocaleString()
const reasons: Record<string, string> = {
  missed: '已超出触发窗口，按漏跑策略跳过。',
  overlap: '上一次执行仍在运行、暂停或等待核对，本次未重复派发。',
  blocked: '派发前校验未通过，请核对方案、授权与服务器接入。',
  catchup: '已合并漏跑时段，只补跑一次。',
}

export function Ticks({ ticks, statuses }: { ticks: OpsTick[]; statuses: Record<string, string> }) {
  if (!ticks.length) return <NextStep kind="empty" message="定时计划触发后，会在此记录执行时间和漏跑处理结果。" />
  return ticks.map(v => <div key={v.planId + v.due} className={s.row} data-list-row={v.planId + v.due}>
    <div className={s.grow}>{v.name} · {statuses[v.status]}{!!v.revision && ' · 修订 ' + v.revision}
      <div className={s.muted}>应执行 {time(v.due)} · 记录 {time(v.at)}</div>
      {reasons[v.status] && <div>{reasons[v.status]}</div>}
    </div>
    {v.runId && <PageLink to="ops" params={{ run: v.runId }} label="查看运行" />}
  </div>)
}

type State = (run: OpsSummary) => string | undefined

export function Runs({ runs, state }: { runs: OpsSummary[]; state: State }) {
  return runs.map(v => <div key={v.id} className={s.row} data-list-row={v.id}>
    <div className={s.grow}>
      <strong>{v.name}</strong> · {state(v)} · 失败 {v.failed}
      <div className={s.muted}>{time(v.startedAt)} · {actions[v.kind]} · {v.hostNode ? '单机命令' : v.due ? '定时' : '手动'}</div>
      <CopyableID value={v.id} label="复制批次编号" />
    </div>
    <PageLink to="ops" params={{ run: v.id }} label="逐台结果" />
  </div>)
}

type Props = {
  client: Client; page: OpsPage; plan: OpsPlan; nodes: Node[]; kinds: string[]
  edit?: (value: OpsDefinition) => void; canReadLogs: boolean; state: State
  statuses: Record<string, string>; refresh: () => Promise<void>
}

export default function Plan({ client, page, plan, nodes, kinds, edit, canReadLogs, state, statuses, refresh }: Props) {
  const { memory } = useNavigation()
  const d = plan.definition
  const [cursors, set] = useState(memory.filters?.cursors ?? [])
  const history = useQuery(client, 'opsPlanRuns', { plan: { id: d.id, revision: d.revision },
    ...(cursors.at(-1) ?? { before: 0, id: '' }) })
  const last = history.data?.items.at(-1)
  const [due, setDue] = useState<number[]>([])
  const ticks = useQuery(client, 'opsPlanTicks', { plan: { id: d.id, revision: d.revision }, before: due.at(-1) ?? 0 })
  const oldest = ticks.data?.items.at(-1)
  const latest = recentRuns(page).get(d.id)
  useListPosition(memory, !!(history.data || history.error), { keyword: '', ...memory.filters, cursors })
  function reload() {
    history.reload()
    ticks.reload()
    void refresh()
  }
  return <>
    <Panel title={d.name} extra={<Button onClick={reload} aria-label="刷新方案详情">刷新</Button>}>
      <div className={s.stack}>
        <div>方案 <CopyableID value={d.id} label="复制方案编号" /> · 修订 {d.revision} · {d.snapshotId ? '分组固定清单' : '手选主机'}</div>
        <Schedule plan={plan} />
        {d.validation && <span>写入前检查 {d.validation} 语法</span>}
        <div className={s.code}>{actions[d.kind]} · {d.command || d.path || '主机操作'}{d.preset && ' · 参数组 ' + d.preset}</div>
        <div>每批 {d.batches.join(' / ')} 台 · 累计失败 {d.threshold} 台后暂停</div>
        {d.cron && <span>漏跑策略 · {d.missed === 'once' ? '合并补跑一次' : '记录并跳过'}</span>}
        <Recent run={latest} />
        <div className={s.actions}>
          {edit && kinds.includes(d.kind) && <Button type="primary" onClick={() => edit(d)}>编辑与执行</Button>}
          {edit && kinds.includes(d.kind) && <Button onClick={() => edit(manualCopy(d, ' 副本'))}>复制为手动方案</Button>}
          <OldPause plan={plan} />
          {latest && <PageLink to="ops" params={{ run: latest.id }} label="查看最近批次" />}
        </div>
        <Order definition={d} nodes={nodes} canReadLogs={canReadLogs} />
      </div>
    </Panel>
    <Versions client={client} current={d} nodes={nodes} kinds={kinds} edit={edit} />
    <Panel title="方案执行历史">
      {history.error && <NextStep kind="error" message={history.error} retry={reload} />}
      {history.data && <>
        {history.data.items.length ? <Runs runs={history.data.items} state={state} /> :
          <NextStep kind="empty" message="当前没有可见的批次。保存手动方案不会自动执行。" />}
        {(!!cursors.length || history.data.more) && <div className={s.actions}>
          <Button disabled={!cursors.length} onClick={() => set(cursors.slice(0, -1))}>上一页批次</Button>
          <span>第 {cursors.length + 1} 页</span>
          <Button disabled={!history.data.more || !last}
            onClick={() => last && set([...cursors, { before: last.startedAt, id: last.id }])}>下一页批次</Button>
        </div>}
      </>}
    </Panel>
    {(!!d.cron || !!due.length || !!ticks.data?.items.length || !!ticks.error) && <Panel title="计划触发历史">
      {ticks.error ? <NextStep kind="error" message={ticks.error} retry={reload} /> :
        ticks.data ? <Ticks ticks={ticks.data.items} statuses={statuses} /> : <span>正在读取触发历史…</span>}
      {(!!due.length || ticks.data?.more) && <div className={s.actions}>
        <Button disabled={!due.length} onClick={() => setDue(due.slice(0, -1))}>上一页触发记录</Button>
        第 {due.length + 1} 页
        <Button disabled={!ticks.data?.more || !oldest} onClick={() => oldest && setDue([...due, oldest.due])}>下一页触发记录</Button>
      </div>}
    </Panel>}
  </>
}
