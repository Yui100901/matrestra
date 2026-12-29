import { useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Tag } from 'antd'
import type { MQTTChange, MQTTEndpoint, MQTTStatus } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { useDeviceSetup } from './useDeviceSetup'
import s from '../../patterns/Fields.module.css'

const source: Record<string, string> = { disabled: '未启用', host: '宿主预置', console: '控制台配置' }
const states: Record<string, string> = {
  disabled: '未连接', missing_preset: '宿主预置缺失', connecting: '正在连接', connected: '已连接',
  reconnecting: '连接中断，正在重连', paused: '模块已暂停', authentication: '认证失败，请检查账号与密码。',
  certificate: '证书验证失败，请检查代理域名、证书有效期与 CA。',
  refused: '代理拒绝连接，请检查 MQTT 5 协议和接入策略。', unreachable: '无法连接，请检查代理地址与网络。',
  subscription: '订阅失败，请检查代理的主题读取权限与 QoS 1 授权。', invalid: '已存配置不可用',
}
const names: Record<string, string> = { replace: '切换配置', rollback: '回退至上一版', preset: '恢复宿主预置', disable: '停用 MQTT' }
const when = (ms?: number) => ms ? new Date(ms).toLocaleString() : '尚无记录'

function Broker({ value }: { value: MQTTEndpoint }) {
  return <div className={s.grow}>
    <strong>{source[value.source] ?? '未知'}</strong>
    {value.url && <>
      <div className={s.code}>{value.url}</div>
      <div>账号 {value.username} · {value.customCA ? '指定 CA' : '系统信任链'}</div>
      {value.passwordRef && <div className={s.code}>密码引用 {value.passwordRef}</div>}
    </>}
  </div>
}

function Editor({ data, client, reload }: Pick<Context,'client'> & { data: MQTTStatus; reload: () => void }) {
  const { run, busy, error, clear } = useAction()
  const [form, set] = useState<MQTTChange>()
  const [trial, show] = useState<MQTTStatus>()
  const [message, report] = useState('')
  function reset() { set(undefined); show(undefined); clear(); report('') }
  function prepare(action: string) {
    reset()
    set({ action, revision: data.revision, ...(action === 'replace' ? { url: data.current.url || '', username: data.current.username || '' } : {}) })
  }
  if (!form) return <div className={s.stack}>
    {message && <Alert type="success" title={message} />}
    <div className={s.actions}>
      <Button type="primary" onClick={() => prepare('replace')}>配置消息代理</Button>
      {data.previous && <Button onClick={() => prepare('rollback')}>回退至上一版</Button>}
      {data.preset && data.current.source !== 'host' && <Button onClick={() => prepare('preset')}>恢复宿主预置</Button>}
      {data.current.source !== 'disabled' && <Button danger onClick={() => prepare('disable')}>停用 MQTT</Button>}
    </div>
    <div className={s.muted}>控制台配置和主动停用优先于启动时的宿主预置，重启后仍然生效。恢复预置或回退前会再次试连。</div>
    {data.previous && <div>上一版 <Broker value={data.previous} /></div>}
  </div>
  const action = form.action ?? ''
  const change = (v: Partial<MQTTChange>) => { set({ ...form, ...v }); show(undefined); clear() }
  const accepted = !!trial?.token && trial.trial === 'verified'
  const valid = action !== 'replace' || !!form.url && /^(mqtts|wss):\/\//.test(form.url) && !!form.username?.trim() && !!form.password
  function test() {
    if (!form) return
    void run(async () => {
      const result = await client.call('mqttTest', form)
      show(result)
      if (result.token) set({ revision: form.revision, action: form.action })
    })
  }
  function apply() {
    if (!trial?.token) return
    void run(async () => {
      // Only the one-time reference is sent on confirmation.
      const result = await client.call('mqttApply', { revision: trial.revision, token: trial.token })
      if (result.trial !== 'verified') { show(result); return }
      reset()
      report('已更新 MQTT 设置。请核对连接状态并安排设备重新接入。')
      reload()
    })
  }
  return <div className={s.stack}>
    <strong>{names[action]}</strong>
    {!accepted && action === 'replace' && <>
      <label className={s.field}>代理地址<Input aria-label="MQTT 代理地址" disabled={busy} value={form.url}
        placeholder="mqtts://broker.example.org:8883" maxLength={2048} onChange={e => change({ url: e.target.value.trim() })} /></label>
      <span className={s.muted}>支持 MQTT 5 的 mqtts://主机:端口 或 wss://主机/路径，要求 TLS 1.3。地址中不填写凭据。</span>
      <div className={s.fields}>
        <label className={s.field}>账号<Input aria-label="MQTT 账号" autoComplete="off" disabled={busy} value={form.username}
          maxLength={128} onChange={e => change({ username: e.target.value })} /></label>
        <label className={s.field}>密码<Input.Password aria-label="MQTT 密码" autoComplete="new-password" disabled={busy}
          value={form.password ?? ''} onChange={e => change({ password: e.target.value })} /></label>
      </div>
      <label className={s.field}>CA 证书（PEM，可选）<Input.TextArea aria-label="MQTT CA 证书" disabled={busy} rows={3}
        placeholder="留空使用系统信任链" value={form.ca ?? ''} maxLength={131072} onChange={e => change({ ca: e.target.value })} /></label>
      <span className={s.muted}>每次变更须重新提供完整密码和所需 CA，试连通过后生成新的密码引用。请勿填写私钥。</span>
    </>}
    {error && <Alert type="error" title={error} description="请刷新当前配置并重新试连，核对已生效的版本。" />}
    {trial?.trial && !accepted && <Alert type="warning" title={states[trial.trial] ?? '试连失败'} description="当前连接和配置未切换。" />}
    {accepted && trial.candidate && <>
      <Broker value={trial.candidate} />
      <Alert type="warning" title={trial.candidate.source === 'disabled' ? '即将停止向代理订阅' : '连接、认证和四个请求主题订阅均已验证'}
        description={'变更影响整套安装，当前有 ' + trial.affected + ' 个 MQTT 连接需重新接入。试连结果有效至 ' + when(trial.expiresAt) + '。'} />
    </>}
    <div className={s.actions}>
      <Button disabled={busy} onClick={reset}>取消变更</Button>
      {accepted ? <Button danger type="primary" loading={busy} onClick={apply}>{'确认' + names[action]}</Button> :
        <Button type="primary" disabled={!valid} loading={busy} onClick={test}>{action === 'disable' ? '核对影响' : '试连并核对影响'}</Button>}
    </div>
  </div>
}

