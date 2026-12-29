import { useState } from 'react'
import { Alert, Button, Input, Modal, Tag } from 'antd'
import type { DeviceTLSChange, DeviceTLSEndpoint, DeviceTLSStatus } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { useDeviceSetup } from './useDeviceSetup'
import s from '../../patterns/Fields.module.css'

const source: Record<string, string> = { disabled: '未启用', host: '宿主预置', console: '控制台配置' }
const actions: Record<string, string> = {
  replace: '配置监听与证书', move: '更换监听地址', rollback: '回退至上一版', preset: '恢复宿主预置', disable: '停用设备监听',
}
const states: Record<string, string> = {
  disabled: '未监听', listening: '正在监听', interrupted: '监听已中断，请重新加载配置。',
  occupied: '监听地址被占用或不可绑定，请核对本机地址、端口和进程权限。',
  missing_preset: '宿主预置不可用，请检查地址、证书文件、有效期和密钥权限。',
  early: '证书尚未生效，请检查时间。', expired: '证书已过期，请轮换证书。',
  key_mismatch: '证书与私钥不匹配，或 PEM 格式无效。', hostname: '证书未覆盖接入域名或 IP，请核对 SAN。',
  chain: '请核对证书链的顺序、签名和有效期。', handshake: '本机 TLS 1.3 握手失败，请检查证书用途和签名算法。',
}
const time = (at?: number) => at ? new Date(at).toLocaleString() : '—'

