import { Suspense, useEffect, useState } from 'react'
import { Alert, Button, Checkbox } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { ServiceDetail, ServiceImpact, ServicePolicy, ServiceRef } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { useListPosition } from '../../patterns/visits'
import { parkedForm } from '../../patterns/parked'
import { policyChanges, policyDraft } from './policyDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Directory, { clearSelection, Status, type Selection } from './Directory'
import RelatedLogs from '../../patterns/RelatedLogs'
import Health, { clearHistory, date, label } from './Health'
import { Policy, createPolicy, validAddress } from './Policy'
import Networks from './Networks'
import s from '../../patterns/Fields.module.css'
import css from './Monitor.module.css'

const usePolicyDraft = parkedForm(policyDraft, '不暂存目标、口令或审批信息。未改动的目标按权限重新读取，新增和改过的目标需要重新填写。',
  async (me, saved, client) => {
    if (!saved.id) return me.permissions.includes('services.create')
    if (!me.scoped.includes('services.read') || !me.scoped.includes('services.manage')) return false
    // Recheck the exact object without fetching targets or starting probes.
    const { objects } = await client.call('capabilities', undefined)
    return objects.some(v => v.module === 'services' && v.id === saved.id &&
      v.actions.includes('services.read') && v.actions.includes('services.manage'))
  })

function Views({ runtime = false }: { runtime?: boolean }) {
  const { links, navigate } = useNavigation()
  const servers = links.find(v => v.id === 'servers')?.ServiceRuntime
  const containers = links.some(v => v.id === 'containers')
  if (!servers && !containers) return null
  return <nav aria-label="服务管理视图" className={css.views}>
    <Button type={!runtime ? 'primary' : 'default'} aria-current={!runtime ? 'page' : undefined}
      onClick={() => navigate('/console/services')}>已登记服务</Button>
    {servers && <Button type={runtime ? 'primary' : 'default'} aria-current={runtime ? 'page' : undefined}
      onClick={() => { if (!runtime) navigate('/console/services?view=systemd') }}>服务器服务</Button>}
    <PageLink to="containers" label="Docker 容器" />
  </nav>
}

export default function Services(props: Context) {
  const { links, params } = useNavigation()
  if (params.get('networks') === '1') return <Networks client={props.client} allowed={props.account.permissions.includes('platform.modules')} />
  if (params.get('view') === 'systemd') {
    const Runtime = links.find(v => v.id === 'servers')?.ServiceRuntime
    return <div className={s.stack}>
      <PageHeader title="服务监控" />
      <Views runtime />
      {Runtime ? <Suspense fallback={<LoadState state="loading" />}><Runtime {...props} /></Suspense> :
        <NextStep kind="readonly" message="当前账号或安装无法查看服务器服务。"
          action={<PageLink to="services" label="返回已登记服务" />} />}
    </div>
  }
  return <Registered {...props} />
}