function Content({ client, account, generation, reconnect }: Context) {
  const query = useRead(client, 'mqttStatus', true, [generation, reconnect, account.revision].join('/'))
  const v = query.data
  useEffect(() => {
    const timer = setInterval(query.reload, 10000)
    return () => clearInterval(timer)
  }, [query.reload])
  return <div className={s.stack}>
    {query.error && <Alert type="error" title={query.error} />}
    {!v && !query.error && <span>正在读取代理状态…</span>}
    {v && <>
      <div className={s.actions}>
        <Tag color={v.state === 'connected' ? 'green' : 'orange'}>{states[v.state] ?? '状态未知'}</Tag>
        <span>修订 {v.revision} · 重连 {v.retries} 次</span>
        <Button onClick={() => void query.reload()}>刷新连接状态</Button>
      </div>
      <Broker value={v.current} />
      <div>最近连接 {when(v.connectedAt)}</div>
      {v.canManage ? <>
        <div>最近接收 {when(v.receivedAt)} · 最近发送 {when(v.sentAt)}</div>
        <Editor key={v.revision} client={client} data={v} reload={query.reload} />
      </> : <div className={s.muted}>仅显示连接状态。整套安装共用一个消息代理，由安装超级管理员维护。</div>}
    </>}
  </div>
}

export default function MqttSettings(context: Context) {
  const [open, display] = useDeviceSetup('mqtt')
  if (!endpoints.mqttStatus || !context.account.permissions.includes('mqtt.read') || context.interrupted) return null
  return <>
    <Button onClick={() => display(true)}>MQTT 接入</Button>
    {open && <Modal open title="MQTT 接入" footer={null} width={620} mask={{ closable: false }} onCancel={() => display(false)}>
      <Content {...context} />
    </Modal>}
  </>
}
