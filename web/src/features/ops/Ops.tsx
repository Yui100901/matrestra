import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { OpsChange, OpsDefinition, OpsFileSource, OpsPreview, OpsResult, OpsSavedTarget, OpsSummary } from '../../api/generated'
import { Failure } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import NextStep from '../../patterns/NextStep'
import CopyableID from '../../patterns/CopyableID'
import { targetParam } from '../../patterns/targetParam'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { PageHeader, Panel } from '../../ui'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Directory from './Directory'
import TargetSources from './TargetSources'
import SavedTargets, { resolveTarget, TargetDelta } from './SavedTargets'
import Settings from './Settings'
import ServerLink from './ServerLink'
import { FileComparison, type FileBaseline, validContent } from './FileSource'
import FileFollowUp from './FileFollowUp'
import { fileProblem, matchesFilePreview } from './fileChanges'
import Order from './Order'
import Plan, { Ticks } from './Plan'
import RunHistory from './RunHistory'
import Broadcast, { type BroadcastRequest } from './Broadcast'
import CommandSession from './CommandSession'
import { manualCopy } from './Versions'
import GroupSource, { FixedList, reasons } from './GroupSource'
import { GroupRound, matchesSelection } from './GroupSegments'
import Impact, { warning } from './Impact'
import Definition, { actions, fresh, point } from './Definition'
import { Occurrences, useTimingPreview } from './Timing'
import CommandOutput from './CommandOutput'
import BatchResults, { useBatchReceipt } from './BatchResults'
import { HostTarget } from './HostReceipt'
import s from '../../patterns/Fields.module.css'

function splitHosts(count: number) {
  const batches = [1]
  for (let remaining = count - 1; remaining > 0; remaining -= 8) batches.push(Math.min(8, remaining))
  return batches
}
const time = (at: number) => at ? new Date(at).toLocaleString() : '手动'
const statuses: Record<string, string> = { pending: '未开始', inflight: '已派发', running: '执行中', review: '待核对', unknown: '结果未知', blocked: '已阻断', success: '已成功', failed: '已失败', timeout: '已超时', stopped: '已停止', paused: '已暂停', missed: '漏跑已跳过', catchup: '已补跑', overlap: '上次未结束', scheduled: '已调度' }
const verbs: Record<string, string> = { save: '保存方案', run: '立即执行', retry: '重试明确失败项', resume: '继续未开始项', resolve: '登记核对结果', retire: '结束未派发项' }
const runState = (v: OpsSummary) => v.stopped ? '已结束 · 未派发 ' + v.stopped : statuses[v.status]

