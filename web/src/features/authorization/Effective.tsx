import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { reason } from '../../api/client'
import type { Capabilities, PermissionTarget } from '../../api/generated'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { businessWords } from '../../patterns/businessWords'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { describe } from '../account/moduleGuide'
import { useNavigation } from '../../patterns/Navigation'
import { memberName } from '../account/member'
import { Decisions } from './Capabilities'
import { ErrorPanel, objectScope, scopeName, useDirectory } from './shared'
import s from './access.module.css'

const key = (t: PermissionTarget) => JSON.stringify([t.module, t.id])
function option(t: PermissionTarget) {
  const label = t.name ? t.name + ' · ' + describe(t.module).title + ' · ' + t.module + ' · ' + objectScope(t) :
    t.module + ' · ' + objectScope(t)
  return { value: key(t), label, words: [label, ...nameTerms(t.name), t.id, scopeName(t.scope), describe(t.module).title, ...businessWords(t.module)] }
}

export default function Effective(props: Context) {
  const { data, error, reload } = useDirectory(props)
  const { params } = useNavigation()
  const [member, select] = useState<string | undefined>(params.get('member') || undefined)
  const [object, pick] = useState<string | undefined>(() => {
    if (!params.has('node')) return undefined
    const module = params.get('module')
    const node = params.get('node')
    return params.getAll('node').length === 1 && params.getAll('module').length === 1 &&
      node && (module === 'identity' || module === 'telemetry') ? JSON.stringify([module, node]) : ''
  })
  const [snapshot, show] = useState<{ access: number; rows: Capabilities[] }>()
  const rows = !error && snapshot?.access === props.accessCheck ? snapshot.rows : undefined
  const [busy, pending] = useState(false)
  const [problem, fail] = useState('')
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const members = data.members.filter(m => m.enabled)
  const target = data.targets.find(t => key(t) === object)
  const missing = object !== undefined && !target
  const unavailable = !!member && !members.some(m => m.id === member)
  async function preview() {
    if (!data || busy || unavailable || missing) return
    pending(true)
    show(undefined)
    fail('')
    try {
      const result = await props.client.call('effectivePermissions', { memberId: member ?? '',
        target: target && { module: target.module, id: target.id } })
      show({ access: props.accessCheck, rows: result })
    } catch (err) { fail(reason(err)) } finally { pending(false) }
  }

  return <div className={s.stack}>
    <PageHeader title="权限试算" description="按成员查可用资源，按资源查授权成员。试算不会发起操作。" />
    <Panel title="查询条件">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.label}>成员
            <Select allowClear disabled={busy} aria-label="查询成员" placeholder="全部成员" showSearch={{ optionFilterProp: 'label' }}
              value={unavailable ? undefined : member} onChange={v => { select(v); show(undefined) }} options={members
                .map(m => ({ value: m.id, label: memberName(m) }))} />
          </label>
          <label className={s.label}>资源
            <Select allowClear disabled={busy} aria-label="查询资源" placeholder="设备名、模块或完整范围" showSearch={{ filterOption: (q, v) => matchesSearch(q, ...(v?.words ?? [])) }}
              value={missing ? undefined : object} onChange={v => { pick(v); show(undefined) }}
              options={data.targets.map(option)} />
          </label>
        </div>
        {missing && <Alert type="warning" title="原资源不可用，请重新选择" />}
        {unavailable && <Alert type="warning" title="该成员不可用，请重新选择" />}
        <div><Button type="primary" loading={busy} icon={<SearchOutlined aria-hidden="true" />}
          disabled={unavailable || missing || !member && object === undefined} onClick={() => void preview()}>试算权限</Button></div>
      </div>
    </Panel>
    {problem && <Alert showIcon type="error" title={problem} />}
    {rows && !rows.length && <Alert type="info" showIcon title="没有成员获准操作该资源" />}
    {rows?.map(r => {
      const owner = data.members.find(m => m.id === r.memberId)
      return <Panel title={owner ? memberName(owner) : r.memberId} key={r.memberId}><Decisions data={data} result={r} /></Panel>
    })}
  </div>
}
