import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { reason } from '../../api/client'
import type { Capabilities } from '../../api/generated'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { Decisions } from './Capabilities'
import { ErrorPanel, scopeName, useDirectory, who } from './shared'
import s from './access.module.css'

export default function Effective(props: Context) {
  const { data, error, reload } = useDirectory(props)
  const [member, select] = useState<string>()
  const [object, pick] = useState<number>()
  const [rows, show] = useState<Capabilities[]>()
  const [busy, pending] = useState(false)
  const [problem, fail] = useState('')
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  async function preview() {
    if (!data || busy) return
    const target = object === undefined ? undefined : data.targets[object]
    pending(true)
    show(undefined)
    fail('')
    try {
      show(await props.client.call('effectivePermissions', { memberId: member ?? '',
        target: target && { module: target.module, id: target.id } }))
    } catch (err) { fail(reason(err)) } finally { pending(false) }
  }

  return <div className={s.stack}>
    <PageHeader title="权限试算" description="按成员查可用资源，按资源查授权成员。试算不会发起操作。" />
    <Panel title="查询条件">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.label}>成员
            <Select allowClear disabled={busy} aria-label="查询成员" placeholder="全部成员" showSearch={{ optionFilterProp: 'label' }}
              value={member} onChange={v => { select(v); show(undefined) }} options={data.members.filter(m => m.enabled)
                .map(m => ({ value: m.id, label: m.displayName + ' · ' + m.handle }))} />
          </label>
          <label className={s.label}>资源
            <Select allowClear disabled={busy} aria-label="查询资源" placeholder="全部可查资源" showSearch={{ optionFilterProp: 'label' }}
              value={object} onChange={v => { pick(v); show(undefined) }}
              options={data.targets.map((t, value) => ({ value, label: t.module + ' · ' + scopeName(t.scope) }))} />
          </label>
        </div>
        <div><Button type="primary" loading={busy} icon={<SearchOutlined aria-hidden="true" />}
          disabled={!member && object === undefined} onClick={() => void preview()}>试算权限</Button></div>
      </div>
    </Panel>
    {problem && <Alert showIcon type="error" title={problem} />}
    {rows && !rows.length && <Alert type="info" showIcon title="没有成员获准操作该资源" />}
    {rows?.map(r => <Panel title={who(data, r.memberId)} key={r.memberId}><Decisions data={data} result={r} /></Panel>)}
  </div>
}
