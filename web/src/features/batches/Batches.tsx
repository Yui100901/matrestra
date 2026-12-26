import { useCallback, useEffect, useId, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Batch, BatchSummary } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import { requestLeave } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { actionName, batchLabel, pendingChecks } from '../../patterns/deviceFields'
import { useListPosition } from '../../patterns/visits'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Review } from '../../patterns/Review'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { ErrorLine, Pager, time } from '../telemetry/common'
import { has } from '../inventory/labels'
import BatchSelection from './BatchSelection'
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
  if (props.id && !rows.has(props.id)) rows.set(props.id, undefined)
  return <>
    {props.id && <section aria-label="群控详情" id={detail}>
      <LiveRun key={props.id} {...props} update={update} />
    </section>}
    <ul className={props.id ? css.records : css.records + ' ' + css.directory} aria-label="群控批次">
      {Array.from(rows, ([id, v]) => <li key={id} data-list-row={id}>
        <button type="button" aria-pressed={id === props.id} aria-controls={props.id ? detail : undefined} onClick={() => select(id)}>
          {v ? <>
            <span>
              <strong>{v.groupName}</strong>
              <span>{batchLabel(v)}</span>
              <span className={s.muted}>共 {v.counts.total} 台 · 成功 {v.counts.succeeded} · 失败 {v.counts.failed} · 待核对 {pendingChecks(v)}</span>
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

const states = [
  { value: '', label: '全部状态' }, { value: 'running', label: '执行中' }, { value: 'paused', label: '已暂停' },
  { value: 'draining', label: '本批结束后暂停' }, { value: 'stopping', label: '停止中' }, { value: 'finished', label: '已结束' },
]

export default function Batches({ client, account }: Context) {
  const { params, memory, navigate, replaceQuery, links } = useNavigation()
  const base = links.find(v => v.id === 'batches')!.href
  const [before, jump] = useState(memory.filters?.offset ?? 0)
  const [state, filter] = useState(memory.filters?.filter ?? '')
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [text, edit] = useState(keyword)
  const id = params.get('batch') ?? ''
  const canRun = has(account, 'batches.run')
  const canPlan = canRun && has(account, 'nodes.groups') && has(account, 'actions.run')
  const preset = params.has('group') || params.has('revision')
  const selection = params.has('selection')
  const compose = preset || selection || params.get('view') === 'compose'
  const invalid = params.getAll('view').length > 1 || selection && preset ||
    params.has('batch') && (compose || params.getAll('batch').length !== 1 || !id || id.trim() !== id) ||
    params.get('view') === 'history' && (preset || selection)
  const editing = canPlan && compose && !invalid
  const history = useQuery(client, 'batchList', { groupId: '', before, keyword, state }, !editing && !invalid)
  useListPosition(memory, !!history.data || !!history.error, editing || id ? undefined : { keyword, filter: state, offset: before })
  function activate(value: string) {
    replaceQuery(q => {
      for (const key of ['selection', 'group', 'revision', 'view']) q.delete(key)
      q.set('batch', value)
    })
    window.scrollTo(0, 0)
  }
  function accepted(v: Batch) {
    jump(0); filter(''); search(''); edit(''); activate(v.summary.id); history.reload()
  }
  function select(value: string) {
    if (!id) navigate(base + '?' + new URLSearchParams({ batch: value }))
    else if (value !== id) requestLeave(() => activate(value))
  }
  return <div className={s.stack}>
    <PageHeader title="群组控制" description={!editing && !id && '按批次查看进度、逐台结果和失败重试记录。'}
      actions={<div className={s.actions} role="group" aria-label="群控视图">
        {canPlan && <Button type="primary" aria-pressed={editing} disabled={editing}
          onClick={() => navigate(base + '?view=compose')}>新建群控</Button>}
        <Button aria-pressed={!editing} disabled={!editing && !id && !invalid} onClick={() => navigate(base)}>查看群控记录</Button>
      </div>} />
    {!canPlan && <Alert type="info" showIcon title="群控需先在节点分组中添加设备并冻结快照，再进行分批预检。"
      description="如需新建群控，请申请分组维护、单台动作和群控执行权限。" />}
    {invalid ? <Alert type="warning" title="群控链接不明确，请返回群控记录重新选择。" /> : editing ?
      (selection ? <BatchSelection account={account} client={client} /> :
        <Composer account={account} client={client} saved={accepted} />) :
      <Panel title={id ? '批次详情' : '群控记录'} extra={!id && <Button onClick={history.reload}>刷新记录</Button>}>
        <div className={s.stack}>
          {!id && <div className={s.actions}>
            <Input.Search aria-label="查找群控记录" placeholder="组名、动作标识或批次编号" allowClear maxLength={128}
              className={css.search} value={text} onChange={e => edit(e.target.value)} onSearch={value => { search(value); jump(0) }} />
            <Select aria-label="筛选批次状态" value={state} className={css.filter} options={states}
              onChange={v => { filter(v); jump(0) }} />
            {(state || keyword || before) ? <Button onClick={() => { filter(''); edit(''); search(''); jump(0) }}>重置筛选</Button> : null}
          </div>}
          {history.error ? <ErrorLine error={history.error} retry={history.reload} /> : !history.data ?
            <LoadState state="loading" /> : !history.data.items.length && !id ? <>
              <LoadState state="empty" />
              {canPlan && !before && !state && !keyword && has(account, 'nodes.manage') && <div className={s.actions}>
                <PageLink to="nodes" params={{ from: 'batches' }} label="从节点清单多选建组" />
                <PageLink to="node-groups" params={{ create: '1', from: 'batches' }} label="前往节点分组新建分组" />
              </div>}
            </> : <Records client={client} owner={canRun ? account.member.id : ''} id={id} saved={accepted}
              items={history.data.items} select={select} />}
          {!id && <Pager before={before} next={history.data?.next ?? 0} jump={jump} />}
        </div>
      </Panel>}
  </div>
}
