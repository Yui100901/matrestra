import { useState } from 'react'
import { Alert, Button, Checkbox, Input } from 'antd'
import type { EmailProfile } from '../../api/generated'
import { PageHeader, Panel, Status } from '../../ui'
import { PageLink } from '../../patterns/Navigation'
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
  verify: '仅向下列一个地址发送邮箱验证码，旧码随即失效。验证成功后原邮箱会被替换，需重新选择邮件偏好。',
  test: '仅向本人已验证的邮箱发送一封通道测试邮件。每分钟最多申请一次。',
  remove: '停止本人的告警邮件，解除已绑定邮箱并使未使用的验证码失效。已发出的邮件无法撤回。',
}

export default function Notifications(props: Context) {
  const { client, account } = props
  const manage = account.permissions.includes('notifications.manage')
  const profile = useRead(client, 'emailProfile')
  const [email, edit] = useState('')
  const [plan, review] = useState<Plan>()
  const [code, enter] = useState('')
  const [notice, report] = useState('')
  const [epoch, reset] = useState(0)
  const { run, error, busy, clear } = useAction()
  const p = profile.data
  const pendingOnly = plan?.action === 'remove' && !plan.profile.verified
  const device = has(account, 'notices.read') && has(account, 'events.subscribe')
  const service = has(account, 'services.read')
  const project = has(account, 'projects.read') && has(account, 'delivery.read') &&
    (has(account, 'delivery.build') || has(account, 'delivery.artifacts') || has(account, 'delivery.protect'))
  const inbox = has(account, 'ops.read') || (service && has(account, 'services.manage')) ||
    project ||
    (has(account, 'nodes.read') && has(account, 'ssh.read') && has(account, 'ssh.collect'))
  function updated(message = '') {
    report(message)
    clear()
    reset(n => n + 1)
    void profile.reload()
  }
  function preferences(devices: boolean, services: boolean, projectResults = !!p?.projectResults) {
    if (!p) return
    void run(async () => {
      await client.call('emailPreferences', { revision: p.revision, devices, services, projectResults, remove: false })
      updated('已保存通知偏好')
    })
  }
  return <div className={s.stack}>
    <PageHeader title="通知中心" description={project ? '可在站内订阅中按项目选择自动任务结果。接收邮件前请验证本人邮箱。' :
      inbox ? '查看服务器告警和运维消息。接收邮件前请验证本人邮箱。' :
      '先验证本人邮箱，再选择需要的告警。邮件只提示状态变化，详情请登录控制台查看。'}
      actions={<><PageLink to="inbox" label="设备通知与告警" /><Button onClick={() => updated()}>刷新状态</Button></>} />
    {inbox && <Inbox {...props} epoch={epoch} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {(error || profile.error) && <Alert type="error" showIcon title={error || profile.error} />}
    {manage && <Channel {...props} saved={() => updated('已更新发信通道')} />}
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
        {!p.ready ? <Alert type="info" showIcon title={manage ? '通道尚未就绪。请核对发信人及凭据引用后配置 SMTP。' :
          '邮件通道尚未就绪，请联系管理员。'} /> : <>
          <div className={s.fields}>
            <label className={s.field}>收件邮箱
              <Input type="email" maxLength={254} autoComplete="off" value={email} placeholder="仅限本人邮箱" onChange={e => edit(e.target.value.trim())} />
            </label>
          </div>
          <div><Button disabled={busy || !email.includes('@')} onClick={() => review({ action: 'verify', profile: p, address: email })}>发送验证码</Button></div>
          {p.pendingUntil > 0 && <>
            <span className={s.code}>请填写发往 {p.pendingMasked} 的 8 位邮箱验证码。验证成功后需重新选择邮件偏好。</span>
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
          {(project || p.projectResults) && <Checkbox checked={!!p.projectResults} disabled={busy}
            onChange={e => preferences(p.devices, p.services, e.target.checked)}>接收已订阅的项目自动任务邮件</Checkbox>}
          {(!device || !service) && <span className={s.muted}>选项不可用时，请检查对应模块、站内通知与设备订阅权限或服务读取权限。</span>}
        </div>}
      </div>
    </Panel>}
    <History key={epoch} client={client} manage={manage} />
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
