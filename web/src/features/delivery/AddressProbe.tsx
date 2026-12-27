import { useState } from 'react'
import { Alert, Button, Input, InputNumber, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { Project, ProjectService, ServiceAddress, ServiceDetail, ServiceImpact, ServicePolicy } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import Sensitive from '../../patterns/Sensitive'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { PageLink } from '../../patterns/Navigation'
import { shortID } from '../../patterns/identifier'
import { date, label } from '../services/Health'
import { createPolicy, validAddress } from '../services/Policy'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; project: Project; service: ProjectService; canCreate: boolean; close: () => void }
type Linked = { detail: ServiceDetail; address: ServiceAddress }
type Draft = { policy: ServicePolicy; impact: ServiceImpact }

function Recent({ detail, address }: Linked) {
  const samples = detail.history.filter(o => o.target === address.id)
  const latest = samples[0]
  const lastGood = samples.find(o => o.quality === 'good' && !o.cause)
  const changes = samples.filter((o, i) => {
    const previous = samples[i + 1]
    return !previous || previous.status !== o.status || previous.cause !== o.cause || previous.quality !== o.quality
  }).slice(0, 6)
  if (!latest) return <div className={s.muted}>暂无探测记录。</div>
  const incident = detail.incidents.find(i => i.target === address.id && !i.closedAt)
  return <div className={s.stack}>
    <div className={s.actions}>
      <Tag color={latest.cause || latest.quality !== 'good' ? 'orange' : 'green'}>
        {latest.cause ? label(latest.cause) : latest.quality === 'good' ? '健康' : '状态未知'}
      </Tag>
      {latest.status > 0 && <span>HTTP {latest.status}</span>}
      <span>{latest.value} {latest.unit} · {label(latest.stage)} · {date(latest.at)}</span>
    </div>
    <div className={s.muted}>最近成功　{date(lastGood?.at ?? 0)}
      {latest.expiresAt > 0 && <div>证书到期　{date(latest.expiresAt)}</div>}
    </div>
    {incident && <div>告警　{label(incident.state)} · 连续 {incident.count} 次异常</div>}
    {latest.cause === 'blocked' && <Alert type="warning" showIcon title="当前地址未通过服务监控的网络访问检查"
      description="请联系管理员核对内网放行范围。修改项目地址不会放开网络权限。" />}
    <details>
      <summary>近期变化</summary>
      {changes.map(o => <div key={o.id} className={s.wrap}>{date(o.at)} · {o.status ? 'HTTP ' + o.status + ' · ' : ''}
        {label(o.cause || o.quality)} · {o.value} {o.unit}</div>)}
    </details>
  </div>
}

