import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { ApiOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { Account, ActionGateway, GatewayChange, GatewayResult, GatewayTrust } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDeviceSetup } from '../devices/useDeviceSetup'
import { Review } from '../../patterns/Review'
import EditorModal from '../../patterns/EditorModal'
import s from '../../patterns/Fields.module.css'

const issues: Record<string, string> = {
  ca: '请上传 PEM 格式的网关 CA 证书或证书链。',
  key_pair: '客户端证书与私钥不匹配或无法读取。请检查文件和 PEM 格式。',
  certificate: '客户端证书未允许客户端认证。',
  expired: '客户端证书或证书链尚未生效或已过期。',
  connect: '双向 TLS 连接失败。请核对网络、端口、服务端 IP 证书和信任链。',
  no_mtls: '网关未请求客户端证书，请启用双向 TLS 认证。',
  peer: '对端未确认连接。请核对客户端信任和 HTTPS 服务。',
  address: '请检查网关 IP 和端口。',
}
const date = (ms: number) => ms ? new Date(ms).toLocaleString() : '未知'
const initial: GatewayChange = { action: 'save', protocol: 'https', address: '', revision: 0 }
const source = (v: ActionGateway) => v.source === 'revoked' ? '已撤销' : v.source === 'preset' ? '环境预置' : '空间配置'

function Expiry({ until, label }: { until: number; label: string }) {
  const days = Math.ceil((until - Date.now()) / 86400000)
  return <span>{label}到期 · {date(until)} {until > 0 && days <= 30 &&
    <Tag color={days <= 0 ? 'red' : 'orange'}>{days <= 0 ? '已过期' : '剩余 ' + days + ' 天'}</Tag>}</span>
}

type Props = { client: Client; account: Account; changed?: () => void }
export default function GatewaySettings({ client, account, changed }: Props) {
  const [open, show] = useDeviceSetup('gateway')
  if (!account.permissions.includes('actions.gateways')) return null
  return <>
    <Button icon={<ApiOutlined />} onClick={() => show(true)}>设备网关</Button>
    {open && <Manager client={client} changed={changed} close={() => show(false)} />}
  </>
}

