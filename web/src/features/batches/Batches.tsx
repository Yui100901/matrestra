import { useCallback, useEffect, useId, useState } from 'react'
import { Alert, Button } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Batch, BatchSummary } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import { requestLeave } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { actionName, batchLabel, pendingChecks } from '../../patterns/deviceFields'
import { useListPosition } from '../../patterns/visits'
import { useNavigation } from '../../patterns/Navigation'
import { Review } from '../../patterns/Review'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { ErrorLine, Pager, time } from '../telemetry/common'
import { has } from '../inventory/labels'
import Composer, { CheckBatch } from './Composer'
import Results, { phase } from './Results'
import { shortID } from '../../patterns/identifier'
import s from '../../patterns/Fields.module.css'
import css from './Results.module.css'

type RunProps = { client: Client; owner: string; id: string; saved: (v: Batch) => void }
type Update = (id: string, summary?: BatchSummary) => void

// Limit the cache to this authorized page. Replacing the list, changing
// pages and leaving the record view all discard the cached summaries.
function Records({ items, select, ...props }: RunProps & { items: BatchSummary[]; select: (id: string) => void }) {
  const [updates, set] = useState(() => new Map<string, BatchSummary | undefined>())
  const update: Update = useCallback((id, summary) => {
    set(old => new Map(old).set(id, summary))
  }, [])
  const detail = useId()
  const rows = new Map<string, BatchSummary | undefined>(items.map(v => [v.id, v]))
  for (const [id, value] of updates) rows.set(id, value)
  if (!rows.has(props.id)) rows.set(props.id, undefined)
  return <>
    <ul className={css.records} aria-label="群控批次">
      {Array.from(rows, ([id, v]) => <li key={id}>
        <button type="button" aria-pressed={id === props.id} aria-controls={detail} onClick={() => select(id)}>
          {v ? <>
            <span>
              <strong>{v.groupName}</strong>
              <span>{batchLabel(v)}</span>
            </span>
            <span>
              <span className={css.phase}>状态 {phase(v)}</span>
              <span className={s.muted}>{time(v.acceptedAt)}</span>
            </span>
            <span>
              <span title={v.owner}>发起人 {v.owner === props.owner ? '本人' : shortID(v.owner)}</span>
              <span className={s.muted} title={v.id}>编号 {shortID(v.id)}</span>
            </span>
          </> : <span>群控记录 · {shortID(id)}</span>}
          <span className={css.indicator}>{id === props.id ? '当前批次' : '查看详情'}</span>
        </button>
      </li>)}
    </ul>
    <section aria-label="群控详情" id={detail}>
      <LiveRun key={props.id} {...props} update={update} />
    </section>
  </>
}

