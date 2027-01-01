import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { EmailProfile } from '../../api/generated'
import { PageHeader, Panel, Status } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { notificationViews } from '../account/notificationViews'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import Sensitive from '../../patterns/Sensitive'
import { Details } from '../../patterns/Review'
import { has } from '../inventory/labels'
import type { Context } from '../account/Workspace'
import Channel from './Channel'
import History from './History'
import Inbox from './Inbox'
import s from '../../patterns/Fields.module.css'

type Plan = { profile: EmailProfile } & ({ action: 'verify'; address: string } | { action: 'test' } | { action: 'remove' })
const titles = { verify: '验证收件邮箱', test: '向本人发送测试邮件', remove: '解除邮箱绑定' }
const effects = {
  verify: '仅向下列一个地址发送邮箱验证码，旧码随即失效。验证成功后原邮箱会被替换，需重新选择告警偏好。',
  test: '仅向本人已验证的邮箱发送一封通道测试邮件。每分钟最多申请一次。',
  remove: '停止本人的告警邮件，解除已绑定邮箱并使未使用的验证码失效。已发出的邮件无法撤回。',
}

export default function Notifications(props: Context) {
  const { client, account } = props
  const manage = account.permissions.includes('notifications.manage')
  const { params } = useNavigation()
  const { active } = notificationViews(account, params)
  const [saved, confirm] = useState(false)
  if (active === 'email') return <EmailSettings {...props} />
  return <div className={s.stack}>
    <PageHeader title="通知中心" />
    {active === 'messages' && <Inbox {...props} />}
    {active === 'history' && <History client={client} manage={manage} />}
    {manage && active === 'channel' && <>
      {saved && <Alert type="success" showIcon title="已更新发信通道" />}
      <Channel {...props} saved={() => confirm(true)} />
    </>}
  </div>
}

