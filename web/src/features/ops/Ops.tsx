import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { OpsChange, OpsDefinition, OpsDetail, OpsPreview, OpsResult } from '../../api/generated'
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
import GroupSource, { Exclusions, FixedList } from './GroupSource'
import Definition, { actions, fresh, point } from './Definition'
import CommandOutput from './CommandOutput'
import { HostTarget } from './HostReceipt'
import s from '../../patterns/Fields.module.css'

const time = (at: number) => at ? new Date(at).toLocaleString() : '手动'
const statuses: Record<string, string> = { pending: '未开始', inflight: '已派发', running: '执行中', review: '待核对', unknown: '结果未知', blocked: '已阻断', success: '已成功', failed: '已失败', timeout: '已超时', paused: '已暂停', missed: '漏跑已跳过', catchup: '已补跑', overlap: '上次未结束', scheduled: '已调度' }
const verbs: Record<string, string> = { save: '保存方案', run: '立即执行', retry: '重试明确失败项', resume: '继续未开始项', resolve: '登记核对结果' }

export default function Ops({ account, client }: Context) {
  const { params, replaceQuery } = useNavigation()
  const selected = targetParam(params, 'plan')
  const list = useRead(client, 'opsList')
  const nodes = useRead(client, 'nodeList', account.scoped.includes('nodes.read'))
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<OpsDefinition>()
  const [choosing, choose] = useState(false)
  const [batch, size] = useState('1')
  const [review, confirm] = useState<OpsPreview>()
  const [detail, show] = useState<OpsDetail>()
  const [notice, report] = useState('')
  const [refreshing, refresh] = useState('')
  function refreshButton(label: string) {
    return <Button aria-label={'刷新' + label} loading={refreshing === label} disabled={busy || !!refreshing}
      onClick={() => {
        refresh(label)
        void list.reload().finally(() => refresh(''))
      }}>刷新</Button>
  }
  const [proof, record] = useState({ node: '', outcome: 'success', evidence: '' })
  useDraft(!!draft)
  const kinds = Object.keys(point).filter(k => account.scoped.includes(point[k] || '') && (point[k] !== 'ops.lifecycle' || list.data?.lifecycle))
  const canSelect = account.scoped.includes('nodes.read')
  const canGroup = canSelect && account.scoped.includes('nodes.manage') && account.permissions.includes('nodes.groups')
  const expanded = useQuery(client, 'opsExpand', {
    snapshotId: draft?.snapshotId || '', kind: draft?.kind || '', scheduled: !!draft?.missed,
  }, !!draft?.snapshotId && canGroup && !choosing)
  const fixed = expanded.data
  const detached = draft?.id && !draft.snapshotId && list.data?.plans.some(v => v.definition.id === draft.id && v.definition.snapshotId)
  const matches = draft && fixed && !fixed.tooMany && draft.nodes.length === fixed.targets.length &&
    fixed.targets.every(v => draft.nodes.includes(v.node))
  const hosts = nodes.data?.some(v => v.kind === 'server' && !v.retired)
  const create = () => start(fresh(kinds[0]))
  function start(v: OpsDefinition) {
    clear()
    report('')
    choose(false)
    edit(v)
    size(v.batches.join(','))
    show(undefined)
  }
  function load(id: string) {
    void run(async () => {
      show(await client.call('opsDetail', { id, revision: 0 }))
      await list.reload()
    })
  }
  const initialRun = params.get('run')
  const linked = useQuery(client, 'opsDetail', { id: initialRun ?? '', revision: 0 }, !!initialRun)
  useEffect(() => {
    if (linked.data?.summary.id === initialRun) show(linked.data)
  }, [initialRun, linked.data])
  const batches = batch.split(/[,，]/).map(v => Number(v.trim()))
  const split = draft && batches.every(n => Number.isInteger(n) && n > 0 && n <= 8) && batches.reduce((a, b) => a + b, 0) === draft.nodes.length
  const valid = draft?.name.trim() && split && draft.nodes.length <= 32 && (!draft.snapshotId || matches) &&
    draft.threshold <= draft.nodes.length && (!['read', 'write'].includes(draft.kind) || draft.path) && (!draft.missed || draft.cron && draft.zone)
  function prepare(action: string) {
    const definition = draft ? { ...draft, batches } : fresh()
    const input: OpsChange = { action, definition, run: { id: detail?.summary.id || '', revision: detail?.summary.revision || 0 },
      ...(action === 'resolve' ? proof : { node: '', outcome: '', evidence: '' }) }
    void run(async () => confirm(await client.call('opsPreview', input)))
  }
  function result(v: OpsResult, i: number, history: boolean) {
    const name = detail?.targets.find(n => n.node === v.node)?.name
    return <div key={i} className={s.row}>
      <div className={s.grow}>
        <strong>{name}</strong> · 第 {v.batch} 批 · 尝试 {v.attempt} 次 <Tag>{statuses[v.status]}</Tag>
        {detail?.definition.kind === 'command' && !['pending', 'inflight'].includes(v.status) ?
          <CommandOutput result={v} /> : v.exit >= 0 && <div>退出码 {v.exit} {v.retryable && ' · 可重试'}</div>}
        {v.before && <div className={s.code}>执行前　{v.before}</div>}
        {v.after && <div className={s.code}>执行后　{v.after} {v.changed && ' · 配置有差异'}</div>}
        {v.output && detail?.definition.kind !== 'command' && <pre className={s.wrap}>{v.output}</pre>}
        {v.evidence && <div>核对依据　{v.evidence}</div>}
      </div>
      {!history && v.status === 'unknown' && account.scoped.includes('ops.reconcile') && <Button onClick={() => record({ node: v.node, outcome: 'success', evidence: '' })}>核对此主机</Button>}
    </div>
  }
  return <div className={s.stack}>
    <PageHeader title="分批运维" description="先验证一台，再按批推进。每次执行固定主机顺序、凭据修订与暂停阈值。"
      actions={!draft && kinds.length > 0 && hosts && <Button type="primary" onClick={create}>新建方案</Button>} />
    {(list.error || nodes.error) && <NextStep kind="error" message={list.error || nodes.error}
      retry={() => { void list.reload(); void nodes.reload() }} />}
    {(error || linked.error) && <Alert type="error" showIcon title={error || linked.error} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {draft && list.data ? <Panel title="目标与批次">
      {choosing && canGroup ? <div className={s.stack}>
        <strong>{actions[draft.kind]} · {draft.missed ? '定时' : '手动'}</strong>
        <GroupSource client={client} draft={draft} adopt={(snapshotId, value) => {
          const ids = value.targets.map(v => v.node)
          const counts = [1]
          for (let rest = ids.length - 1; rest > 0; rest -= 8) counts.push(Math.min(rest, 8))
          edit({ ...draft, snapshotId, nodes: ids, batches: counts, threshold: Math.min(draft.threshold, ids.length) })
          size(counts.join(','))
          choose(false)
        }} />
        <Button onClick={() => choose(false)}>返回原清单</Button>
      </div> : <div className={s.stack}>
        <Definition value={draft} change={edit} batch={batch} size={size} allowed={account.scoped} nodes={nodes.data || []} page={list.data}
          source={<>
            <div className={s.actions}>
              {canGroup && <Button disabled={busy} onClick={() => { clear(); choose(true) }}>从分组生成</Button>}
              {draft.snapshotId && <Button disabled={busy} onClick={() => {
                edit({ ...draft, snapshotId: undefined, nodes: [], threshold: 1 })
                size('1')
              }}>清空并手选</Button>}
            </div>
            {draft.snapshotId && <>
              <FixedList draft={draft} nodes={nodes.data || []} batches={batches} value={fixed} change={edit} />
              {(!canGroup || expanded.error || fixed && !matches) && <Alert type="warning" showIcon
                title="原清单未变。请核对组权限、成员修订与 SSH 状态，重新冻结或展开后再预检。" />}
            </>}
          </>} />
        {draft.nodes.length > 32 ? <Alert type="warning" title="单方案最多 32 台，请拆分方案。" /> :
          draft.nodes.length > 0 && !split && <Alert type="warning" title={'各批数量应为 1 到 8 的整数，合计 ' + draft.nodes.length + ' 台。'} />}
        {detached && <Alert type="info" title="原方案来自分组。请先预览保存手选清单，再执行更新后的方案。" />}
        <div className={s.actions}>
          <Button loading={busy} disabled={!valid} onClick={() => prepare('save')}>预览保存</Button>
          <Button loading={busy} type="primary" disabled={!valid || !!detached} onClick={() => prepare('run')}>预检执行</Button>
          <Button disabled={busy} onClick={() => edit(undefined)}>取消</Button>
        </div>
      </div>}
    </Panel> : <div className={s.columns}>
      <div className={s.stack}>
        <Panel title="常用方案" extra={refreshButton('常用方案')}>
          {list.data?.plans.length === 0 && (!kinds.length || !canSelect ?
            <NextStep kind="readonly" message="创建方案需要节点读取和对应的运维操作权限，请联系管理员申请。" /> :
            hosts === false ? <NextStep kind="required" message={account.permissions.includes('nodes.create') ?
              '请登记服务器（server）类型节点，配置 SSH 端点和连接凭据，核验主机指纹后再配置运维方案。' : '请联系管理员分配可见的服务器（server）节点，并核验 SSH 主机指纹。'}
              action={<><PageLink to="nodes" label="查看节点" /><PageLink to="ssh" label="核对 SSH 接入" /></>} /> :
            hosts && <NextStep kind="empty" message="请选择已核验 SSH 主机指纹的服务器（server），先预检一台，再按批执行。"
              action={<Button onClick={create}>配置首个方案</Button>} />)}
          {selected !== undefined && list.data && <div className={s.actions}>
            <strong>{list.data.plans.some(v => v.definition.id === selected) ? '周历中的方案' : '指定方案当前不可见'}</strong>
            <Button onClick={() => replaceQuery(p => p.delete('plan'))}>显示全部方案</Button>
          </div>}
          {list.data?.plans.filter(v => selected === undefined || selected === v.definition.id).map(v => <div key={v.definition.id} className={s.row}>
            <div className={s.grow}><strong>{v.definition.name}</strong> · {v.definition.nodes.length} 台
              <div className={s.muted}>{time(v.nextAt)} {v.definition.zone}</div>
            </div>
            <Button onClick={() => start(v.definition)}>查看方案</Button>
          </div>)}
        </Panel>
        <Panel title="计划记录" extra={refreshButton('计划记录')}>
          {list.data?.ticks.length === 0 && <NextStep kind="empty" message="定时计划触发后，会在此记录执行时间和漏跑处理结果。" />}
          {list.data?.ticks.map(v => <div key={v.planId + v.due} className={s.row}>
            <div className={s.grow}>{v.name} · {statuses[v.status]}<div className={s.muted}>应执行 {time(v.due)} · 记录 {time(v.at)}</div></div>
            {v.runId && <Button onClick={() => load(v.runId)}>查看运行</Button>}
          </div>)}
        </Panel>
      </div>
      <div className={s.stack}>
        {detail && <Panel title={detail.summary.name} extra={<Button disabled={busy} onClick={() => load(detail.summary.id)}>刷新进度</Button>}>
          <div className={s.stack}>
            <div>{statuses[detail.summary.status]} · 失败 {detail.summary.failed} · 待核对 {detail.summary.unconfirmed} · 未开始 {detail.summary.pending}</div>
            <div>运行 <CopyableID value={detail.summary.id} label="复制运行编号" /> · 成员 <CopyableID value={detail.summary.member} label="复制成员标识" /></div>
            <div>固定批次 {detail.definition.batches.join(' / ')} · 累计失败阈值 {detail.definition.threshold}</div>
            {detail.summary.hostNode && <>
              <HostTarget data={detail} />
              <PageLink to="nodes" params={{ node: detail.summary.hostNode, commandRun: detail.summary.id }} label="在服务器详情查看" />
            </>}
            {detail.results.map((v, i) => result(v, i, false))}
            {detail.summary.status !== 'running' && !detail.summary.unconfirmed && <div className={s.actions}>
              {detail.results.some(v => v.retryable) && <Button onClick={() => prepare('retry')}>{verbs.retry}</Button>}
              {!!detail.summary.pending && <Button onClick={() => prepare('resume')}>{verbs.resume}</Button>}
            </div>}
            {detail.results.some(v => v.node === proof.node && v.status === 'unknown') && <div className={s.stack}>
              <div>请先核对主机实际状态　{proof.node}</div>
              <Select aria-label="核对结果" value={proof.outcome} options={[{ value: 'success', label: '已成功' }, { value: 'failed', label: '确认失败，不再重发' }]} onChange={outcome => record({ ...proof, outcome })} />
              <Input aria-label="核对依据" placeholder="工单标识" value={proof.evidence} onChange={e => record({ ...proof, evidence: e.target.value })} />
              <Button disabled={!proof.evidence} onClick={() => prepare('resolve')}>{verbs.resolve}</Button>
            </div>}
            <details><summary>逐次回执</summary>{detail.history.map((v, i) => result(v, i, true))}</details>
          </div>
        </Panel>}
        <Panel title="执行历史" extra={refreshButton('执行历史')}>
          {list.data?.runs.length === 0 && <NextStep kind="empty" message="执行过的批次会在这里显示进度和核对结果。" />}
          {list.data?.runs.map(v => <div key={v.id} className={s.row}>
            <div className={s.grow}><strong>{v.name}</strong> · {statuses[v.status]} · 失败 {v.failed}
              <div className={s.muted}>{time(v.startedAt)} · {actions[v.kind]}</div>
            </div>
            <Button onClick={() => load(v.id)}>逐台结果</Button>
          </div>)}
        </Panel>
      </div>
    </div>}
    {review && <Sensitive client={client} title={verbs[review.action] || '复核运维'}
      danger={review.action === 'save' ? (review.definition.cron ? '保存并启用定时计划。' : '保存方案，已有定时计划将停用。') : review.action === 'resolve' ? '只登记核对结果，不会重发。' : '确认后按预览的目标和批次执行。'}
      verify={proof => client.call('opsReview', { proof, id: review.id })}
      submit={async token => {
        const v = await client.call('opsApply', { token, id: review.id })
        edit(undefined)
        report(verbs[review.action] + '已受理')
        await list.reload()
        if (v.runId) load(v.runId)
      }} close={() => confirm(undefined)}>
      <div className={s.stack}>
        <div>{actions[review.definition.kind]} · {review.definition.command || review.definition.path || review.definition.name}</div>
        <div>批次 {review.definition.batches.join(' / ')} · 累计失败阈值 {review.definition.threshold} · 结果未知时停批核对</div>
        {review.definition.snapshotId && <div className={s.code}>冻结快照 {review.definition.snapshotId}</div>}
        <Exclusions rows={review.excluded} />
        {review.definition.kind === 'write' && <pre className={s.wrap}>{review.definition.content || '将写入空文件'}</pre>}
        {review.action === 'resolve' && <div>{proof.node} · {statuses[proof.outcome]} · {proof.evidence}</div>}
        {review.targets.map(v => <div key={v.node} className={s.note}>
          <strong>第 {v.batch} 批 · {v.name}</strong>
          <div className={s.code}>{v.node}</div>
          <div>主机修订 {v.nodeRevision} · 接入修订 {v.bindingRevision} · 凭据版本 {v.credentialVersion}</div>
          {v.before && <div className={s.code}>当前摘要 {v.before} {v.changed && ' · 有差异'}</div>}
          <div>影响服务　{v.services.join('、') || '无已关联服务'}</div>
          <div>影响计划　{v.plans.join('、') || '无已关联计划'}</div>
        </div>)}
      </div>
    </Sensitive>}
  </div>
}
