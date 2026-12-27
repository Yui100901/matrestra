import { useState } from 'react'
import { Alert, Button, Input, InputNumber } from 'antd'
import type { NodeEndpoint } from '../../api/generated'
import { useDraft } from '../../patterns/useDraft'
import s from '../../patterns/Fields.module.css'

export default function EndpointForm({ initial, existing, busy, save, close }: {
  initial?: NodeEndpoint; existing: NodeEndpoint[]; busy: boolean; save: (endpoint: NodeEndpoint) => void; close: () => void
}) {
  const [original] = useState<NodeEndpoint>(() => initial ?? {
    id: '', label: 'SSH' + (existing.length ? ' ' + (existing.length + 1) : ''), host: '', port: 22, transport: 'ssh', capabilities: [],
  })
  const [value, edit] = useState(original)
  const draft = { ...value, host: value.host.trim(), label: value.label.trim() }
  const changed = JSON.stringify(draft) !== JSON.stringify(original)
  useDraft(changed)
  const duplicate = existing.some(e => e.id !== draft.id && e.host.toLowerCase() === draft.host.toLowerCase() && e.port === draft.port)
  const valid = changed && draft.host && draft.label && draft.port > 0 && draft.port <= 65535 && !duplicate
  return <div className={s.stack}>
    <strong>{initial ? '修改 SSH 端点' : '新增 SSH 端点'}</strong>
    <div className={s.fields}>
      <label className={s.field}>端点名称<Input aria-label="SSH 端点名称" maxLength={80} disabled={busy}
        value={value.label} onChange={e => edit({ ...value, label: e.target.value })} /></label>
      <label className={s.field}>服务器地址<Input aria-label="服务器地址" maxLength={253} disabled={busy}
        placeholder="域名或 IP 地址" value={value.host} onChange={e => edit({ ...value, host: e.target.value })} /></label>
      <label className={s.field}>SSH 端口<InputNumber aria-label="SSH 端口" min={1} max={65535} precision={0} disabled={busy}
        value={value.port} onChange={port => edit({ ...value, port: port ?? 0 })} /></label>
    </div>
    {duplicate && <Alert type="warning" title="相同地址和端口已登记，请选择已有端点。" />}
    <div className={s.actions}>
      <Button type="primary" disabled={!valid} loading={busy} onClick={() => save(draft)}>预览端点变更</Button>
      <Button disabled={busy} onClick={close}>取消端点编辑</Button>
    </div>
    <span className={s.muted}>保存会更新服务器的连接地址。原配置需重新绑定并核对主机身份。</span>
  </div>
}
