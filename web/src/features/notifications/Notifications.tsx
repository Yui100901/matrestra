import { useState } from 'react'
import { Alert, Button, Checkbox, Input } from 'antd'
import { PageHeader, Panel, Status } from '../../ui'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import Sensitive from '../../patterns/Sensitive'
import { Review } from '../../patterns/Review'
import { has } from '../inventory/labels'
import type { Context } from '../account/Workspace'
import Channel from './Channel'
import History from './History'
import s from '../../patterns/Fields.module.css'

export default function Notifications(props: Context) {
  const { client, account } = props
  const manage = account.permissions.includes('notifications.manage')
  const profile = useRead(client, 'emailProfile')
  const [email, edit] = useState('')
  const [address, request] = useState('')
  const [code, enter] = useState('')
  const [remove, confirm] = useState(false)
  const [notice, report] = useState('')
  const [epoch, reset] = useState(0)
  const { run, error, busy, clear } = useAction()
  const p = profile.data
  const device = has(account, 'notices.read') && has(account, 'events.subscribe')
  const service = has(account, 'services.read')
  function updated(message = '') {
    report(message)
    clear()
    reset(n => n + 1)
    void profile.reload()
  }
  function preferences(devices: boolean, services: boolean, unlink = false) {
    if (!p) return
    void run(async () => {
      await client.call('emailPreferences', { revision: p.revision, devices, services, remove: unlink })
      confirm(false)
      updated(unlink ? '已解除邮箱绑定' : '已保存通知偏好')
    })
  }
  return <div className={s.stack}>
    <PageHeader title="邮件通知" description="先验证本人邮箱，再选择需要的告警。邮件只提示状态变化，详情请登录控制台查看。"
      actions={<Button onClick={() => updated()}>刷新状态</Button>} />
    {notice && <Alert type="success" showIcon title={notice} />}
    {(error || profile.error) && <Alert type="error" showIcon title={error || profile.error} />}
    {manage && <Channel {...props} saved={() => updated('已更新发信通道')} />}
    {p && <Panel title="我的收件邮箱">
      <div className={s.stack}>
        <div className={s.actions}>
          <Status tone={p.verified ? 'success' : 'neutral'}>{p.verified ? '已验证 ' + p.masked : '尚未绑定邮箱'}</Status>
          {p.verified && <Button danger onClick={() => confirm(true)}>解除绑定</Button>}
          {manage && p.verified && p.ready && <Button disabled={busy} onClick={() => void run(async () => {
            await client.call('smtpTest', undefined)
            updated('测试邮件已排队，请查看投递记录')
          })}>向本人发送测试邮件</Button>}
        </div>
        {!p.ready ? <Alert type="info" showIcon title={manage ? '通道尚未就绪。请核对发信人及凭据引用后配置 SMTP。' :
          '邮件通道尚未就绪，请联系管理员。'} /> : <>
          <div className={s.fields}>
            <label className={s.field}>收件邮箱
              <Input type="email" maxLength={254} autoComplete="off" value={email} placeholder="仅限本人邮箱" onChange={e => edit(e.target.value.trim())} />
            </label>
          </div>
          <div><Button disabled={busy || !email.includes('@')} onClick={() => request(email)}>发送验证码</Button></div>
          {p.pendingUntil > 0 && <>
            <span>验证码有效至 {new Date(p.pendingUntil).toLocaleTimeString('zh-CN')}，最多尝试 5 次。重新发送需间隔 1 分钟。</span>
            <div className={s.actions}>
              <Input aria-label="邮箱验证码" inputMode="numeric" autoComplete="one-time-code" maxLength={8}
                placeholder="8 位邮箱验证码" value={code} onChange={e => enter(e.target.value.replace(/\D/g, ''))} />
              <Button type="primary" disabled={busy || code.length !== 8} onClick={() => void run(async () => {
                const value = code
                enter('')
                await client.call('emailVerify', { code: value })
                updated('已验证邮箱，请选择通知偏好')
              })}>验证邮箱</Button>
            </div>
          </>}
        </>}
        {p.verified && <div className={s.stack}>
          <strong>通知偏好</strong>
          <Checkbox checked={p.devices} disabled={busy || !device && !p.devices} onChange={e => preferences(e.target.checked, p.services)}>
            接收本人订阅且仍可查看的设备告警</Checkbox>
          <Checkbox checked={p.services} disabled={busy || !service && !p.services} onChange={e => preferences(p.devices, e.target.checked)}>
            接收有读取权限的服务告警与恢复通知</Checkbox>
          {(!device || !service) && <span className={s.muted}>选项不可用时，请检查对应模块、站内通知与设备订阅权限或服务读取权限。</span>}
        </div>}
      </div>
    </Panel>}
    <History key={epoch} client={client} manage={manage} />
    {address && <Sensitive client={client} title="验证收件邮箱" close={() => request('')}
      danger="请只向本人邮箱发送验证码。验证成功后原邮箱将被替换，告警偏好需重新选择。"
      verify={proof => client.call('emailReview', { address, proof })}
      submit={async token => {
        await client.call('emailRequest', { address, token })
        edit(''); enter(''); updated('验证邮件已排队，请查收或查看投递记录')
      }}>
      <div className={s.code}>{address}</div>
    </Sensitive>}
    <Review open={remove} title="解除邮箱绑定" action="确认解除" danger="将停止告警邮件并使未使用的验证码失效。"
      disabled={busy} close={() => confirm(false)} confirm={() => preferences(false, false, true)} error={error}>
      <div>{p?.masked}</div>
    </Review>
  </div>
}
