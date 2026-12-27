import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { RoleCreate } from '../../api/generated'
import { Panel } from '../../ui'
import { ScopeDetails } from './ScopeDetails'
import type { Directory } from './shared'
import type { groupEligibility } from './groupEligibility'
import PermissionTree from './PermissionTree'
import s from './access.module.css'

type Props = {
  data: Directory
  eligibility: ReturnType<typeof groupEligibility>
  initialQuery: string
  deviceFirst: boolean
  busy: boolean
  blocked: boolean
  canCreate: boolean
  selected: string[]
  select: (ids: string[]) => void
  close: () => void
  save: (role: RoleCreate) => void
}

export default function ResourceRole({ data, eligibility, busy, blocked, canCreate, selected, select, close, save, initialQuery, deviceFirst }: Props) {
  const [name, rename] = useState('')
  const { device, permissions, check } = eligibility
  const match = check(selected)
  const ready = data.state === 'ready' && canCreate
  return <Panel title="创建资源角色">
    <div className={s.stack} inert={busy}>
      <Alert type="info" showIcon title="已保留组名、成员和有效期。"
        description="此处仅列出可用于授权组的资源权限。创建角色后，请返回核对成员和范围，再单独提交组授权。" />
      {data.state === 'checking' && <span role="status">正在核对权限目录，完成后可选择权限并保存。</span>}
      {data.state === 'ready' && !canCreate && <Alert showIcon type="warning" title="当前无法创建资源角色，请返回授权组。" />}
      {deviceFirst && ready && (device ? <ScopeDetails scope={device.scope} label={device.name} /> :
        <Alert type="warning" showIcon title="设备已变化或不可用，请返回授权组重新选择。" />)}
      <label className={s.label}>角色名称
        <Input autoFocus aria-label="角色名称" maxLength={64} value={name} onChange={e => rename(e.target.value)} />
      </label>
      {(!deviceFirst || device) && <div className={s.list} style={{ maxHeight: '50dvh', overflow: 'auto' }}>
        <PermissionTree data={ready ? { ...data, permissions } : undefined} initialQuery={initialQuery} selected={selected} edit={select} />
      </div>}
      {ready && device && selected.some(id => !permissions.some(p => p.id === id)) &&
        <Button onClick={() => select(selected.filter(id => permissions.some(p => p.id === id)))}>移除已不可用的权限</Button>}
      {ready && !!selected.length && (!deviceFirst || device) && <Alert type={match.choices.length ? 'info' : 'warning'} showIcon title={match.summary} />}
      <div className={s.controls}>
        <Button type="primary" loading={busy} disabled={!ready || blocked || !name.trim() || !match.choices.length}
          onClick={() => save({ name: name.trim(), permissions: selected })}>保存角色</Button>
        <Button disabled={busy} onClick={close}>取消并返回授权组</Button>
      </div>
    </div>
  </Panel>
}