function Manager({ client, close, changed }: Pick<Props, 'client' | 'changed'> & { close: () => void }) {
  const page = useRead(client, 'actionGateways')
  const [draft, edit] = useState<GatewayChange>()
  const [check, result] = useState<GatewayResult>()
  const [warning, confirm] = useState<{ title: string; target: string; input: GatewayChange }>()
  const [message, status] = useState('')
  const { busy, run, error, clear } = useAction()
  const data = page.data
  const upload = draft?.action === 'save' && !draft.trustId
  const blocked = busy || !draft?.address.trim() || (upload && !(draft.name?.trim() && draft.ca && draft.certificate && draft.privateKey))
  const current = data?.items.find(v => v.address === draft?.address.trim())
  function change(v?: GatewayChange) {
    clear(); edit(v); result(undefined); status('')
  }
  function apply(input: GatewayChange, save: boolean) {
    void run(async () => {
      const out = save ? await client.call('actionGatewayApply', input) : await client.call('actionGatewayCheck', input)
      confirm(undefined)
      if (out.failure || !save) { result(out); return }
      change()
      status(input.action === 'forget' ? '已删除未使用的凭据。' : input.action === 'revoke' ?
        '已撤销该地址在本空间的网关路由。' : '已验证并启用网关，后续动作可使用新版本。')
      await page.reload()
      changed?.()
    })
  }
  function request(save: boolean) {
    if (!draft || blocked) return
    const input = { ...draft, address: draft.address.trim(), revision: current?.revision ?? 0 }
    if (save && current?.enabled) confirm({ title: '切换网关凭据', target: current.address, input })
    else apply(input, save)
  }
  function forget(t: GatewayTrust) {
    confirm({ title: '删除未使用的凭据', target: t.name, input: { ...initial, action: 'forget', trustId: t.id } })
  }
  function endpoint(v: ActionGateway): GatewayChange {
    return { action: v.source === 'preset' ? 'preset' : 'save', protocol: 'https', address: v.address, revision: v.revision, trustId: v.trustId || undefined }
  }
  return <EditorModal title={draft ? '配置设备网关' : '设备网关'} width={780} onCancel={() => { if (!busy) close() }}
    footer={<div className={s.actions}>
      {draft && <>
        <Button disabled={busy} onClick={() => change()}>返回网关列表</Button>
        <Button loading={busy} disabled={blocked} onClick={() => request(false)}>测试连接</Button>
        <Button type="primary" disabled={blocked} onClick={() => request(true)}>验证并启用</Button>
      </>}
      <Button disabled={busy} onClick={close}>关闭</Button>
    </div>}>
    <div className={s.stack}>
      {page.error && <Alert type="error" title={page.error} action={<Button onClick={page.reload}>重试</Button>} />}
      {!warning && error && <Alert type="error" title={error} />}
      {message && <Alert type="success" title={message} />}
      {check && (check.failure ? <Alert type="error" title={issues[check.failure] || '验证失败'}
        description="未更改当前网关。请检查配置后重新测试。" /> :
        <Alert type="success" title={'双向 TLS 验证成功 · ' + check.gateway.address} description={'对端证书到期 · ' + date(check.peerUntil) + '。测试未发送动作，也未更改配置。'} />)}
      {data && (!draft ? <>
        <div className={s.actions}>
          <strong className={s.grow}>当前空间 · {data.items.filter(v => v.enabled).length} 个网关已启用</strong>
          <Button type="primary" disabled={busy} onClick={() => change(initial)}>添加网关</Button>
          <Button disabled={busy} onClick={page.reload}>刷新网关</Button>
        </div>
        <div className={s.muted}>用于主动下发 HTTPS 设备动作。节点上需配置地址一致的 HTTPS 端点，并声明对应动作。终端拉取无需网关。</div>
        {data.items.map(v => <div key={v.address} className={s.row}>
          <div className={s.grow}>
            <strong>https://{v.address}</strong> <Tag color={v.enabled ? 'green' : 'default'}>{source(v)}</Tag>
            {v.source !== 'preset' && v.preset && <Tag>覆盖环境预置</Tag>}
            <div>{data.trusts.find(t => t.id === v.trustId)?.name} {v.revision > 0 && '修订 ' + v.revision + ' · ' + date(v.updatedAt)}</div>
            {v.enabled && <><div><Expiry label="客户端证书" until={v.clientUntil} /></div><Expiry label="信任证书" until={v.caUntil} /></>}
          </div>
          <div className={s.actions}>
            {v.enabled && <Button disabled={busy} onClick={() => { change(); apply(endpoint(v), false) }}>测试连接</Button>}
            <Button disabled={busy} onClick={() => change({ ...initial, address: v.address, revision: v.revision, trustId: v.trustId || undefined })}>
              {v.enabled ? '轮换凭据' : '重新配置'}</Button>
            {v.preset && v.source !== 'preset' && <Button disabled={busy}
              onClick={() => change({ ...initial, action: 'preset', address: v.address, revision: v.revision })}>恢复预置</Button>}
            {v.enabled && <Button danger disabled={busy} onClick={() => confirm({ title: '撤销网关', target: v.address,
              input: { ...initial, action: 'revoke', address: v.address, revision: v.revision } })}>撤销网关</Button>}
          </div>
        </div>)}
        {!!data.trusts.length && <details><summary>空间凭据 · {data.trusts.length}</summary>
          {data.trusts.map(t => <div className={s.row} key={t.id}>
            <div className={s.grow}>
              <strong>{t.name}</strong>
              <div className={s.code}>客户端 SHA-256 · {t.fingerprint}</div>
              <Expiry until={t.clientUntil} label="客户端证书" />
            </div>
            {data.items.some(v => v.trustId === t.id) ? <Tag>使用中</Tag> : <Button disabled={busy} danger onClick={() => forget(t)}>删除凭据</Button>}
          </div>)}
        </details>}
      </> : <>
        <div className={s.fields}>
          <label className={s.field}>网关地址
            <Input aria-label="网关地址" value={draft.address} maxLength={80} disabled={busy || draft.revision > 0 || draft.action === 'preset'}
              placeholder="192.168.1.10:9443 或 [::1]:9443" onChange={e => change({ ...draft, address: e.target.value })} /></label>
          <div className={s.field}>协议<strong>HTTPS · 双向 TLS 1.3</strong></div>
        </div>
        <span className={s.muted}>填写 IP 和端口，服务端证书应包含此 IP。系统使用 OPTIONS 请求验证连接，不会下发动作。</span>
        {draft.action === 'preset' ? <Alert type="info" title="将使用宿主预置的 CA 和客户端证书。" /> :
          <label className={s.field}>空间凭据
            <Select aria-label="空间凭据" value={draft.trustId || ''} disabled={busy}
              options={[{ value: '', label: '上传新凭据' }, ...data.trusts.map(t => ({ value: t.id, label: t.name + ' · ' + t.fingerprint.slice(0, 12) + ' · ' + date(t.clientUntil) }))]}
              onChange={trustId => change({ ...initial, address: draft.address, revision: draft.revision, trustId: trustId || undefined })} />
          </label>}
        {upload && <>
          <label className={s.field}>凭据名称<Input aria-label="网关凭据名称" value={draft.name} maxLength={50} disabled={busy}
            placeholder="例如东区客户端 2026" onChange={e => change({ ...draft, name: e.target.value })} /></label>
          <div className={s.muted}>选择 PEM 文件。通过验证后整组加密保存，其他网关可按名称引用该组凭据。私钥无法回显。</div>
          {([['ca', '网关 CA 证书'], ['certificate', '客户端证书'], ['privateKey', '客户端私钥']] as const).map(([key, label]) =>
            <label key={key} className={s.field}>{label}<input aria-label={label} type="file" disabled={busy}
              onChange={e => {
                const file = e.target.files?.[0]
                if (!file) return
                change({ ...draft, [key]: undefined })
                void run(async () => { const text = await file.text(); edit(v => v && { ...v, [key]: text }) })
              }} /></label>)}
        </>}
      </>)}
    </div>
    {warning && <Review open title={warning.title} action="确认执行" error={error} disabled={busy}
      danger={warning.input.action === 'forget' ? '删除后无法恢复，其他网关将无法再引用此凭据。' :
        '此变更仅作用于当前空间。已排队的旧版动作将停止发送，已发出的动作需继续核对回执。'}
      close={() => { if (!busy) { confirm(undefined); clear() } }} confirm={() => apply(warning.input, true)}>
      <strong>{warning.target}</strong>
    </Review>}
  </EditorModal>
}
