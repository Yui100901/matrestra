import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { OpsChange, OpsDefinition, OpsDetail, OpsPreview, OpsResult } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import CopyableID from '../../patterns/CopyableID'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { PageHeader, Panel } from '../../ui'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Definition, { actions, fresh, point } from './Definition'
import s from '../../patterns/Fields.module.css'

const time = (at: number) => at ? new Date(at).toLocaleString() : '手动'
const statuses: Record<string, string> = { pending: '未开始', inflight: '已派发', running: '执行中', review: '待核对', unknown: '结果未知', blocked: '已阻断', success: '已成功', failed: '已失败', paused: '已暂停', missed: '漏跑已跳过', catchup: '已补跑', overlap: '上次未结束', scheduled: '已调度' }
const verbs: Record<string, string> = { save: '保存方案', run: '立即执行', retry: '重试明确失败项', resume: '继续未开始项', resolve: '登记核对结果' }

export default function Ops({ account, client }: Context) {
  const { params } = useNavigation()
  const [selected, selectPlan] = useState(params.get('plan'))
  const list = useRead(client, 'opsList')
  const nodes = useRead(client, 'nodeList', account.scoped.includes('nodes.read'))
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<OpsDefinition>()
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
  const hosts = nodes.data?.some(v => v.kind === 'server' && !v.retired)
  const create = () => start(fresh(kinds[0]))
  function start(v: OpsDefinition) {
    clear()
    report('')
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
  const valid = draft?.name.trim() && batches.every(n => Number.isInteger(n) && n > 0 && n <= 8) && batches.reduce((a, b) => a + b, 0) === draft.nodes.length &&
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
        {v.exit >= 0 && <div>退出码 {v.exit} {v.retryable && ' · 可重试'}</div>}
        {v.before && <div className={s.code}>执行前　{v.before}</div>}
        {v.after && <div className={s.code}>执行后　{v.after} {v.changed && ' · 配置有差异'}</div>}
        {v.output && <pre className={s.wrap}>{v.output}</pre>}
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
      <div className={s.stack}>
        <Definition value={draft} change={edit} batch={batch} size={size} allowed={account.scoped} nodes={nodes.data || []} page={list.data} />
        <div className={s.actions}>
          <Button loading={busy} disabled={!valid} onClick={() => prepare('save')}>预览保存</Button>
          <Button loading={busy} type="primary" disabled={!valid} onClick={() => prepare('run')}>预检执行</Button>
          <Button onClick={() => edit(undefined)}>取消</Button>
        </div>
      </div>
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
          {selected && list.data && <div className={s.actions}>
            <strong>{list.data.plans.some(v => v.definition.id === selected) ? '周历中的方案' : '指定方案当前不可见'}</strong>
            <Button onClick={() => selectPlan(null)}>显示全部方案</Button>
          </div>}
          {list.data?.plans.filter(v => !selected || selected === v.definition.id).map(v => <div key={v.definition.id} className={s.row}>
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
        <div>{actions[review.definition.kind]} · {review.definition.command || review.definition.path || review.definition.name} · 暂停阈值 {review.definition.threshold}</div>
        {review.definition.kind === 'write' && <pre className={s.wrap}>{review.definition.content || '将写入空文件'}</pre>}
        {review.action === 'resolve' && <div>{proof.node} · {statuses[proof.outcome]} · {proof.evidence}</div>}
        {review.targets.map(v => <div key={v.node} className={s.note}>
          <strong>第 {v.batch} 批 · {v.name}</strong>
          <div>主机修订 {v.nodeRevision} · 接入修订 {v.bindingRevision} · 凭据版本 {v.credentialVersion}</div>
          {v.before && <div className={s.code}>当前摘要 {v.before} {v.changed && ' · 有差异'}</div>}
          <div>影响服务　{v.services.join('、') || '无已关联服务'}</div>
          <div>影响计划　{v.plans.join('、') || '无已关联计划'}</div>
        </div>)}
      </div>
    </Sensitive>}
  </div>
}