function Endpoint({ data, value }: { data: DeviceTLSStatus; value: DeviceTLSEndpoint }) {
  const host = value.serverName
  const endpoint = host && value.listen && (host.includes(':') ? '[' + host + ']' : host) + value.listen.slice(value.listen.lastIndexOf(':'))
  return <div className={s.note}>
    <strong>{source[value.source]} {value.listen}</strong>
    {value.fingerprint && <>
      <div>证书有效期 {time(value.notBefore)} 至 {time(value.notAfter)}</div>
      <div className={s.code}>域名与 IP　{value.domains?.join('、') || '未声明'}</div>
      <div className={s.code}>SHA-256　{value.fingerprint}</div>
      {value.keyRef && <div className={s.code}>密钥引用 {value.keyRef}</div>}
      {endpoint && data.httpsPath && <div className={s.code}>HTTPS　https://{endpoint}{data.httpsPath}</div>}
      {endpoint && data.wssPath && <div className={s.code}>WSS　wss://{endpoint}{data.wssPath}</div>}
    </>}
  </div>
}

function Settings({ client, data, reload }: Pick<Context, 'client'> & { data: DeviceTLSStatus; reload: () => void }) {
  const { busy, run, error, clear } = useAction()
  const [draft, set] = useState<DeviceTLSChange>()
  const [trial, show] = useState<DeviceTLSStatus>()
  const [message, notice] = useState('')
  const [files, checkFiles] = useState<Record<string, string>>({})
  const current = data.current
  const action = draft?.action || ''
  const disabled = current.source === 'disabled'
  function reset() { clear(); show(undefined); set(undefined); notice(''); checkFiles({}) }
  function prepare(action: string) {
    reset()
    set({ action, revision: data.revision, ...(['replace', 'move'].includes(action) ?
      { listen: current.listen || '', serverName: current.serverName || '' } : {}) })
  }
  function change(v: Partial<DeviceTLSChange>) {
    if (draft) { set({ ...draft, ...v }); show(undefined); clear() }
  }
  function upload(slot: 'certificate' | 'privateKey', file?: File) {
    if (!draft) return
    change({ [slot]: '' })
    checkFiles({ ...files, [slot]: '' })
    if (!file) return
    if (!file.size || file.size > (slot === 'certificate' ? 256 : 64) * 1024) {
      checkFiles({ ...files, [slot]: '文件为空或过大，请选择 PEM 文件。' })
      return
    }
    void run(async () => {
      const value = await file.text()
      if (!value.trim().startsWith('-----BEGIN ') || !value.includes(slot === 'certificate' ? 'CERTIFICATE-----' : 'PRIVATE KEY-----')) {
        checkFiles({ ...files, [slot]: '请选择正确的 PEM 文件。' })
        return
      }
      change({ [slot]: value })
    })
  }
  const verified = trial?.trial === 'verified' && !!trial.token
  const editable = action === 'replace' || action === 'move'
  const valid = !editable || !!draft?.listen && (action !== 'replace' || !!draft?.privateKey && !!draft.certificate)
  function test() {
    if (!draft) return
    void run(async () => {
      const result = await client.call('deviceTLSTest', draft)
      show(result)
      if (result.token) set({ action, revision: draft.revision })
    })
  }
  function apply() {
    if (!trial?.token) return
    void run(async () => {
      const result = await client.call('deviceTLSApply', { token: trial.token, revision: trial.revision })
      if (result.trial !== 'verified') { reset(); notice(states[result.trial ?? ''] || '未切换，请重新检查。'); return }
      reset()
      reload()
    })
  }
  const same = !disabled && trial?.candidate?.listen === current.listen
  return <div className={s.stack}>
    <div className={s.actions}>
      <Tag color={data.state === 'listening' ? 'green' : 'orange'}>{states[data.state] ?? '状态未知'}</Tag>
      修订 {data.revision} · 活跃设备会话 {data.affected}
      {!draft && <Button onClick={reload}>刷新监听状态</Button>}
    </div>
    <Endpoint value={current} data={data} />
    {message && <Alert type="warning" title={message} />}
    <span className={s.muted}>此入口供整套安装的设备使用，与管理控制台、网关和 MQTT 代理分别配置。启用相应通道后设备才可认证。</span>
    {!draft ? <>
      <div className={s.actions}>
        <Button type="primary" onClick={() => prepare('replace')}>{disabled ? '配置监听与证书' : '轮换证书'}</Button>
        {current.source === 'console' && <Button onClick={() => prepare('move')}>更换监听地址</Button>}
        {data.previous && <Button onClick={() => prepare('rollback')}>回退至上一版</Button>}
        {data.preset && current.source !== 'host' && <Button onClick={() => prepare('preset')}>恢复宿主预置</Button>}
        {!disabled && <Button danger onClick={() => prepare('disable')}>停用设备监听</Button>}
      </div>
      <span className={s.muted}>在线配置和主动停用优先于宿主预置，重启后继续生效。私钥写入加密凭据存储，只返回引用。</span>
      {data.previous && <details><summary>上一版</summary><Endpoint value={data.previous} data={data} /></details>}
    </> : <>
      <strong>{actions[action]}</strong>
      {!verified && editable && <>
        <label className={s.field}>监听地址<Input aria-label="设备监听地址" placeholder="127.0.0.1:9443" maxLength={90} disabled={busy}
          value={draft.listen} onChange={e => change({ listen: e.target.value.trim() })} /></label>
        <span className={s.muted}>填写本机 IP 和独立端口。0.0.0.0 或 [::] 会对多个网络接口开放。</span>
        <label className={s.field}>接入域名或 IP（可选）<Input aria-label="设备接入域名" placeholder="留空使用证书中的首个名称"
          value={draft.serverName} disabled={busy} maxLength={253} onChange={e => change({ serverName: e.target.value.trim() })} /></label>
        {action === 'replace' && <>
          <label className={s.field}>证书链 PEM · 最多 256 KiB<input type="file" aria-label="设备证书文件" disabled={busy}
            style={{ maxWidth: '100%' }} onChange={e => upload('certificate', e.target.files?.[0])} /></label>
          {files.certificate && <Alert type="error" title={files.certificate} />}
          <label className={s.field}>私钥 PEM · 最多 64 KiB<input type="file" aria-label="设备私钥文件" disabled={busy}
            style={{ maxWidth: '100%' }} onChange={e => upload('privateKey', e.target.files?.[0])} /></label>
          {files.privateKey && <Alert type="error" title={files.privateKey} />}
        </>}
      </>}
      {error && <Alert type="error" title={error} description="取消当前变更并刷新监听状态后重新检查。" />}
      {trial && !verified && <Alert type="warning" title={states[trial.trial || ''] || '检查未通过'} description="当前配置与监听保持不变。" />}
      {verified && trial.candidate && <>
        <Endpoint data={trial} value={trial.candidate} />
        <Alert type="warning" title={trial.candidate.source === 'disabled' ? '将关闭设备入口' : '地址可用，本机 TLS 1.3 握手通过'}
          description={(same ? '同地址轮换，已连接的设备下次握手时使用新证书。' :
            '切换地址或停用会关闭旧监听，设备需重新连接。') + '涉及 ' + trial.affected + ' 个活跃会话。确认有效至 ' + time(trial.expiresAt)} />
        <span className={s.muted}>请独立核对设备网络、域名解析与 CA 信任。控制台会话和已登记身份保留。</span>
      </>}
      <div className={s.actions}>
        <Button disabled={busy} onClick={reset}>取消变更</Button>
        {verified ? <Button danger type="primary" loading={busy} onClick={apply}>确认切换设备监听</Button> :
          <Button type="primary" loading={busy} disabled={!valid} onClick={test}>{action === 'disable' ? '核对影响' : '检查证书与监听'}</Button>}
      </div>
    </>}
  </div>
}

export default function DeviceTLSSettings({ client, account, generation, reconnect }: Context) {
  const [open, display] = useDeviceSetup('listener')
  const query = useRead(client, 'deviceTLSStatus', open && !!endpoints.deviceTLSStatus, [generation, reconnect, account.revision].join('/'))
  if (!endpoints.deviceTLSStatus) return null
  return <>
    <Button onClick={() => display(true)}>HTTPS / WSS 接入</Button>
    {open && <Modal open width={640} title="设备监听与证书" footer={null} mask={{ closable: false }} onCancel={() => display(false)}>
      {query.error ? <Alert type="error" title={query.error} action={<Button onClick={query.reload}>重新检查</Button>} /> :
        query.data ? <Settings key={query.data.revision} client={client} data={query.data} reload={query.reload} /> : '正在读取监听状态…'}
    </Modal>}
  </>
}