function Registered({ account, client }: Context) {
  const { params, navigate, memory, replaceQuery, returnPath } = useNavigation()
  const focused = params.has('service')
  const selected = params.getAll('service').length === 1 ? params.get('service') : null
  const canRead = account.scoped.includes('services.read')
  const canCreate = account.permissions.includes('services.create')
  const list = useRead(client, 'serviceList', canRead)
  const { run, busy, error, clear } = useAction()
  const [selection, search] = useState<Selection>(() => ({
    keyword: memory.filters?.keyword ?? '', filter: memory.filters?.filter ?? '', offset: memory.filters?.offset ?? 0,
    kind: memory.filters?.kind ?? '', order: memory.filters?.order ?? '',
  }))
  const [auto, setAuto] = useState(true)
  const [period, setPeriod] = useState(memory.filters?.serviceHistory ?? clearHistory)
  const [detail, show] = useState<ServiceDetail>()
  // Policy edits always return a new object. The untouched registration
  // form has nothing to park or discard when returning to the directory.
  const [blank] = useState(() => createPolicy())
  const host = params.getAll('node').length === 1 && account.scoped.includes('ssh.read') ? params.get('node') : null
  const [draft, edit] = useState<ServicePolicy | undefined>(() => canCreate && !params.has('service') &&
    params.getAll('register').length === 1 && params.get('register') === '1' ? host ? createPolicy(host) : blank : undefined)
  const [requestId, setRequest] = useState<string | undefined>(() => draft ? newRequestId() : undefined)
  const [plan, confirm] = useState<{ policy: ServicePolicy; impact: ServiceImpact }>()
  const review = plan?.impact.after
  const before = plan?.impact.before
  const [notice, report] = useState('')
  const target = selected ? list.data?.items.find(v => v.id === selected) : undefined
  const current = detail && target && detail.policy.id === target.id && detail.policy.revision >= target.revision ? detail : undefined
  useEffect(() => {
    if (target && !busy && !draft && !current && !error) load(target, false, true)
  }, [target, busy, draft, current, error])
  // Poll the authorized directory only. Actual probes run exclusively on
  // demand or via a separately approved schedule on the host.
  useEffect(() => {
    if (!auto || !canRead || focused || draft || busy || !list.data?.items.length) return
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void list.reload()
    }, 15000)
    return () => window.clearInterval(timer)
  }, [auto, canRead, focused, draft, busy, list.reload, list.data?.items.length])
  const ready = !canRead || !!list.error || !!list.data && (!target || !!current || !!error)
  useListPosition(memory, ready, draft ? undefined : { ...selection, serviceHistory: period })
  const parked = usePolicyDraft({ account, client, draft: draft === blank ? undefined : draft, locked: busy || !!review,
    close: () => {
      start(undefined)
      show(undefined)
      replaceQuery(q => q.delete('service'))
    },
    check: async (me, saved) => {
      if (!saved.id) {
        if (!me.permissions.includes('services.create')) return
        return { resume: () => start({ ...saved, enabled: saved.enabled && me.scoped.includes('services.probe') }) }
      }
      if (!me.scoped.includes('services.read') || !me.scoped.includes('services.manage')) return
      const current = (await client.call('serviceList', undefined)).items.find(v => v.id === saved.id)
      if (!current) return
      const live = await client.call('serviceDetail', { id: current.id, revision: current.revision })
      if (!live.canManage) return
      if (live.policy.revision !== saved.revision) return { changes: policyChanges(saved, live.policy) }
      const addresses = saved.addresses.map(a => {
        const prior = a.id && live.policy.addresses.find(v => v.id === a.id && v.source === a.source && v.sourceRevision === a.sourceRevision)
        return prior ? { ...a, target: prior.target } : { ...a, id: '', sourceRevision: 0 }
      })
      return { resume: () => {
        show(live)
        start({ ...saved, addresses, enabled: live.canProbe && saved.enabled })
      } }
    },
  })
  const permissions = <PageLink to="capabilities" label="查看我的权限" />
  function emptyState() {
    if (focused) return <NextStep kind="readonly" message="当前列表中无法查看指定服务。可显示全部服务，或核对查看范围。" action={permissions} />
    if (parked.pending) return <NextStep kind="empty" message="可先处理上方的暂存草稿。" />
    if (canCreate) return <div className={css.empty}>
      <strong>还没有登记服务</strong>
      <span>登记网站、API 或健康检查地址。填写负责人和第一个地址后，可以先手动检测，再开启定时探测和连续异常告警。</span>
      <Button onClick={() => start(blank)}>接入第一个服务</Button>
    </div>
    return <NextStep kind="readonly" message="你可以浏览授权范围内的服务。登记新服务需要单独授权。" action={permissions} />
  }
  function refresh() {
    clear()
    show(undefined)
    void list.reload()
  }
  function load(v: ServiceRef, probe = false, keepNotice = false, modify = false) {
    void run(async () => {
      if (!keepNotice) report('')
      try {
        const next = await client.call(probe ? 'serviceProbe' : 'serviceDetail', { id: v.id, revision: v.revision, addressId: v.addressId })
        if (next.policy.id !== v.id) throw new Error('服务已变化，请刷新。')
        show(next)
        if (modify && next.canManage) start(next.policy)
        if (probe) report('已完成探测 · ' + next.policy.name + (v.addressId ? ' · ' + next.policy.addresses.find(a => a.id === v.addressId)?.label : ''))
        if (!keepNotice || next.policy.revision !== v.revision) await list.reload()
      } catch (e) {
        show(undefined)
        throw e
      }
    })
  }
  function start(p?: ServicePolicy) {
    clear()
    report('')
    if (p && !p.id) show(undefined)
    setRequest(p && !p.id ? newRequestId() : undefined)
    if (p && p.id !== selected) {
      setPeriod(clearHistory)
      replaceQuery(q => p.id ? q.set('service', p.id) : q.delete('service'))
    }
    if (!p) replaceQuery(q => { q.delete('register'); q.delete('node') })
    edit(p)
  }
  const valid = draft && draft.name.trim() && draft.owner.trim() && draft.addresses.length > 0 &&
    draft.addresses.every(a => validAddress(a, draft.addresses)) &&
    ((!draft.windowStart && !draft.windowEnd) || (draft.windowStart > 0 && draft.windowEnd > draft.windowStart))
  async function save(policy: ServicePolicy, token?: string) {
    const p = await client.call('serviceApply', { policy, requestId, token })
    edit(undefined)
    show(undefined)
    report('已保存 ' + p.name + ' · 修订 ' + p.revision)
    if (!policy.id) { search(clearSelection); setPeriod(clearHistory) }
    // A create-only operator may register a service but never enter a
    // detail view or issue a read for the new identifier.
    replaceQuery(q => {
      q.delete('register')
      q.delete('node')
      if (canRead) q.set('service', p.id)
    })
    await list.reload()
  }
  function submit() {
    if (!draft || !valid || plan) return
    void run(async () => {
      if (draft.id || draft.enabled) {
        const impact = await client.call('servicePreview', draft)
        if (impact.requiresConfirmation) {
          confirm({ policy: draft, impact })
          return
        }
      }
      await save(draft)
    })
  }
  function content() {
    if (!canRead) return <NextStep kind="readonly" message="当前账号没有查看服务目录的权限。登记服务和查看服务需要分别授权。" action={permissions} />
    if (list.error) return <NextStep kind="error" message={list.error} retry={refresh} />
    if (!list.data) return <LoadState state="loading" />
    if (!focused) return <Panel title="服务目录" extra={<div className={s.actions}>
      {list.data.items.length > 0 && <Checkbox checked={auto} onChange={e => setAuto(e.target.checked)}>每 15 秒刷新</Checkbox>}
      <Button icon={<ReloadOutlined />} aria-label="刷新" disabled={busy} onClick={refresh}>刷新</Button>
    </div>}>
      {list.data.items.length ? <Directory items={list.data.items} selection={selection} change={search} busy={busy}
        probe={v => load(v, true)} edit={parked.pending ? undefined : v => load(v, false, false, true)}
        logs={account.scoped.includes('logs.read')} /> : emptyState()}
    </Panel>
    if (!target) return emptyState()
    if (!current) return error ? <Button disabled={busy} onClick={refresh}>重新读取服务</Button> : <LoadState state="loading" />
    return <Panel title={current.policy.name}>
      <div className={s.stack}>
        <Status item={target} />
        <div className={s.actions}>
          <Button disabled={busy} onClick={() => load(current.policy)}>刷新观测</Button>
          {current.canProbe && <Button type="primary" disabled={busy} onClick={() => load(current.policy, true)}>立即探测</Button>}
          {current.canManage && !parked.pending && <Button disabled={busy} onClick={() => start(current.policy)}>编辑策略</Button>}
          {account.scoped.includes('logs.read') && <RelatedLogs kind="service" id={current.policy.id} label="查看服务日志" />}
        </div>
        <div>服务编号 <CopyableID value={current.policy.id} label="复制服务编号" /></div>
        <Health key={current.policy.id} detail={current} client={client} account={account} filter={period} change={setPeriod}
          busy={busy} probe={addressId => load({ id: current.policy.id, revision: current.policy.revision, addressId }, true)} />
      </div>
    </Panel>
  }
  return <div className={s.stack}>
    <PageHeader title="服务监控"
      actions={!draft && <div className={s.actions}>
        {focused && canRead && <Button disabled={busy} onClick={() => {
          if (returnPath === '/console/services') history.back()
          else { clear(); show(undefined); report(''); setPeriod(clearHistory); navigate('/console/services', true) }
        }}>显示全部服务</Button>}
        {!focused && account.permissions.includes('platform.modules') && <PageLink to="services" params={{ networks: '1' }} label="内网放行" />}
        {!focused && !parked.pending && canCreate && <Button aria-label="登记服务" icon={<PlusOutlined />} type="primary" disabled={busy} onClick={() => start(blank)}>登记服务</Button>}
      </div>} />
    {!draft && !focused && <Views />}
    {parked.prompt}
    {parked.panel}
    {error && <Alert showIcon type="error" title={error} />}
    {notice && <Alert showIcon type="success" title={notice} />}
    {draft ? <Panel title="服务探测策略">
      <div className={s.stack} inert={busy}>
        {parked.restored && <div role="status" className={s.note}>已恢复名称、负责人、周期和探测条件。请逐项核对地址后保存。</div>}
        <Policy client={client} account={account} value={draft} change={edit} restored={parked.restored} sources={list.data?.sources || ['http', 'https']} canProbe={detail?.canProbe ?? account.scoped.includes('services.probe')} />
        {parked.hint}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!valid} onClick={submit}>
            {draft.enabled ? (detail?.policy.enabled ? '更新定时探测' : '保存并启用定时探测') : detail?.policy.enabled ? '保存并关闭定时探测' : '保存手动策略'}
          </Button>
          {draft !== blank && parked.button}
          <Button onClick={() => start(undefined)}>取消</Button>
        </div>
      </div>
    </Panel> : content()}
    {plan && review && <Sensitive client={client} title="确认服务策略"
      danger={review.enabled ? '后台将按当前成员的授权定时访问以下目标，首次探测从下一次调度开始。' :
        before?.enabled ? '保存后仅能手动探测，已有定时任务将失效。' : '保存会影响已有告警事件，仍须手动发起探测。'}
      acknowledge={() => client.call('serviceReview', { policy: plan.policy, requestId })}
      unchanged={async () => JSON.stringify(await client.call('servicePreview', plan.policy)) === JSON.stringify(plan.impact)}
      submit={token => save(plan.policy, token)} close={() => confirm(undefined)}>
      <div className={s.stack}>
        <div>{review.name} · 负责人 {review.owner} · 连续 {review.failures} 次异常</div>
        {before && <div>原策略　{before.name} · 修订 {before.revision} · {before.enabled ? '每 ' + before.intervalSeconds + ' 秒探测' : '手动探测'}</div>}
        {review.enabled && <div>定时探测人　{account.member.displayName}（{account.member.handle}） · 周期 {review.intervalSeconds} 秒</div>}
        {before?.addresses.filter(a => !review.addresses.some(v => v.id === a.id)).map(a =>
          <div className={s.note} key={a.id}>移除地址　{a.label}<div className={s.code}>{a.target}</div></div>)}
        {review.addresses.map(a => <div className={s.note} key={a.label + a.target}>
          <strong>{a.label} · {a.source.toUpperCase()}</strong><div className={s.code}>{a.target}</div>
          超时 {a.timeoutMs} ms · 耗时阈值 {a.latencyMs} ms{a.expectedStatus > 0 && ' · 期望 ' + a.expectedStatus}
          {a.warnDays > 0 && ' · 证书提前 ' + a.warnDays + ' 天预警'}
          {a.sourceRevision > 0 && ' · 来源修订 ' + a.sourceRevision}
        </div>)}
        {review.windowStart > 0 && <div>静默　{date(review.windowStart)} 至 {date(review.windowEnd)}</div>}
        {plan.impact.incidents.map(({ current, next, notify, windowChanged }) => <div className={s.note} key={current.id}>
          <strong>{before?.addresses.find(a => a.id === current.target)?.label} · {label(current.state)} → {label(next)}</strong>
          <div>告警 <CopyableID value={current.id} label="复制告警编号" /> · 连续 {current.count} 次异常</div>
          {windowChanged && <div>维护窗口变化会影响此事件的静默时段。</div>}
          {notify && <div>可能向有权订阅该服务的成员投递通知。</div>}
        </div>)}
      </div>
    </Sensitive>}
  </div>
}
