import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Modal, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, SSHMaintenanceEntry, SSHMaintenanceImpact } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import MaintenanceDelivery from './MaintenanceDelivery'
import s from '../../patterns/Fields.module.css'

export type MaintenanceRow = SSHMaintenanceEntry & { id: string; name: string }
const time = (n?: number) => n ? new Date(n).toLocaleString() : '未知'
const fieldTime = (t: number) => new Date(t - new Date(t).getTimezoneOffset() * 60000).toISOString().slice(0, 16)
const healthNames: Record<string, string> = { healthy: '正常', offline: '不可达', unhealthy: '异常', unavailable: '不可用' }

function MaintenanceEvidence({ impact, rows }: { impact: SSHMaintenanceImpact; rows: MaintenanceRow[] }) {
  const { links } = useNavigation()
  const active = impact.tasks?.filter(v => v.status !== 'scheduled') ?? []
  const plans = impact.tasks?.filter(v => v.status === 'scheduled') ?? []
  const conflicts = plans.filter(v => v.windowAt)
  const services = [...new Map(impact.items.map(v => [v.target.id, v])).values()]
  return <>
    {!!services.length && <div>
      <strong>其他可见探测位置</strong>
      <div className={s.muted}>已排除本次维护的 SSH 目标。停用定时探测或样本超过 90 秒时显示未知。网址可能与维护服务器位于同一主机，探测正常也不能保证服务可用。</div>
      {services.map(v => <div key={v.target.id}>
        <strong>{v.name}</strong>
        {!v.alternatives?.length ? <span className={s.muted}> · 未找到其他可见位置</span> :
          v.alternatives.map((a, i) => <div className={s.row} key={i}>
            <span className={s.grow}>{a.label} · {a.source.toUpperCase()}
              <span className={s.muted}> · {a.checkedAt ? time(a.checkedAt) : '暂无样本'}</span>
            </span>
            <Tag color={a.health === 'healthy' ? 'green' : a.health === 'unknown' ? 'default' : 'orange'}>
              {healthNames[a.health] ?? '未知'}
            </Tag>
          </div>)}
      </div>)}
    </div>}
    {!!impact.delivery?.length && <MaintenanceDelivery items={impact.delivery} rows={rows} />}
    {impact.opsChecked && <>
      {(!!conflicts.length || !!active.length) && <Alert type="warning"
        title={'当前有 ' + new Set(active.map(v => v.id)).size + ' 个任务涉及所选目标，维护窗口内有 ' + conflicts.length + ' 个计划到期。'} />}
      <details open={!!conflicts.length || !!active.length}>
        <summary>关联运维任务与计划</summary>
        <div className={s.muted}>仅核对本人可见且接入版本一致的任务。正在运行的任务可能在维护前结束，定时计划仅列出窗口内首次执行时间。</div>
        {[...active, ...conflicts, ...plans.filter(v => !v.windowAt)].map(v => <div key={v.id + v.status} className={s.row}>
          <div className={s.grow}>{v.name} · {v.servers.map(id => rows.find(row => row.id === id)?.name).join('、')}
            <div className={v.windowAt || v.status !== 'scheduled' ? s.problem : s.muted}>
              {v.status === 'scheduled' ? (v.windowAt ? '窗口内首次执行 ' : '下次执行 ') + time(v.windowAt ?? v.at)
                : (v.status === 'inflight' ? '执行中' : '等待执行') + ' · 任务开始于 ' + time(v.at)}
            </div>
          </div>
          {links.some(link => link.id === 'ops') && <PageLink to="ops" newTab
            params={v.status === 'scheduled' ? { plan: v.id } : { run: v.id }} label={v.status === 'scheduled' ? '查看方案' : '查看任务'} />}
        </div>)}
        {!active.length && !plans.length && <span className={s.muted}>未找到关联任务或计划。</span>}
      </details>
    </>}
  </>
}

