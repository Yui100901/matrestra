import { Alert, Input, Select } from 'antd'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { ScopeDetails } from './ScopeDetails'
import { scopeKey } from './scopeLabels'
import { searchPermissions } from './permissionSearch'
import type { DeviceRef, groupEligibility } from './groupEligibility'
import s from './access.module.css'

export default function DevicePicker({ eligibility, stale, choose, query, search }: {
  eligibility: ReturnType<typeof groupEligibility>
  stale: boolean
  choose: (value?: DeviceRef) => void
  query: string
  search: (value: string) => void
}) {
  const { devices, device, permissions, roles } = eligibility
  // A redacted target cannot contribute an option, name, count or search hint.
  const options = devices.map(t => ({
    value: scopeKey(t.scope), label: t.name + ' · ' + t.id,
    words: [t.id, ...nameTerms(t.name)], ref: { scope: t.scope, id: t.id, revision: t.revision },
  }))
  const matches = device ? searchPermissions(permissions, query) : []
  const blocked = roles.filter(v => !v.choices.length)
  return <div className={s.stack}>
    {options.length ? <label className={s.label}>搜索设备
      <Select aria-label="搜索设备" allowClear placeholder="输入可读设备的名称或编号"
        showSearch={{ filterOption: (q, v) => matchesSearch(q, ...(v?.words ?? [])) }} options={options}
        optionRender={v => <span className={s.scopeOption}>{v.label}</span>}
        value={device && scopeKey(device.scope)}
        onChange={key => choose(options.find(v => v.value === key)?.ref)} />
    </label> : <span>暂无可按名称查找的设备。可先选角色，按获准的范围编号核对。</span>}
    {stale && <Alert type="warning" showIcon title="设备已变化或不可用，请重新选择。" />}
    {device && <>
      <ScopeDetails scope={device.scope} label={device.name + ' · 修订 ' + device.revision} />
      <span>本组范围仅包括这台设备。查看候选不会添加权限或授予成员。</span>
      <div className={s.stack} role="region" aria-label="此设备可委派的权限">
        <Input allowClear aria-label="搜索权限" placeholder="搜索权限名称、说明或标识，空格组合"
          value={query} onChange={e => search(e.target.value)} />
        <strong>此设备可委派的权限 · {matches.length}</strong>
        {matches.length ? <div className={s.list} style={{ maxHeight: '28dvh', overflow: 'auto' }}>
          {matches.map(p => <div key={p.id} className={s.bar}>
            <span>{p.label}</span><span className={s.id}>{p.id} · v{p.version}</span>
          </div>)}
        </div> : <span>{permissions.length ? '没有符合搜索条件的权限。' :
          '请核对模块、前置权限、本人委派范围和结束时间。'}</span>}
      </div>
      {!!blocked.length && <details>
        <summary>为什么其他角色不可用？</summary>
        {blocked.map(v => <div className={s.line} key={v.role.id}>
          <strong>{v.role.name}</strong><span className={s.grow}>{v.summary}</span>
        </div>)}
      </details>}
    </>}
  </div>
}