function EmailSettings({ client, account }: Context) {
  const manage = account.permissions.includes('notifications.manage')
  const profile = useRead(client, 'emailProfile')
  const [email, edit] = useState('')
  const [plan, review] = useState<Plan>()
  const [code, enter] = useState('')
  const [notice, report] = useState('')
  const { run, error, busy, clear } = useAction()
  const p = profile.data
  const pendingOnly = plan?.action === 'remove' && !plan.profile.verified
  const device = has(account, 'notices.read') && has(account, 'events.subscribe')
  const service = has(account, 'services.read')
  const workflows = has(account, 'projects.read') && has(account, 'engine.read')
  const mounts = ['nodes.read', 'ssh.read', 'ssh.collect'].every(point => has(account, point))
  function updated(message = '') {
    report(message)
    clear()
    return profile.reload()
  }
  function preferences(change: Partial<Pick<EmailProfile, 'devices' | 'services' | 'mounts' | 'workflows' | 'minimum'>>) {
    if (!p) return
    void run(async () => {
      const { revision, devices, services, mounts, workflows, minimum } = p
      await client.call('emailPreferences', { revision, devices, services, mounts, workflows, minimum, remove: false, ...change })
      await updated('已保存通知偏好')
    })
  }
  return <div className={s.stack}>
    <PageHeader title="通知中心" description="验证本人邮箱后再选择告警。邮件只提示状态变化。"
      actions={<Button onClick={() => updated()}>刷新状态</Button>} />
    {notice && <Alert type="success" showIcon title={notice} />}
    {(error || profile.error) && <Alert type="error" showIcon title={error || profile.error} />}
    {p && <Panel title="我的收件邮箱">
      <div className={s.stack}>
        <div className={s.actions}>
          <Status tone={p.verified ? 'success' : 'neutral'}>{p.verified ? '已验证 ' + p.masked : '尚未绑定邮箱'}</Status>
          {(p.verified || p.pendingUntil > 0) && <Button danger disabled={busy} onClick={() => review({ action: 'remove', profile: p })}>
            {p.verified ? '解除绑定' : '取消邮箱验证'}
          </Button>}
          {manage && p.verified && p.ready && <Button disabled={busy} onClick={() => review({ action: 'test', profile: p })}>
            向本人发送测试邮件
          </Button>}
        </div>
        {!p.ready ? <Alert type="info" showIcon title={manage ? '通道尚未就绪。请前往「发信通道」核对发信人和凭据引用，再配置 SMTP。' :
          '邮件通道尚未就绪，请联系管理员。'} /> : <>
          <div className={s.fields}>
            <label className={s.field}>收件邮箱
              <Input type="email" maxLength={254} autoComplete="off" value={email} placeholder="仅限本人邮箱" onChange={e => edit(e.target.value.trim())} />
            </label>
          </div>
          <div><Button disabled={busy || !email.includes('@')} onClick={() => review({ action: 'verify', profile: p, address: email })}>发送验证码</Button></div>
          {p.pendingUntil > 0 && <>
            <span className={s.code}>请填写发往 {p.pendingMasked} 的 8 位邮箱验证码。验证成功后需重新选择告警偏好。</span>
            <span>验证码有效至 {new Date(p.pendingUntil).toLocaleTimeString('zh-CN')}，最多尝试 5 次。重新发送需间隔 1 分钟。</span>
            <div className={s.actions}>
              <Input aria-label="邮箱验证码" inputMode="numeric" autoComplete="one-time-code" maxLength={8}
                placeholder="8 位邮箱验证码" value={code} onChange={e => enter(e.target.value.replace(/\D/g, ''))} />
              <Button type="primary" disabled={busy || code.length !== 8} onClick={() => void run(async () => {
                const value = code
                enter('')
                await client.call('emailVerify', { code: value })
                await updated('已验证邮箱，请选择通知偏好')
              })}>验证邮箱</Button>
            </div>
          </>}
        </>}
        {p.verified && <div className={s.stack}>
          <strong>通知偏好</strong>
          {(device || p.devices) && <Checkbox checked={p.devices} disabled={busy} onChange={e => preferences({ devices: e.target.checked })}>
            接收本人订阅且仍可查看的设备告警</Checkbox>}
          {(service || p.services) && <Checkbox checked={p.services} disabled={busy} onChange={e => preferences({ services: e.target.checked })}>
            接收有读取权限的服务告警</Checkbox>}
          {(mounts || p.mounts) && <Checkbox checked={p.mounts} disabled={busy} onChange={e => preferences({ mounts: e.target.checked })}>
            接收服务器挂载容量告警</Checkbox>}
          {(workflows || p.workflows) && <Checkbox checked={p.workflows} disabled={busy} onChange={e => preferences({ workflows: e.target.checked })}>
            接收已订阅执行链的自动运行结果</Checkbox>}
          {p.workflows && <span className={s.muted}>沿用「运维消息」中的项目和执行链规则。没有订阅就不发信。手动运行不发信。</span>}
          {(p.devices || p.services || p.mounts || p.workflows) && <>
            <label className={s.field}>邮件最低级别
              <Select aria-label="邮件最低级别" disabled={busy} value={p.minimum}
                options={[
                  { value: 'normal', label: '全部（含恢复）' },
                  { value: 'warning', label: '警告及故障' },
                  { value: 'failure', label: '仅故障和失败' },
                ]}
                onChange={minimum => preferences({ minimum })} />
            </label>
            <span className={s.muted}>容量、设备持续告警、慢响应、证书将到期和运行取消属于警告。仅「全部」包含成功、恢复和结束通知。</span>
            {p.minimum === 'failure' && !p.services && !p.workflows && <Alert type="warning" showIcon title="当前选择不会收到告警邮件。请调整级别或启用服务告警。" />}
          </>}
          {!device && !service && !mounts && !workflows && <span className={s.muted}>当前没有可接收的告警来源。请核对已启用模块和本人读取权限。</span>}
        </div>}
      </div>
    </Panel>}
    {plan && <Sensitive client={client} title={pendingOnly ? '取消邮箱验证' : titles[plan.action]} close={() => review(undefined)}
      danger={pendingOnly ? '取消这份验证申请。未使用的邮箱验证码立即失效，已发出的邮件无法撤回。' : effects[plan.action]}
      acknowledge={() => client.call('emailReview', plan.action === 'verify' ? { address: plan.address } :
        { action: plan.action, revision: plan.profile.revision })}
      unchanged={async () => JSON.stringify(await client.call('emailProfile', undefined)) === JSON.stringify(plan.profile)}
      submit={async token => {
        const revision = plan.profile.revision
        if (plan.action === 'test') {
          await client.call('smtpTest', { revision, token })
          updated('测试邮件已排队，请查看投递记录')
        } else if (plan.action === 'remove') {
          await client.call('emailPreferences', { revision, token, devices: false, services: false, remove: true })
          enter('')
          updated(pendingOnly ? '已取消邮箱验证' : '已解除邮箱绑定')
        } else {
          await client.call('emailRequest', { address: plan.address, token })
          edit(''); enter(''); updated('验证邮件已排队，请查收或查看投递记录')
        }
      }}>
      <Details values={[
        ['当前空间', account.space.name], ['本人邮箱', plan.profile.masked || '尚未绑定'],
        ...(plan.action === 'verify' ? [['验证码收件人', plan.address] as [string, string]] : []),
        ...(plan.action !== 'test' && plan.profile.pendingMasked ? [['失效的待验证地址', plan.profile.pendingMasked] as [string, string]] : []),
      ]} />
    </Sensitive>}
  </div>
}