export default function MaintenanceEditor({ client, rows, group, close, refresh }: {
  client: Client; rows: MaintenanceRow[]; group?: NodeGroup; close: () => void; refresh: () => void
}) {
  const { run, error, busy } = useAction()
  const [from, start] = useState(() => fieldTime(Date.now()))
  const [to, end] = useState(() => fieldTime(Date.now() + 3600000))
  const [description, explain] = useState('')
  const [services, pick] = useState<string[]>([])
  const [confirmed, confirmOverlap] = useState('')
  const startsAt = new Date(from).getTime(), endsAt = new Date(to).getTime()
  const now = Date.now()
  const validWindow = startsAt > 0 && endsAt > startsAt && endsAt > now
  const targets = rows.map(({ target, revision }) => ({ target, revision }))
  const request = { action: 'maintenance', targets, startsAt, endsAt, groupId: group?.id, groupRevision: group?.revision }
  const impact = useQuery(client, 'sshMaintenanceImpact', request, validWindow)
  const available = impact.data?.items ?? []
  const selected = available.filter(v => v.canManage && services.includes(JSON.stringify(v.target)))
  const overlaps = rows.flatMap(r => r.windows.filter(w => !w.endedAt && w.endsAt > now && w.startsAt < endsAt && w.endsAt > startsAt)
    .map(w => ({ name: r.name, id: r.id, w })))
  const token = JSON.stringify(request)
  const invalid = !validWindow || !description.trim() || !impact.data && !impact.error || services.length !== selected.length ||
    !!overlaps.length && confirmed !== token || rows.some(r => !r.canManage || r.windows.filter(w => !w.endedAt && w.endsAt > now).length >= 12)
  return <Modal open title="安排维护窗口" onCancel={close} cancelText="取消" okText="确认" confirmLoading={busy}
    okButtonProps={{ disabled: invalid }} onOk={() => void run(async () => {
      await client.call('sshInspection', { ...request, reason: description.trim(), allowOverlap: !!overlaps.length && confirmed === token,
        targets: targets.map(t => ({ ...t, services: selected.filter(v => v.serverId === t.target.nodeId).map(v => v.target) })),
      })
      close()
      refresh()
    })}>
    <div className={s.stack}>
      <div>{group && group.name + ' · '}涉及 {rows.length} 台服务器 · {rows.map(r => r.name).join('、')}</div>
      {!!overlaps.length && validWindow && <Alert type="warning" title="维护时间重叠" description={<>
        {overlaps.map(({ id, name, w }) => <div key={id + w.id}>{name} · {time(w.startsAt)} 至 {time(w.endsAt)} · {w.reason}</div>)}
        <Checkbox checked={confirmed === token} onChange={e => confirmOverlap(e.target.checked ? token : '')}>
          我已核对重叠时间，同一目标的最后一个有效窗口结束后再恢复告警
        </Checkbox>
      </>} />}
      {rows.some(r => r.windows.filter(w => !w.endedAt && w.endsAt > now).length >= 12) &&
        <Alert type="warning" title="每台服务器最多安排 12 个未结束的窗口，请先取消不再需要的计划。" />}
      <label>开始时间<Input type="datetime-local" value={from} onChange={e => start(e.target.value)} /></label>
      <label>结束时间<Input type="datetime-local" value={to} onChange={e => end(e.target.value)} /></label>
      <label>维护原因<Input value={description} onChange={e => explain(e.target.value)} maxLength={160} /></label>
      <Alert type="info" title="暂停所选服务器的资源告警及恢复判定。采集、服务探测和运维任务照常运行。" />
      {impact.data && <MaintenanceEvidence impact={impact.data} rows={rows} />}
      {validWindow && <Button size="small" disabled={!impact.data && !impact.error} onClick={impact.reload}>重新核对维护影响</Button>}
      <div><strong>同时静默关联服务通知 · 已选 {selected.length}</strong>
        <div className={s.muted}>仅限当前 SSH 接入关联的指定探测地址。服务、接入或授权变化后不再沿用。</div>
        {impact.error ? <span className={s.problem}>{impact.error} 无法核对关联服务和作业。确认后仅维护服务器资源。</span> :
          !validWindow ? null : !impact.data ? '正在核对维护影响…' : !available.length ? '未找到可见的 SSH 探测地址。' :
            available.map(v => {
              const key = JSON.stringify(v.target)
              return <div className={s.row} key={key}>
                <Checkbox disabled={!v.canManage} checked={services.includes(key)}
                  onChange={e => pick(e.target.checked ? [...services, key] : services.filter(k => k !== key))}>
                  {v.name} · {v.address} · {rows.find(r => r.id === v.serverId)?.name}{!v.canManage && '（只读）'}
                </Checkbox>
              </div>
            })}
      </div>
      {validWindow && (impact.data || impact.error) && services.length !== selected.length &&
        <Button onClick={() => pick([])}>已选地址发生变化，清空并重新选择</Button>}
      {(!validWindow || !description.trim()) && <span className={s.problem}>请填写原因，结束时间需晚于当前时间及开始时间。</span>}
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
}
