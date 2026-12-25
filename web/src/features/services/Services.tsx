import { useEffect, useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { ServiceDetail, ServicePolicy, ServiceRef } from '../../api/generated'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useNavigation } from '../../patterns/Navigation'
import { parkedForm } from '../../patterns/parked'
import { policyChanges, policyDraft } from './policyDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Health, { date } from './Health'
import { Policy, createPolicy } from './Policy'
import s from '../../patterns/Fields.module.css'

const usePolicyDraft = parkedForm(policyDraft, '不暂存目标、口令或审批信息。未改动的目标按权限重新读取，新增和改过的目标需要重新填写。',
  async (me, saved, client) => {
    if (!saved.id) return me.permissions.includes('services.create')
    if (!me.scoped.includes('services.read') || !me.scoped.includes('services.manage')) return false
    // Recheck the exact object without fetching targets or starting probes.
    const { objects } = await client.call('capabilities', undefined)
    return objects.some(v => v.module === 'services' && v.id === saved.id &&
      v.actions.includes('services.read') && v.actions.includes('services.manage'))
  })

export default function Services({ account, client }: Context) {
  const canRead = account.scoped.includes('services.read')
  const list = useRead(client, 'serviceList', canRead)
  const { run, busy, error, clear } = useAction()
  const [filter, search] = useState('')
  const [detail, show] = useState<ServiceDetail>()
  const [draft, edit] = useState<ServicePolicy>()
  const [review, confirm] = useState<ServicePolicy>()
  const [notice, report] = useState('')
  const { params } = useNavigation()
  const [selected, select] = useState(params.get('service'))
  useEffect(() => {
    if (selected && canRead) load({ id: selected, revision: 0 })
  }, [selected, canRead])
  const parked = usePolicyDraft({ account, client, draft, locked: busy || !!review,
    close: () => start(undefined),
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
  const items = list.data?.items.filter(v => (v.owner + ' ' + v.name).toLowerCase().includes(filter.trim().toLowerCase()))
  function load(v: ServiceRef, probe = false) {
    void run(async () => {
      report('')
      show(await client.call(probe ? 'serviceProbe' : 'serviceDetail', { id: v.id, revision: v.revision }))
      if (probe) await list.reload()
    })
  }
  function start(p?: ServicePolicy) {
    clear()
    report('')
    if (!p?.id) show(undefined)
    edit(p)
  }
  const valid = draft && draft.name.trim() && draft.owner.trim() && draft.addresses.length > 0 &&
    draft.addresses.every(a => a.label.trim() && a.target.trim() && a.latencyMs <= a.timeoutMs) &&
    ((!draft.windowStart && !draft.windowEnd) || (draft.windowStart > 0 && draft.windowEnd > draft.windowStart))
  return <div className={s.stack}>
    <PageHeader title="服务监控" description="逐个地址核对健康条件、证书和响应耗时。维护期间保留观测记录。"
      actions={!draft && !parked.pending && account.permissions.includes('services.create') && <Button type="primary" onClick={() => start(createPolicy())}>登记服务</Button>} />
    {parked.prompt}
    {parked.panel}
    {(error || list.error) && <Alert showIcon type="error" title={error || list.error} />}
    {notice && <Alert showIcon type="success" title={notice} />}
    {draft ? <Panel title="服务探测策略">
      <div className={s.stack}>
        {parked.restored && <div role="status" className={s.note}>已恢复名称、负责人、周期和探测条件。请逐项核对地址后重新预览。</div>}
        <Policy value={draft} change={edit} restored={parked.restored} sources={list.data?.sources || ['http', 'https']} canProbe={detail?.canProbe ?? account.scoped.includes('services.probe')} />
        {parked.hint}
        <div className={s.actions}>
          <Button type="primary" disabled={!valid} onClick={() => confirm(draft)}>预览策略</Button>
          {parked.button}
          <Button onClick={() => start(undefined)}>取消</Button>
        </div>
      </div>
    </Panel> : canRead && <div className={s.columns}>
      <Panel title="服务目录" extra={<Button disabled={busy} onClick={() => { show(undefined); void list.reload() }}>刷新</Button>}>
        {selected ? <Button onClick={() => select(null)}>显示全部服务</Button> :
          <Input allowClear aria-label="筛选服务" placeholder="名称或负责人" value={filter} onChange={e => search(e.target.value)} />}
        {items ? !items.length ? <LoadState state="empty" /> : items.filter(v => !selected || selected === v.id).map(v => <div className={s.row} key={v.id}>
          <div className={s.grow}>
            <strong>{v.name}</strong> · {v.owner}
            <div>{v.addresses} 个地址 · {v.enabled ? '定时' : '手动'} {v.alerts > 0 && <Tag color="orange">{v.alerts} 条告警</Tag>}</div>
            <div className={s.muted}>{date(v.lastAt)}</div>
          </div>
          <Button disabled={busy} onClick={() => load(v)}>服务详情</Button>
        </div>) : !list.error && <LoadState state="loading" />}
      </Panel>
      {detail && <Panel title={detail.policy.name}>
        <div className={s.stack}>
          <div className={s.actions}>
            <Button disabled={busy} onClick={() => load(detail.policy)}>刷新观测</Button>
            {detail.canProbe && <Button type="primary" disabled={busy} onClick={() => load(detail.policy, true)}>立即探测</Button>}
            {detail.canManage && !parked.pending && <Button disabled={busy} onClick={() => start(detail.policy)}>编辑策略</Button>}
          </div>
          <div className={s.code}>服务 ID　{detail.policy.id}</div>
          <Health detail={detail} />
        </div>
      </Panel>}
    </div>}
    {review && <Sensitive client={client} title="复核服务策略"
      danger={review.enabled ? '后台将按当前成员的授权定时访问以下目标。' : '保存后仅手动访问目标，已有定时任务将失效。'}
      verify={proof => client.call('serviceReview', { proof, policy: review })}
      submit={async token => {
        const p = await client.call('serviceApply', { token, policy: review })
        edit(undefined)
        show(undefined)
        report('已保存 ' + p.name + ' · 修订 ' + p.revision)
        await list.reload()
        if (canRead) load(p)
      }} close={() => confirm(undefined)}>
      <div className={s.stack}>
        <div>{review.name} · {review.owner} · 周期 {review.intervalSeconds} 秒 · 连续 {review.failures} 次异常</div>
        {review.addresses.map(a => <div className={s.note} key={a.label + a.target}>
          <strong>{a.label} · {a.source.toUpperCase()}</strong><div className={s.code}>{a.target}</div>
          超时 {a.timeoutMs} ms · 耗时阈值 {a.latencyMs} ms{a.expectedStatus > 0 && ' · 期望 ' + a.expectedStatus}
          {a.warnDays > 0 && ' · 证书提前 ' + a.warnDays + ' 天预警'}
        </div>)}
        {review.windowStart > 0 && <div>静默　{date(review.windowStart)} 至 {date(review.windowEnd)}</div>}
      </div>
    </Sensitive>}
  </div>
}