function ProbePolicy({ client, project, service, item, linked, canCreate, close, reload }: Props & {
  item: NonNullable<ProjectService['addresses']>[number]
  linked?: Linked
  reload: () => void
}) {
  const { busy, run, error } = useAction()
  const [requestId] = useState(newRequestId)
  const [name, rename] = useState((service.name + ' · ' + item.name).slice(0, 80))
  const [owner, assign] = useState(project.name)
  const [seconds, interval] = useState(linked?.detail.policy.intervalSeconds ?? 60)
  const [review, set] = useState<Draft>()
  const [notice, report] = useState('')
  const source = item.url.startsWith('https://') ? 'https' : 'http'
  const defaults = createPolicy()
  const address: ServiceAddress = { ...defaults.addresses[0]!, label: item.name, target: item.url, source, warnDays: source === 'https' ? 14 : 0 }
  const current = linked?.detail.policy
  async function save(policy: ServicePolicy, token?: string) {
    await client.call('serviceApply', { policy, token, requestId: policy.id ? undefined : requestId })
    reload()
  }
  function schedule(enabled: boolean) {
    if (!current || current.addresses.length !== 1) return
    const policy = { ...current, enabled, intervalSeconds: enabled ? seconds : current.intervalSeconds }
    void run(async () => {
      const impact = await client.call('servicePreview', policy)
      if (impact.requiresConfirmation) set({ policy, impact })
      else await save(policy)
    })
  }
  function register() {
    const policy: ServicePolicy = { ...defaults, name: name.trim(), owner: owner.trim(), addresses: [address] }
    void run(async () => {
      const saved = await client.call('serviceApply', { policy, requestId })
      report('已登记服务监控。')
      const list = await client.call('serviceList', undefined)
      const row = list.items.find(v => v.id === saved.id && v.revision === saved.revision)
      const target = row?.locations.find(a => a.source === source && a.target === item.url)
      if (row?.canProbe && target) {
        await client.call('serviceProbe', { id: row.id, revision: row.revision, addressId: target.id })
      } else if (!row) {
        report('已登记服务监控。查看或探测此服务需要单独授权。')
        return
      }
      reload()
    })
  }
  return <div className={s.stack}>
    {error && <Alert type="error" showIcon title={error} action={<Button onClick={reload}>刷新监控</Button>} />}
    {notice && <Alert type="info" title={notice} />}
    {!linked && !notice && (canCreate && validAddress(address, [address]) && item.url.length <= 1024 ? <>
      <div className={s.note}>将为此地址登记独立的手动监控，具备探测权限时立即检查。名称、负责人和地址对该监控的读取者可见。</div>
      <div className={s.fields}>
        <label className={s.field}>监控名称<Input aria-label="监控名称" value={name} maxLength={80} onChange={e => rename(e.target.value)} /></label>
        <label className={s.field}>负责人<Input aria-label="负责人" value={owner} maxLength={80} onChange={e => assign(e.target.value)} /></label>
      </div>
      <div className={s.muted}>期望 HTTP 200 · 超时 3 秒 · 连续 2 次失败告警，其他参数可在服务监控中调整。</div>
      <div><Button type="primary" loading={busy} disabled={!owner.trim() || !name.trim()} onClick={register}>登记并探测</Button></div>
    </> : <div className={s.note}>{canCreate ? '仅支持不带账号、查询参数和片段的 HTTP 或 HTTPS 地址。' :
      '当前没有可用的监控。请联系有登记服务权限的管理员接入该地址。'}</div>)}
    {linked && current && <>
      <div className={s.actions}>
        <Tag>{current.enabled ? '每 ' + current.intervalSeconds + ' 秒' : '手动探测'}</Tag>
        <span>期望 HTTP {linked.address.expectedStatus} · 超时 {linked.address.timeoutMs} ms</span>
        <PageLink to="services" label="查看监控与告警" params={{ service: current.id }} newTab />
      </div>
      <Recent {...linked} />
      <div className={s.actions}>
        {linked.detail.canProbe && <Button type="primary" loading={busy} onClick={() => void run(async () => {
          await client.call('serviceProbe', { id: current.id, revision: current.revision, addressId: linked.address.id })
          reload()
        })}>立即探测</Button>}
        <Button disabled={busy} onClick={reload}>刷新记录</Button>
      </div>
      {linked.detail.canManage && (current.addresses.length > 1 ?
        <div className={s.muted}>该监控包含多个地址，周期设置会影响所有地址，请前往服务监控调整。</div> :
        <div className={s.actions}>
          {linked.detail.canProbe && <>
            <label>间隔（秒） <InputNumber aria-label="探测间隔" value={seconds} min={10} max={86400} precision={0} onChange={n => interval(n ?? 0)} /></label>
            <Button disabled={busy || seconds < 10 || seconds > 86400 || current.enabled && current.intervalSeconds === seconds}
              onClick={() => schedule(true)}>{current.enabled ? '调整周期' : '启用周期探测'}</Button>
          </>}
          {current.enabled && <Button disabled={busy} onClick={() => schedule(false)}>暂停周期探测</Button>}
        </div>)}
    </>}
    {review && <Sensitive client={client} title="确认探测设置" close={() => set(undefined)}
      danger={review.policy.enabled ? '将以当前账号定时探测该地址，异常时可能触发通知。' : '将停止定时探测，保留历史记录。'}
      acknowledge={() => client.call('serviceReview', { policy: review.policy })}
      unchanged={async () => JSON.stringify(await client.call('servicePreview', review.policy)) === JSON.stringify(review.impact)}
      submit={token => save(review.policy, token)}>
      <strong>{review.policy.name}</strong>
      <div className={s.code}>{item.url}</div>
      <div>{review.policy.enabled ? '每 ' + review.policy.intervalSeconds + ' 秒' : '改为手动探测'} · {review.policy.failures} 次异常后告警</div>
      {review.impact.incidents.map(i => <div key={i.current.id}>{label(i.current.state)} → {label(i.next)}{i.notify && ' · 可能发送通知'}</div>)}
    </Sensitive>}
    <div><Button disabled={busy} onClick={close}>完成</Button></div>
  </div>
}

export default function AddressProbe(props: Props) {
  const { client, service, close } = props
  const [index, select] = useState(0)
  const [monitor, choose] = useState('')
  const [epoch, bump] = useState(0)
  const item = service.addresses?.[index]
  const list = useRead(client, 'serviceList', !!item, String(epoch))
  const matches = list.data?.items.flatMap(row => row.locations.filter(a =>
    (a.source === 'http' || a.source === 'https') && a.target === item?.url).map(a => ({ row, address: a }))) ?? []
  const selected = matches.find(v => v.row.id === monitor) ?? matches[0]
  const detail = useQuery(client, 'serviceDetail', { id: selected?.row.id ?? '', revision: selected?.row.revision ?? 0 }, !!selected, String(epoch))
  const address = detail.data?.policy.addresses.find(a => a.id === selected?.address.id && a.target === item?.url)
  const reload = () => bump(n => n + 1)
  const linked = detail.data && address && detail.data.policy.revision === selected?.row.revision ? { detail: detail.data, address } : undefined
  return <Modal open width={680} title={service.name + ' · 地址探测'} footer={null} onCancel={close}>
    <div className={s.stack}>
      <label className={s.field}>访问地址<Select aria-label="访问地址" value={index}
        options={service.addresses?.map((a, i) => ({ value: i, label: a.name + ' · ' + a.url }))}
        onChange={i => { select(i); choose('') }} /></label>
      {item && <div className={s.code}>{item.url}</div>}
      <div className={s.muted}>从控制台所在主机探测，沿用服务监控的网络放行规则。项目地址变更不会修改已登记的监控。</div>
      {matches.length > 1 && <label className={s.field}>监控策略<Select aria-label="监控策略" value={selected?.row.id}
        options={matches.map(({ row }) => ({ value: row.id, label: row.name + ' · ' + shortID(row.id) }))} onChange={choose} /></label>}
      {list.error || detail.error ? <LoadState state="error" retry={reload} /> :
        !list.data || selected && !detail.data ? <LoadState state="loading" /> :
        selected && !linked ? <Alert type="warning" title="监控地址或策略已变更" action={<Button onClick={reload}>重新读取</Button>} /> :
        item && <ProbePolicy key={[item.url, selected?.row.id, epoch].join('/')} {...props} item={item} linked={linked} reload={reload} />}
    </div>
  </Modal>
}