export default function Ops({ account, client }: Context) {
  const { params, replaceQuery } = useNavigation()
  const selected = targetParam(params, 'plan')
  const list = useRead(client, 'opsList')
  const nodes = useRead(client, 'serverList', account.scoped.includes('nodes.read'))
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<OpsDefinition>()
  const [origin, remember] = useState<{ rule: OpsSavedTarget; ids: string[] }>()
  const timing = useTimingPreview(client, draft)
  const [requestId, setRequest] = useState<string>()
  const [choosing, choose] = useState(false)
  const [batch, size] = useState('1')
  const [baseline, compare] = useState<FileBaseline>()
  const [fileDraft, setFileDraft] = useState<{ source: OpsFileSource; ids: string[] }>()
  const fileSource = draft ? fileDraft?.source : undefined
  const [review, confirm] = useState<OpsPreview & { session?: string }>()
  const initialRun = targetParam(params, 'run')
  const invalid = initialRun === null || selected === null || (selected !== undefined && initialRun !== undefined)
  const directory = selected === undefined && initialRun === undefined
  const plan = list.data?.plans.find(p => p.definition.id === selected)
  const linked = useBatchReceipt(client, initialRun && !invalid && !draft ? initialRun : undefined)
  const detail = linked.data?.summary.id === initialRun ? linked.data : undefined
  const completed = detail && !detail.summary.stopped && !detail.summary.unconfirmed &&
    !detail.summary.pending && ['success', 'failed'].includes(detail.summary.status)
  const canReadLogs = account.scoped.includes('logs.read')
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const [notice, report] = useState('')
  const [missingReceipt, uncertain] = useState(false)
  const [preflight, failedCheck] = useState('')
  const launch = useRef('')
  const group = targetParam(params, 'group')
  const groupRevision = targetParam(params, 'groupRevision')
  const saved = targetParam(params, 'saved')
  const savedRevision = targetParam(params, 'savedRevision')
  const fromRule = saved !== undefined || savedRevision !== undefined
  const startNodes = params.getAll('nodes')
  const mode = targetParam(params, 'kind')
  const targetsPage = targetParam(params, 'view') === 'targets'
  const shortcut = !targetsPage && (group !== undefined || groupRevision !== undefined || !!startNodes.length || fromRule)
  const [refreshing, refresh] = useState('')
  function refreshButton(label: string) {
    return <Button aria-label={'刷新' + label} loading={refreshing === label} disabled={busy || !!refreshing}
      onClick={() => {
        refresh(label)
        void list.reload().finally(() => refresh(''))
      }}>刷新</Button>
  }
  const [resolution, record] = useState({ node: '', outcome: 'success', evidence: '' })
  const [evidence, setEvidence] = useState('')
  const paused = detail?.summary.status === 'paused' && detail.summary.pending > 0 && !!detail.definition.id
  const current = paused ? list.data?.plans.find(p => p.definition.id === detail.definition.id)?.definition : undefined
  const stalePause = paused && current && current.revision > detail.definition.revision
  useDraft(!!draft)
  const kinds = Object.keys(point).filter(k => account.scoped.includes(point[k] || '') && (point[k] !== 'ops.lifecycle' || list.data?.lifecycle))
  const canConfigure = account.scoped.includes('ops.configure')
  const settingsId = targetParam(params, 'settings')
  const canSelect = account.scoped.includes('nodes.read')
  const canGroup = canSelect && account.scoped.includes('nodes.manage') && account.permissions.includes('nodes.groups')
  const roundId = draft?.segment?.roundId
  const expanded = useQuery(client, 'opsExpand', {
    snapshotId: draft?.snapshotId || '', kind: draft?.kind || '', scheduled: !!draft?.missed, roundId,
  }, !!draft?.snapshotId && canGroup && !choosing)
  const check = useQuery(client, 'opsExpand', {
    snapshotId: '', nodes: draft?.nodes ?? [], kind: draft?.kind || '', scheduled: !!draft?.missed,
    command: draft?.command, preset: draft?.preset,
  }, !!draft?.nodes.length && draft.nodes.length <= 32 && !choosing)
  const blocked = check.data?.excluded ?? []
  const checked = !!draft && check.data?.targets.length === draft.nodes.length && !blocked.length
  const fixed = expanded.data
  const detached = draft?.id && !draft.snapshotId && list.data?.plans.some(v => v.definition.id === draft.id && v.definition.snapshotId)
  const matches = draft && fixed && matchesSelection(draft, fixed)
  const hosts = nodes.data?.some(v => v.kind === 'server' && !v.retired)
  const create = () => start(fresh(kinds[0]))
  function start(v: OpsDefinition, source?: FileBaseline, rule?: OpsSavedTarget, file?: OpsFileSource) {
    setFileDraft(file && { source: file, ids: v.nodes })
    remember(rule && { rule, ids: v.nodes })
    compare(source)
    clear()
    report('')
    failedCheck('')
    uncertain(false)
    choose(false)
    setRequest(newRequestId())
    edit(v)
    size(v.batches.join(','))
    window.scrollTo(0, 0)
  }
  function updateDraft(next: OpsDefinition) {
    if (draft && next.nodes.length !== draft.nodes.length && batch === splitHosts(draft.nodes.length).join(',')) {
      const counts = splitHosts(next.nodes.length)
      size(counts.join(','))
      next = { ...next, batches: counts, threshold: Math.max(1, Math.min(next.threshold, next.nodes.length)) }
    }
    edit(next)
  }
  function clearShortcut(q: URLSearchParams) {
    for (const k of ['nodes', 'group', 'groupRevision', 'kind', 'saved', 'savedRevision']) q.delete(k)
  }
  useEffect(() => {
    if (!shortcut) { launch.current = ''; return }
    if (settingsId !== undefined || !nodes.data || !list.data || !directory || draft || launch.current === params.toString()) return
    launch.current = params.toString()
    const kind = mode === undefined ? kinds[0] : mode
    const rule = saved && savedRevision ? list.data.savedTargets?.find(v => v.id === saved && String(v.revision) === savedRevision) : undefined
    const matched = rule && resolveTarget(rule, nodes.data)
    const ids = matched?.rows.map(v => v.id) ?? startNodes[0]?.split(',') ?? []
    const unknown = ids.some(id => !nodes.data?.some(n => n.id === id && n.kind === 'server' && !n.retired))
    if (!kind || !kinds.includes(kind) || !canSelect || group === null ||
      (groupRevision !== undefined && (!group || !groupRevision || !/^[1-9]\d*$/.test(groupRevision))) ||
      (group && (ids.length || !canGroup)) || startNodes.length > 1 ||
      (fromRule && (!rule || !ids.length || matched?.lost || startNodes.length || group !== undefined)) ||
      ids.length > 32 || new Set(ids).size !== ids.length || unknown) {
      failedCheck('目标不可用或入口参数不明确，请返回服务器列表重新选择。')
      return
    }
    start({ ...fresh(kind), name: actions[kind] + ' · ' + (group ? '按组' : ids.length + ' 台服务器'),
      nodes: ids, batches: splitHosts(ids.length) }, undefined, rule)
    choose(!!group)
  }, [params, directory, nodes.data, list.data, draft])
  function removeTarget(id: string) {
    if (!draft) return
    const ids = draft.nodes.filter(n => n !== id)
    const counts = splitHosts(ids.length)
    edit({ ...draft, nodes: ids, batches: counts, threshold: Math.max(1, Math.min(draft.threshold, ids.length)) })
    size(counts.join(','))
    clear()
  }
  function resetRun() {
    record({ node: '', outcome: 'success', evidence: '' })
    setEvidence('')
  }
  async function reload() {
    clear()
    resetRun()
    linked.reload()
    await Promise.all([list.reload(), nodes.reload()])
  }
  function allPlans() {
    resetRun()
    clear()
    report('')
    void list.reload()
    replaceQuery(p => { p.delete('plan'); p.delete('run') })
  }
  const batches = batch.split(/[,，]/).map(v => Number(v.trim()))
  const split = draft && batches.every(n => Number.isInteger(n) && n > 0 && n <= 8) && batches.reduce((a, b) => a + b, 0) === draft.nodes.length
  const samePath = !baseline || draft?.kind === 'write' && draft.path === baseline.path && draft.nodes.every(id => baseline.hashes.has(id))
  const valid = samePath && (draft?.kind !== 'write' || validContent(draft.content) && !fileProblem(draft.content, draft.validation)) && draft?.name.trim() && split && draft.nodes.length <= 32 && (!draft.snapshotId || matches) &&
    draft.threshold <= draft.nodes.length && (draft.kind !== 'command' || !!draft.command) &&
    (!['read', 'write'].includes(draft.kind) || draft.path) && (!draft.missed || !!timing.data?.starts.length)
  const scheduled = draft?.id && list.data?.plans.find(p => p.definition.id === draft.id)?.definition.cron
  const fullRule = (d: OpsDefinition) => !d.snapshotId && !!origin && d.nodes.length === origin.ids.length &&
    origin.ids.every(id => d.nodes.includes(id))
  const saveLabel = draft?.missed ? (scheduled ? '更新定时计划' : '保存并启用定时计划') : scheduled ? '保存并停用定时计划' : '保存方案'
  async function submit(plan: OpsPreview, token?: string) {
    const receipt = await client.call('opsApply', { id: plan.id, token }).catch(err => {
      uncertain(!(err instanceof Failure) || err.status >= 500)
      throw err
    })
    if (!mounted.current || client.signal.aborted) return
    // Refresh the plan before displaying its new revision and history.
    await list.reload()
    if (!mounted.current || client.signal.aborted) return
    edit(undefined)
    resetRun()
    report(plan.action === 'save' ? '已保存' + (plan.definition.cron ? '定时' : '手动') + '方案 · ' + plan.definition.name :
      plan.action === 'retire' ? '已结束旧运行，未派发新操作' :
        plan.action === 'run' && plan.definition.kind === 'read' ? '已提交本次读取' : verbs[plan.action] + '已受理')
    replaceQuery(p => {
      clearShortcut(p)
      p.delete('plan')
      p.delete('run')
      if (receipt.runId) p.set('run', receipt.runId)
      else if (receipt.planId) p.set('plan', receipt.planId)
    })
    if (receipt.runId === initialRun) linked.reload()
    window.scrollTo(0, 0)
  }
  function prepare(action: string, restore?: OpsResult, broadcast?: BroadcastRequest) {
    if (review || draft && !checked && !broadcast || broadcast && missingReceipt) return
    if (fileSource && (action !== 'run' || broadcast || restore || !valid || missingReceipt)) return
    uncertain(false)
    failedCheck('')
    const definition = broadcast ? broadcast.definition : restore && detail ? { ...fresh('write'), name: '恢复配置文件', path: detail.definition.path,
      nodes: [restore.node], baseline: restore.after, restoreRun: detail.summary.id } :
      draft ? { ...draft, batches } : action === 'retire' && detail ? detail.definition : fresh()
    const input: OpsChange = { action, definition, fileSource, session: broadcast?.session, requestId: broadcast ? broadcast.requestId : restore ? newRequestId() :
      action === 'run' || action === 'save' && !draft?.id ? requestId : undefined,
      savedTarget: draft && origin && fullRule(definition) && (action === 'run' || action === 'save' && definition.cron)
        ? { id: origin.rule.id, revision: origin.rule.revision } : undefined,
      run: draft || restore || broadcast ? { id: '', revision: 0 } : { id: detail?.summary.id || '', revision: detail?.summary.revision || 0 },
      ...(action === 'resolve' ? resolution : { node: '', outcome: '', evidence: action === 'retire' ? evidence : '' }) }
    void run(async () => {
      const plan = await client.call('opsPreview', input).catch(err => {
        if (err instanceof Failure && err.code === 'conflict' && restore) {
          failedCheck('文件、备份或服务器信息已变化，未执行恢复。请核对当前文件和最新分发记录。')
          window.scrollTo(0, 0)
          return undefined
        }
        if (err instanceof Failure && err.code === 'conflict' && fileSource) {
          failedCheck(fileSource.mode === 'compare' ? '目标文件或读取任务已变化，请重新读取和对比。未提交本次写入。' :
            '来源任务、文件或服务器接入已变化。请取消草稿，刷新来源任务后重新核对。')
          window.scrollTo(0, 0)
          return undefined
        }
        if (err instanceof Failure && err.code === 'conflict' && draft) {
          failedCheck('预检未通过。请核对目标修订、连接状态和文件基线，再重新检查。')
          check.reload()
          nodes.reload()
          return undefined
        }
        throw err
      })
      if (!plan) return
      if (broadcast && (!plan.requiresConfirmation || plan.targets.length !== broadcast.targets.length ||
        plan.targets.some((v, i) => v.node !== broadcast.targets[i]?.node || v.nodeRevision !== broadcast.targets[i]?.nodeRevision))) {
        failedCheck('广播名单或服务器修订已变化，请刷新授权命令并重新核对。未提交本次执行。')
        window.scrollTo(0, 0)
        return
      }
      if (draft && baseline && plan.targets.some(v => baseline.hashes.get(v.node) !== v.before)) {
        failedCheck('目标文件自上次对比后已变化，请重新读取和对比。未提交本次写入。')
        return
      }
      if (fileSource && !matchesFilePreview(input, plan)) {
        failedCheck('预检未能确认原任务、文件摘要或所选服务器。请刷新后重新核对。未提交本次操作。')
        window.scrollTo(0, 0)
        return
      }
      if (restore || plan.requiresConfirmation || plan.requiresProof) confirm({ ...plan, session: broadcast?.session })
      else await submit(plan)
    })
  }
  function result(v: OpsResult, i: number, history: boolean) {
    const name = detail?.targets.find(n => n.node === v.node)?.name
    const stopped = v.status === 'blocked' && v.attempt === 0 && !!v.evidence
    const retryable = v.retryable && !detail?.summary.stopped && (!paused || current && !stalePause)
    return <div key={history ? i : v.node} className={s.row} role={!history ? 'group' : undefined}
      aria-label={history ? undefined : (name || v.node) + ' 执行结果'}>
      <div className={s.grow}>
        <strong>{name}</strong> · 第 {v.batch} 批 · 尝试 {v.attempt} 次 <Tag>{stopped ? '已结束，未派发' : statuses[v.status]}</Tag>
        {!history && detail?.definition.kind === 'command' && <div className={s.code}>
          {detail.definition.command}{detail.definition.preset && ' ' + detail.definition.preset} · {v.node}
        </div>}
        {!stopped && detail?.definition.kind === 'command' && !detail.outputHidden && !['pending', 'inflight'].includes(v.status) ?
          <CommandOutput result={v} allowRetry={!!retryable} /> :
          v.exit >= 0 && <div>退出码 {v.exit} {retryable && ' · 可重试'}</div>}
        {v.before && <div className={s.code}>执行前　{v.before}</div>}
        {v.after && <div className={s.code}>执行后　{v.after} {v.changed && ' · 配置有差异'}</div>}
        {!history && v.status === 'success' && v.backup && v.changed && detail?.definition.kind === 'write' &&
          detail.summary.status !== 'running' && !detail.definition.restoreRun && kinds.includes('write') && <div className={s.actions}>
            <Button disabled={busy} onClick={() => prepare('run', v)}>预检恢复上一版</Button>
            <span className={s.muted}>{v.before === 'missing' ? '恢复将移除本次新建的文件。' : '每台服务器只保留该文件的上一版。'}</span>
          </div>}
        {v.output && detail?.definition.kind !== 'command' && <pre className={s.wrap}>{v.output}</pre>}
        {v.evidence && <div className={s.code}>{stopped ? '处置工单' : '核对依据'}　{v.evidence}</div>}
      </div>
      {!history && v.status === 'unknown' && account.scoped.includes('ops.reconcile') && <Button onClick={() => record({ node: v.node, outcome: 'success', evidence: '' })}>核对此主机</Button>}
    </div>
  }
  if (targetsPage) {
    const initial = startNodes[0]?.split(',')
    if (!canSelect || !directory || group !== undefined || fromRule || mode !== undefined || settingsId !== undefined ||
      startNodes.length > 1 || initial && (!initial.length || initial.length > 32 || new Set(initial).size !== initial.length)) {
      return <Alert type="warning" title="常用目标不可用，请核对权限和链接。" />
    }
    const reloadTargets = async () => { await Promise.all([nodes.reload(), list.reload()]) }
    if (nodes.error || list.error) return <NextStep kind="error" message={nodes.error || list.error} retry={reloadTargets} />
    if (!nodes.data || !list.data) return <div>正在读取常用目标…</div>
    if (initial?.some(id => !nodes.data?.some(n => n.id === id && !n.retired))) {
      return <Alert type="warning" title="所选服务器已不可用，请返回服务器管理重新选择。"
        action={<PageLink to="servers" label="服务器管理" />} />
    }
    return <SavedTargets client={client} rules={list.data.savedTargets ?? []} servers={nodes.data} initial={initial}
      kinds={kinds} reload={reloadTargets} />
  }
  if (settingsId !== undefined) {
    if (!settingsId || !canConfigure || !canSelect || !directory || shortcut) return <Alert type="warning" title="运维设置不可用，请核对权限和链接。" />
    if (!nodes.data) return nodes.error ? <NextStep kind="error" message={nodes.error} retry={nodes.reload} /> : <div>正在读取服务器…</div>
    return <Settings client={client} nodes={nodes.data} canGroup={canGroup} initial={settingsId} />
  }
  return <div className={s.stack}>
    <PageHeader title="分批运维" description="先验证一台，再按批推进。每次执行固定主机顺序、凭据修订与暂停阈值。"
      actions={!draft && (directory ? <div className={s.actions}>
        {canSelect && <PageLink to="ops" params={{ view: 'targets' }} label="常用目标" />}
        {canConfigure && canSelect && <PageLink to="ops" params={{ settings: 'all' }} label="运维设置" />}
        {canSelect && kinds.includes('command') && hosts && <Button onClick={() => start({ ...fresh(), name: '命令广播' })}>命令广播</Button>}
        {kinds.length > 0 && hosts && <Button type="primary" onClick={create}>新建方案</Button>}
      </div> :
        <Button disabled={busy} onClick={allPlans}>显示全部方案</Button>)} />
    {(list.error || nodes.error) && <NextStep kind="error" message={list.error || nodes.error}
      retry={() => { void list.reload(); void nodes.reload() }} />}
    {(error || missingReceipt) && <Alert type="error" showIcon title={error || '执行回执待核对'}
      description={missingReceipt && '未收到确定的提交回执，请先核对常用方案或执行历史，避免重复提交。'} />}
    {preflight && <Alert type="warning" title={preflight} closable={{onClose: () => failedCheck('')}} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {!draft && !invalid && detail?.definition.segment && canGroup && kinds.includes(detail.definition.kind) &&
      <GroupRound client={client} detail={detail} busy={busy || !!review} start={d => { start(d); choose(true) }} />}
    {draft && list.data ? <Panel title="目标与批次">
      {initialRun && <PageLink to="ops" params={{ run: initialRun }} label="查看来源任务" newTab />}
      {choosing && canGroup ? <div className={s.stack}>
        <strong>{actions[draft.kind]} · {draft.missed ? '定时' : '手动'}</strong>
        <GroupSource servers={nodes.data ?? []} initialGroup={group || undefined} initialRevision={groupRevision || undefined}
          client={client} draft={draft} adopt={(snapshotId, ids, segment) => {
          remember(undefined)
          if (draft.snapshotId === snapshotId && draft.nodes.length === ids.length && ids.every(id => draft.nodes.includes(id))) {
            edit({ ...draft, segment })
          } else {
            const counts = splitHosts(ids.length)
            edit({ ...draft, snapshotId, segment, nodes: ids, batches: counts, threshold: Math.min(draft.threshold, ids.length) })
            size(counts.join(','))
          }
          choose(false)
        }} />
        {initialRun && !draft.nodes.length ? <Button onClick={() => { choose(false); edit(undefined) }}>返回原任务</Button> :
          <Button onClick={() => choose(false)}>返回原清单</Button>}
      </div> : <div className={s.stack} inert={busy}>
        {origin && <div className={s.stack}>
          <strong>常用目标 · {origin.rule.name}</strong>
          {fullRule(draft) ? <TargetDelta rule={origin.rule} servers={nodes.data ?? []}
            rows={(nodes.data ?? []).filter(v => origin.ids.includes(v.id))} /> :
            <span className={s.muted}>已改为手选目标，本次不会更新常用目标的比较基准。</span>}
        </div>}
        {baseline && <Alert type={samePath ? 'info' : 'warning'} title={'参考来源 · ' + baseline.source}
          description={samePath ? '已固定原始对比摘要，目标文件变化后会阻断本次写入。' : '对比草稿只允许修改原路径和已选服务器的文件，请取消并重新选择。'} />}
        {fileSource?.mode === 'retry' && <Alert type="info" title="重新预览分发"
          description="仅向勾选的失败或冲突服务器写入原内容。预检会读取当前摘要，请核对变化后再确认。" />}
        {fileSource?.mode === 'reload' && <Alert type="warning" title="重载命令草稿"
          description={'请手动选择授权命令。确认执行前会再次核对 ' + fileSource.path + ' 的写后摘要，文件变化将阻断命令。'} />}
        <Definition fileFollowUp={!!fileSource} preview={timing} catalog={check.data && draft.kind === 'command' ? (check.data.commands ?? []) : undefined} value={draft} change={updateDraft} batch={batch} size={size} allowed={account.scoped} nodes={(nodes.data ?? []).filter(v => !fileDraft || fileDraft.ids.includes(v.id))} page={list.data}
          source={<>
            {!fileSource && !draft.snapshotId && <TargetSources servers={nodes.data ?? []} plans={list.data.plans} saved={list.data.savedTargets ?? []} apply={(ids, rule) => {
              remember(rule && { rule, ids })
              const counts = splitHosts(ids.length)
              edit({ ...draft, nodes: ids, batches: counts, threshold: Math.min(draft.threshold, ids.length) })
              size(counts.join(','))
            }} />}
            <div className={s.actions}>
              {!fileSource && canGroup && <Button disabled={busy} onClick={() => { clear(); choose(true) }}>{draft.segment ? '重新选择分段' : '从分组生成'}</Button>}
              {draft.snapshotId && !roundId && <Button disabled={busy} onClick={() => {
                edit({ ...draft, snapshotId: undefined, segment: undefined, nodes: [], threshold: 1 })
                size('1')
              }}>清空并手选</Button>}
            </div>
            {draft.snapshotId && <>
              <FixedList draft={draft} nodes={nodes.data || []} batches={batches} value={fixed} change={edit} />
              {(!canGroup || expanded.error || fixed && !matches) && <Alert type="warning" showIcon
                title="原清单未变。请核对组权限、成员修订与 SSH 状态，重新冻结或展开后再预检。" />}
            </>}
          </>} />
        {!!draft.nodes.length && draft.nodes.length <= 32 && <div className={s.actions}>
          <span>快速分批</span>
          <Button size="small" onClick={() => size(splitHosts(draft.nodes.length).join(','))}>首台验证后每批 8 台</Button>
          <Button size="small" onClick={() => size(draft.nodes.map(() => 1).join(','))}>逐台执行</Button>
          <Button size="small" disabled={draft.nodes.length > 8} onClick={() => size(String(draft.nodes.length))}>单批执行</Button>
        </div>}
        {draft.nodes.length > 32 ? <Alert type="warning" title="单方案最多 32 台，请拆分方案。" /> :
          draft.nodes.length > 0 && !split && <Alert type="warning" title={'各批数量应为 1 到 8 的整数，合计 ' + draft.nodes.length + ' 台。'} />}
        {split && !draft.snapshotId && <Order definition={{ ...draft, batches }} nodes={nodes.data ?? []} edit={edit} />}
        {!!draft.nodes.length && draft.nodes.length <= 32 && <div className={s.stack}>
          <div className={s.actions}>
            <strong>{check.error ? '未能检查' : !check.data ? '正在核对主机…' : checked ? '主机检查通过' : '主机检查未通过'}</strong>
            <Button size="small" onClick={() => { check.reload(); nodes.reload(); if (draft.snapshotId) expanded.reload() }}>重新检查主机</Button>
          </div>
          {check.error && <Alert type="error" title={check.error} />}
          {!!blocked.length && <Alert type="warning" title="以下主机未通过检查，未派发任务。请补齐配置后重新检查。" />}
          {blocked.map(v => <div className={s.row} key={v.node}>
            <div className={s.grow}>{draft.nodes.indexOf(v.node) + 1}. {v.name || '目标不可用'} · {v.duplicateOf ? '与另一台主机指纹重复' : reasons[v.reason ?? ''] || '未通过检查'}</div>
            {v.name && (v.reason === 'command_disabled' || v.reason === 'command_mismatch' || v.reason === 'lifecycle_disabled' ?
              canConfigure && <PageLink to="ops" params={{ settings: v.node }} label="核对运维设置" newTab /> :
              <ServerLink id={v.node} tab="ssh" label="核对接入" newTab />)}
            {!draft.snapshotId && <Button size="small" onClick={() => removeTarget(v.node)}>移出清单</Button>}
          </div>)}
        </div>}
        {detached && <Alert type="info" title="原方案来自分组。请先保存手选清单，再执行更新后的方案。" />}
        {!fileSource && draft.kind === 'command' && !!draft.nodes.length && draft.nodes.length <= 32 && !draft.missed && !roundId &&
          <Broadcast key={draft.nodes.join(',')} client={client} servers={nodes.data ?? []} value={{ ...draft, batches }}
            disabled={busy || !!review || missingReceipt || !split || !!detached || !!draft.snapshotId && !matches}
            preview={v => prepare('run', undefined, v)} />}
        <div className={s.muted}>{fileSource ? '本次只执行一次。预检不会写入文件或执行命令。' : roundId ? '沿用本轮的操作内容，仅预检和执行当前选择的分段。' :
          <>保存和执行前都会只读预检主机。{draft.missed ? '保存后将按定时设置执行。' : '保存方案不会派发执行任务。'}立即执行只运行一次，不会保存或启用计划。</>}</div>
        <div className={s.actions}>
          {!fileSource && !roundId && <Button loading={busy} disabled={!valid || !checked} onClick={() => prepare('save')}>{saveLabel}</Button>}
          <Button loading={busy} type="primary" disabled={!valid || !checked || !!detached || !!fileSource && missingReceipt} onClick={() => prepare('run')}>{draft.kind === 'read' ? '立即读取' : '预检执行'}</Button>
          <Button disabled={busy} onClick={() => { clear(); failedCheck(''); if (shortcut) replaceQuery(clearShortcut); edit(undefined); window.scrollTo(0, 0) }}>取消</Button>
        </div>
      </div>}
    </Panel> : invalid ? <Alert type="warning" showIcon title="无法定位方案或运行，请检查链接。" /> :
      selected !== undefined ? (plan && list.data ? <Plan key={plan.definition.id + '/' + plan.definition.revision}
        client={client} page={list.data} plan={plan} nodes={nodes.data ?? []} state={runState} statuses={statuses}
        canReadLogs={canReadLogs} kinds={kinds} edit={canSelect ? start : undefined} refresh={reload} /> :
        list.data && <Alert type="info" showIcon title="指定方案当前不可见" />) :
      initialRun !== undefined ? <>
        {linked.error && <NextStep kind="error" message={linked.error} retry={reload} />}
        {detail && <Panel title={detail.summary.name} extra={<Button disabled={busy} onClick={reload}>刷新进度</Button>}>
          <div className={s.stack}>
            <div className={s.actions}>
              <span>开始于 {time(detail.summary.startedAt)} · {detail.summary.due ? '定时' : '手动'}</span>
              {detail.definition.id && <span>执行时方案修订 {detail.definition.revision}</span>}
              {list.data?.plans.some(p => p.definition.id === detail.definition.id) &&
                <PageLink to="ops" params={{ plan: detail.definition.id }} label="查看当前方案" />}
            </div>
            <Order definition={detail.definition} nodes={nodes.data ?? []} frozen={detail.targets} canReadLogs={canReadLogs} />
            <div>{runState(detail.summary)} · 失败 {detail.summary.failed} · 待核对 {detail.summary.unconfirmed} · 未开始 {detail.summary.pending}</div>
            {detail.outputHidden && <Alert type="warning" title="当前授权或主机配置已变化，本轮和历史命令输出已隐藏。" />}
            <div>运行 <CopyableID value={detail.summary.id} label="复制运行编号" /> · 成员 <CopyableID value={detail.summary.member} label="复制成员标识" /></div>
            <div>固定批次 {detail.definition.batches.join(' / ')} · 累计失败阈值 {detail.definition.threshold}</div>
            {detail.summary.hostNode && <>
              <HostTarget data={detail} />
              <ServerLink id={detail.summary.hostNode} run={detail.summary.id} label="在服务器详情查看" />
            </>}
            {detail.fileSource && <div className={s.actions}>
              <PageLink to="ops" params={{ run: detail.fileSource.run.id }} label="查看来源任务" />
              <span className={s.code}>{detail.fileSource.path} · 来源修订 {detail.fileSource.run.revision}</span>
            </div>}
            {detail.definition.restoreRun && <div className={s.actions}>
              <PageLink to="ops" params={{ run: detail.definition.restoreRun }} label="查看原分发记录" />
              <span className={s.code}>{detail.definition.path}</span>
            </div>}
            {canSelect && kinds.includes(detail.definition.kind) && !detail.definition.restoreRun && <div className={s.actions}>
              <Button disabled={busy} onClick={() => start(manualCopy(detail.definition, ' 副本'))}>按本次任务新建方案</Button>
              <span className={s.muted}>保留原操作和执行顺序，重新预检当前主机。不会复制定时设置。</span>
            </div>}
            {detail.summary.session && !detail.outputHidden && canSelect && kinds.includes('command') && detail.definition.kind === 'command' &&
              <CommandSession key={detail.summary.id + '/session'} client={client} detail={detail} servers={nodes.data ?? []}
                disabled={busy || !!review || missingReceipt} preview={v => prepare('run', undefined, v)} />}
            {!detail.summary.session && !detail.fileSource && completed && canSelect && kinds.includes('command') && detail.definition.kind === 'command' &&
              <Broadcast key={detail.summary.id + '/broadcast'} client={client} servers={nodes.data ?? []} value={manualCopy(detail.definition, ' 续发')}
                disabled={busy || !!review || missingReceipt} preview={v => prepare('run', undefined, v)} />}
            {detail.definition.kind === 'read' && detail.summary.status !== 'running' && <FileComparison key={detail.summary.id + '/files/' + detail.summary.revision} data={detail}
              prepare={canSelect && kinds.includes('write') ? (ids, content, source) => start({ ...fresh('write'), nodes: ids, content,
                name: '配置分发 · ' + source.path.slice(-30), validation: source.validation || undefined, path: source.path, batches: splitHosts(ids.length) }, source, undefined,
                { mode: 'compare', path: source.path, reference: source.reference, run: { id: detail.summary.id, revision: detail.summary.revision } }) : undefined} />}
            {detail.definition.kind === 'write' && detail.summary.status !== 'running' &&
              <FileFollowUp key={detail.summary.id + '/follow/' + detail.summary.revision} data={detail} disabled={busy || !!review || missingReceipt}
                canWrite={canSelect && kinds.includes('write')} canCommand={kinds.includes('command')} open={(mode, ids) => {
                  const { path, content, baseline, validation } = detail.definition
                  const draft = mode === 'retry' ? { ...fresh('write'), name: '重新分发 · ' + path.slice(-30), path, content, baseline, validation } :
                    { ...fresh('command'), name: '重载配置 · ' + path.slice(-30), command: '' }
                  start({ ...draft, nodes: ids, batches: splitHosts(ids.length) }, undefined, undefined,
                    { mode, path, run: { id: detail.summary.id, revision: detail.summary.revision } })
                }} />}
            <BatchResults key={detail.summary.id} data={detail} render={result} client={client}
              servers={nodes.data ?? []} disabled={busy || !!review || missingReceipt}
              begin={canSelect && kinds.includes('command') ? ids => start({ ...fresh(), nodes: ids, command: '',
                name: '核对异常 · ' + ids.length + ' 台服务器', batches: splitHosts(ids.length) }) : undefined} />
            {paused && list.data && !current && <div className={s.note}>当前方案不可见。请刷新进度并核对权限，旧运行仍会保持暂停。</div>}
            {stalePause && !detail.summary.unconfirmed && !detail.results.some(v => v.status === 'inflight' || v.status === 'unknown') && <div className={s.stack} inert={busy}>
              <div className={s.note}>方案已换版，本次运行无法继续或重试。{current.cron && '旧运行结束前，同一方案的定时任务仍会跳过。'}</div>
              {account.scoped.includes('ops.retire') ? <>
                <label className={s.field}>处置工单<Input maxLength={80} value={evidence} placeholder="例如 OPS-204" onChange={e => setEvidence(e.target.value)} /></label>
                <div className={s.muted}>以英文字母或数字开头，可含点、短横线和下划线。</div>
                <Button danger disabled={!/^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$/.test(evidence)} onClick={() => prepare('retire')}>{verbs.retire}</Button>
              </> : <div>请申请相关主机的「结束旧版运行的未派发项」权限。</div>}
            </div>}
            {list.data && kinds.includes(detail.definition.kind) && (!paused || current && !stalePause) && !detail.summary.stopped && detail.summary.status !== 'running' && !detail.summary.unconfirmed && <div className={s.actions}>
              {detail.results.some(v => v.retryable) && <Button onClick={() => prepare('retry')}>{verbs.retry}</Button>}
              {!!detail.summary.pending && <Button onClick={() => prepare('resume')}>{verbs.resume}</Button>}
            </div>}
            {detail.results.some(v => v.node === resolution.node && v.status === 'unknown') && <div className={s.stack} inert={busy}>
              <div>请先核对主机实际状态　{resolution.node}</div>
              <Select aria-label="核对结果" value={resolution.outcome} options={[{ value: 'success', label: '已成功' }, { value: 'failed', label: '确认失败，不再重发' }]} onChange={outcome => record({ ...resolution, outcome })} />
              <Input aria-label="核对依据" placeholder="工单标识" value={resolution.evidence} onChange={e => record({ ...resolution, evidence: e.target.value })} />
              <Button disabled={!resolution.evidence.trim()} onClick={() => prepare('resolve')}>{verbs.resolve}</Button>
            </div>}
            <details><summary>逐次回执</summary>{detail.history.map((v, i) => result(v, i, true))}</details>
          </div>
        </Panel>}
      </> : <>
      <Panel title="常用方案" extra={refreshButton('常用方案')}>
        {list.data?.plans.length === 0 && (!kinds.length || !canSelect ?
          <NextStep kind="readonly" message="创建方案需要服务器读取和对应的运维操作权限，请联系管理员申请。" /> :
          hosts === false ? <NextStep kind="required" message={account.permissions.includes('nodes.create') ?
            '请先登记服务器，配置 SSH 接入并核验主机指纹，再创建运维方案。' : '请联系管理员分配服务器并核验 SSH 主机指纹。'}
            action={<><ServerLink label="前往服务器管理" /></>} /> :
          hosts && <NextStep kind="empty" message="请选择已核验 SSH 主机指纹的服务器，先预检一台，再按批执行。"
            action={<Button onClick={create}>配置首个方案</Button>} />)}
        {!!list.data?.plans.length && <Directory page={list.data} />}
      </Panel>
      <div className={s.columns}>
        <Panel title="计划记录" extra={refreshButton('计划记录')}>
          {list.data && <Ticks ticks={list.data.ticks} statuses={statuses} />}
        </Panel>
        <Panel title="执行历史" extra={refreshButton('执行历史')}>
          {list.data?.runs.length === 0 && <NextStep kind="empty" message="执行过的批次会在这里显示进度和核对结果。" />}
          {!!list.data?.runs.length && <RunHistory items={list.data.runs} servers={nodes.data ?? []} state={runState} />}
        </Panel>
      </div>
    </>}
    {review && <Sensitive client={client} title={review.session ? review.session === 'new' ? '开启命令会话' : '发送本轮命令' :
      review.definition.restoreRun && review.action === 'run' ? '恢复配置文件' :
      review.action === 'save' ? saveLabel : verbs[review.action] || '复核运维'}
      danger={warning(review)}
      {...(review.requiresProof
        ? { verify: proof => client.call('opsReview', { proof, id: review.id }) }
        : { acknowledge: () => client.call('opsReview', { id: review.id }) })}
      submit={token => submit(review, token)} close={() => confirm(undefined)}>
      {review.action === 'save' && review.definition.cron && !!timing.data?.starts.length &&
        <Occurrences zone={review.definition.zone} cron={review.definition.cron} starts={timing.data.starts} />}
      <Impact review={review} actor={account.member.displayName + '（' + account.member.handle + '）'} />
    </Sensitive>}
  </div>
}
