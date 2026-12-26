import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { RoleCreate } from '../../api/generated'
import { Panel } from '../../ui'
import type { Directory } from './shared'
import type { groupEligibility } from './groupEligibility'
import PermissionTree from './PermissionTree'
import s from './access.module.css'

type Props = {
  data: Directory
  eligibility: ReturnType<typeof groupEligibility>
  busy: boolean
  blocked: boolean
  close: () => void
  preview: (role: RoleCreate) => void
}

export default function ResourceRole({ data, eligibility, busy, blocked, close, preview }: Props) {
  const [name, rename] = useState('')
  const [selected, select] = useState<string[]>([])
  const { permissions, check } = eligibility
  const match = check(selected)
  return <Panel title="创建资源角色">
    <div className={s.stack} inert={busy}>
      <Alert type="info" showIcon title="已保留组名、成员和有效期。"
        description="此处仅列出可用于授权组的资源权限。创建角色后，请返回核对成员和范围，再单独提交组授权。" />
      <label className={s.label}>角色名称
        <Input autoFocus aria-label="角色名称" maxLength={64} value={name} onChange={e => rename(e.target.value)} />
      </label>
      <div className={s.list} style={{ maxHeight: '50dvh', overflow: 'auto' }}>
        <PermissionTree data={{ ...data, permissions }} selected={selected} edit={select} />
      </div>
      {!!selected.length && <Alert type={match.choices.length ? 'info' : 'warning'} showIcon title={match.summary} />}
      <div className={s.controls}>
        <Button type="primary" loading={busy} disabled={blocked || !name.trim() || !match.choices.length}
          onClick={() => preview({ name: name.trim(), permissions: selected })}>预览资源角色</Button>
        <Button disabled={busy} onClick={close}>取消并返回授权组</Button>
      </div>
    </div>
  </Panel>
}