function LiveRun({ client, owner, id, saved, update }: RunProps & { update: Update }) {
  const [version, refresh] = useState(0)
  const [batch, show] = useState<Batch>()
  const [problem, fail] = useState('')
  const [retry, preview] = useState<Batch>()
  const [continuing, review] = useState<Batch>()
  const [stopping, confirm] = useState<Batch>()
  const { busy, run, error, clear } = useAction()
  const reload = () => refresh(v => v + 1)
  // Poll the current run only. A failed read clears stale results and
  // requires an explicit refresh. Never repeat a write after a disconnect.
  useEffect(() => {
    let active = true
    let timer: number | undefined
    async function read() {
      try {
        const latest = await client.call('batchGet', { id })
        if (!active || client.signal.aborted) return
        show(latest)
        update(id, latest.summary)
        fail('')
        if (['running', 'draining', 'stopping'].includes(latest.summary.state)) timer = window.setTimeout(read, 2000)
      } catch (err) {
        if (active && !client.signal.aborted) {
          update(id)
          show(undefined); confirm(undefined); review(undefined); preview(undefined); fail(reason(err))
        }
      }
    }
    void read()
    return () => { active = false; window.clearTimeout(timer) }
  }, [client, id, version, update])
  if (problem) return <Alert type="error" title={problem} action={<Button onClick={reload}>查询群控进度</Button>} />
  if (!batch) return <LoadState state="loading" />
  const v = batch.summary
  const mine = v.owner === owner
  const paused = mine && v.state === 'paused'
  const next = batch.items.filter(row => row.state === 'waiting' && row.wave === v.currentWave + 1)
  const confirmed = batch.items.filter(row => row.state === 'succeeded' && row.confirmation === 'confirmed').length
  function control(action: string, revision = v.revision) {
    void run(async () => {
      // Only the active read updates both views. A late control response
      // from a previous selection must never replace a newer snapshot.
      await client.call('batchControl', { id, revision, action })
      confirm(undefined)
      review(undefined)
      reload()
    })
  }
  return <div className={s.stack}>
    <div className={s.actions}>
      <Button aria-label="查询群控进度" icon={<ReloadOutlined />} onClick={reload}>查询群控进度</Button>
      {mine && v.state === 'running' && v.counts.waiting > 0 &&
        <Button disabled={busy} onClick={() => control('pause')}>本批结束后暂停</Button>}
      {paused && <Button disabled={busy || !next.length} onClick={() => { clear(); review(batch) }}>继续下一批</Button>}
      {mine && ['running', 'paused', 'draining'].includes(v.state) &&
        <Button danger disabled={busy} onClick={() => { clear(); confirm(batch) }}>停止未发送项</Button>}
      {mine && v.state === 'finished' && v.counts.retryable > 0 &&
        <Button loading={busy} disabled={!!retry}
          onClick={() => void run(async () => preview(await client.call('batchRetry', { id })))}>
          重新预检失败项（{v.counts.retryable}）</Button>}
    </div>
    {error && !stopping && !continuing && <Alert type="error" title={error} />}
    {retry ? <CheckBatch batch={retry} client={client} close={() => preview(undefined)} saved={saved} /> :
      <Results item={batch} />}
    {continuing && paused && <Review open title="核对下一批" action="确认继续" error={error}
      disabled={busy || !!error || v.revision !== continuing.summary.revision || !next.length}
      close={() => { review(undefined); clear(); reload() }}
      confirm={() => control('continue', continuing.summary.revision)}
      danger="确认后将按冻结清单继续下发。服务器会重新检查权限与设备状态。">
      <strong>{v.groupName} · {batchLabel(v)}</strong>
      <div>回报已确认 {confirmed} 台 · 失败 {v.counts.failed} 台 · 待核对 {pendingChecks(v)} 台</div>
      <div>第 {v.currentWave + 1} 批待发 {next.length} 台</div>
      {next.map(row => <div key={row.nodeId} className={s.code}>{row.nodeName} · {row.nodeId}</div>)}
      <div className={s.code}>快照 {v.snapshotId}</div>
      <div className={s.code}>原始输入 {batch.intent.inputsJson}</div>
      {(error || v.revision !== continuing.summary.revision) && <div>请取消并重新核对最新进度。</div>}
    </Review>}
    {stopping && <Review open title="停止未发送项" action="确认停止" disabled={busy} error={error}
      danger="停止尚未发送的任务。已经发送的动作仍会执行并接收回执。"
      close={() => { confirm(undefined); clear() }} confirm={() => control('stop', stopping.summary.revision)}>
      <div>{stopping.summary.groupName} · {actionName(stopping.summary.action)}</div>
      <div className={s.code}>{id}</div>
    </Review>}
  </div>
}

export default function Batches({ client, account }: Context) {
  const { params, memory } = useNavigation()
  const [before, jump] = useState(memory.filters?.offset ?? 0)
  const [id, select] = useState(memory.filters?.keyword ?? params.get('batch') ?? '')
  const canRun = has(account, 'batches.run')
  const canPlan = canRun && has(account, 'nodes.groups') && has(account, 'actions.run')
  const [editing, edit] = useState(canPlan && !id && params.get('view') !== 'history')
  const history = useQuery(client, 'batchList', { groupId: '', before }, !editing)
  const current = id || history.data?.items[0]?.id
  useListPosition(memory, !!history.data || !!history.error, editing ? undefined : { keyword: current ?? '', offset: before })
  function accepted(v: Batch) {
    edit(false); jump(0); select(v.summary.id); history.reload()
  }
  return <div className={s.stack}>
    <PageHeader title="群组控制" description={!(editing && params.has('group')) && '按冻结的设备清单分批执行，逐台核对投递、结果和状态。'}
      actions={canPlan && <div className={s.actions} role="group" aria-label="群控视图">
        <Button type={editing ? 'primary' : 'default'} aria-pressed={editing} onClick={() => edit(true)}>新建群控</Button>
        <Button type={editing ? 'default' : 'primary'} aria-pressed={!editing} onClick={() => {
          if (editing) requestLeave(() => edit(false))
        }}>查看群控记录</Button>
      </div>} />
    {!canPlan && <Alert type="info" showIcon title="群控需先在节点分组中添加设备并冻结快照，再进行分批预检。"
      description="如需新建群控，请申请分组维护、单台动作和群控执行权限。" />}
    {editing ? <Composer account={account} client={client} saved={accepted} /> :
      <Panel title="群控记录" extra={<Button onClick={history.reload}>刷新记录</Button>}>
        <div className={s.stack}>
          {history.error ? <ErrorLine error={history.error} retry={history.reload} /> : !history.data ?
            <LoadState state="loading" /> : !current ? <LoadState state="empty" /> :
            <Records client={client} owner={canRun ? account.member.id : ''} id={current} saved={accepted}
              items={history.data.items} select={select} />}
          <Pager before={before} next={history.data?.next ?? 0} jump={n => { jump(n); select('') }} />
        </div>
      </Panel>}
  </div>
}
