import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { reason } from '../../api/client'
import type { Capabilities } from '../../api/generated'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition, type Filters } from '../../patterns/visits'
import { memberName } from '../account/member'
import { Decisions } from './Capabilities'
import { type Directory, ErrorPanel, useDirectory } from './shared'
import { parameter, targetFor, TargetFilter } from './accessObjects'
import s from './access.module.css'

type Selection = NonNullable<Filters['effective']>
type Result = { basis: Directory; rows?: Capabilities[]; error?: string }

// Device bookmarks used "node" before the shared resource filter. Reject
// ambiguous bookmarks instead of falling back to a member-wide query.
function fromQuery(params: URLSearchParams, fallback: string): Selection {
  const member = parameter(params, 'member') || fallback
  const module = parameter(params, 'module')
  if (!params.has('node')) return { member, module, target: parameter(params, 'target') }
  const legacy = !params.has('target') && (module === 'identity' || module === 'telemetry')
  return { member, module, target: legacy ? parameter(params, 'node') : '\0' }
}

export default function Effective(props: Context) {
  const { data, error, reload } = useDirectory(props, 'effective')
  const { params, memory, replaceQuery } = useNavigation()
  const directory = props.account.permissions.includes('iam.members')
  const self = props.account.member.id
  const [selection, select] = useState<Selection>(() => memory.filters?.effective ?? fromQuery(params, directory ? '' : self))
  const [snapshot, show] = useState<Result>()
  const ticket = useRef(0)
  const ready = data?.state === 'ready'
  const current = ready && snapshot?.basis === data ? snapshot : undefined
  const busy = !!current && !current.rows && !current.error
  useListPosition(memory, ready, { keyword: '', effective: selection })
  useEffect(() => {
    // A replacement directory invalidates old results and pending requests,
    // including a module update at an unchanged IAM revision.
    return () => { ticket.current++ }
  }, [data])
  useEffect(() => {
    if (!current?.rows) return
    let next = Infinity
    for (const row of current.rows) for (const object of row.objects) {
      for (const source of object.sources) if (source.endsAt) next = Math.min(next, source.endsAt)
    }
    if (!Number.isFinite(next)) return
    const timer = window.setTimeout(reload, Math.min(2_147_483_647, Math.max(0, next - Date.now())))
    return () => window.clearTimeout(timer)
  }, [current, reload])
  if (!data || !ready) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />

  const members = directory ? data.members.filter(m => m.enabled) : [props.account.member]
  const member = selection.member || (directory ? '' : self)
  const target = targetFor(data.targets, selection)
  const missing = !!(selection.module || selection.target) && !target
  const unavailable = !!member && !members.some(m => m.id === member)
  const blocked = unavailable || missing || busy || !member && !target
  function update(changes: Partial<Selection>) {
    ticket.current++
    show(undefined)
    select({ ...selection, ...changes })
    replaceQuery(q => {
      for (const key of Object.keys(changes)) q.delete(key)
      if ('target' in changes) q.delete('node')
    })
  }
  async function preview() {
    if (!data || blocked) return
    const request = ++ticket.current
    show({ basis: data })
    try {
      const rows = await props.client.call('effectivePermissions', { memberId: member,
        target: target && { module: target.module, id: target.id } })
      if (request === ticket.current) show({ basis: data, rows })
    } catch (err) {
      if (request === ticket.current) show({ basis: data, error: reason(err) })
    }
  }

  return <div className={s.stack}>
    <PageHeader title="权限试算" description={directory ? '按成员查可用资源，按资源查授权成员。试算不会发起操作。' :
      '仅试算本人在当前空间的权限。试算不会发起操作。'} />
    <Panel title="查询条件">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.label}>成员
            <Select allowClear={directory} disabled={busy || !directory} aria-label="查询成员"
              placeholder={directory ? '全部成员' : '仅本人'} showSearch={{ optionFilterProp: 'label' }}
              value={unavailable ? undefined : member || undefined} onChange={v => update({ member: v ?? '' })} options={members
                .map(m => ({ value: m.id, label: memberName(m) }))} />
          </label>
          <TargetFilter label="查询资源" value={target} disabled={busy} targets={data.targets} select={update} />
        </div>
        {missing && <Alert type="warning" title="原资源不可用，请重新选择"
          action={<Button onClick={() => update({ module: '', target: '' })}>清除资源</Button>} />}
        {unavailable && <Alert type="warning" title="该成员不可用，请重新选择"
          action={<Button onClick={() => update({ member: self })}>选择本人</Button>} />}
        <div><Button type="primary" loading={busy} icon={<SearchOutlined aria-hidden="true" />}
          disabled={blocked} onClick={() => void preview()}>试算权限</Button></div>
      </div>
    </Panel>
    {current?.error && <Alert showIcon type="error" title={current.error} />}
    {current?.rows && !current.rows.length && <Alert type="info" showIcon title="没有成员获准操作该资源" />}
    {current?.rows?.map(r => {
      const owner = members.find(m => m.id === r.memberId)
      if (!owner) return null
      return <Panel title={memberName(owner)} key={r.memberId} extra={<PageLink to="grants"
        params={target ? { member: r.memberId, module: target.module, target: target.id } : { member: r.memberId }}
        label="查看授权记录" />}><Decisions data={data} result={r} /></Panel>
    })}
  </div>
}
