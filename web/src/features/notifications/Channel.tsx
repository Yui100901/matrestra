import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { SMTP, SMTPImpact } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useRead } from '../../patterns/useRead'
import { parkedForm } from '../../patterns/parked'
import { useAction } from '../../patterns/useAction'
import { Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

type Props = Context & { saved: () => void }
const target = (v: SMTP) => 'smtp.' + v.host + '.' + v.port
const useChannelDraft = parkedForm<SMTP>(({ host, port, username, from, revision }) =>
  ({ host, port, username, from, revision, enabled: false, credentialId: '', version: 0 }),
  '暂存不变更通道或发信。恢复后需重新选择发信凭据。',
  me => me.permissions.includes('notifications.manage'))

export default function Channel({ client, account, saved }: Props) {
  const use = account.permissions.includes('vault.use')
  const channel = useRead(client, 'smtpSettings')
  const [references, load] = useState(false)
  const [draft, edit] = useState<SMTP>()
  const refs = useRead(client, 'vaultReferences', use && !!draft && references)
  const [plan, review] = useState<{ settings: SMTP; impact: SMTPImpact }>()
  const { run, busy, clear, error } = useAction()
  function close() {
    edit(undefined)
    load(false)
    clear()
  }
  const parked = useChannelDraft({ client, account, draft, locked: busy || !!plan, close,
    check: async (me, value) => {
      if (!me.permissions.includes('notifications.manage')) return
      const live = await client.call('smtpSettings', undefined)
      if (live.revision !== value.revision) return { changes: ['邮件通道修订已变，请重新配置。'] }
      return { resume: () => edit(value) }
    },
  })
  function preview(settings: SMTP) {
    void run(async () => review({ settings, impact: await client.call('smtpPreview', settings) }))
  }
  const current = channel.data
  const options = refs.data?.filter(r => draft && r.kind === 'connection' && r.purpose === 'integration' &&
    r.state === 'active' && r.target === target(draft))
  const selected = options?.find(v => v.credentialId === draft?.credentialId && v.version === draft.version)
  return <Panel title="邮件通道设置" extra={current && !draft && <div className={s.actions}>
    {!parked.pending && <Button disabled={busy} onClick={() => { clear(); edit({ ...current, enabled: false, port: current.port || 465 }) }}>配置 SMTP</Button>}
    {current.enabled && <Button danger disabled={busy} onClick={() => preview({ ...current, enabled: false })}>停用发信</Button>}
    <Button disabled={busy} onClick={() => { clear(); void channel.reload() }}>刷新通道</Button>
  </div>}>
    <div className={s.stack}>
      {parked.prompt}
      {parked.panel}
      {(error || channel.error || refs.error) && <Alert type="error" title={error || channel.error || refs.error} />}
      {current && <div className={s.actions}>
        <Status tone={current.enabled ? 'success' : 'neutral'}>{current.enabled ? '已启用发信' : '未启用发信'}</Status>
        <span className={s.code}>{current.revision > 0 && current.host + ' · ' + current.port + ' · 修订 ' + current.revision}</span>
      </div>}
      <div>先在凭据管理为本人分配「集成」用途的「连接」引用。设置通道后，验证本人邮箱并发送测试邮件。仅支持证书校验通过的公网邮件服务。</div>
      {!use && <Alert type="info" title="可以暂存通道资料。启用发信需要凭据使用权，请向管理员申请。" />}
      {draft && <>
        {parked.restored && <div role="status">已恢复通道草稿，请重新选择发信凭据。当前通道未变更。</div>}
        <div className={s.fields}>
          <label className={s.field}>SMTP 主机
            <Input value={draft.host} placeholder="smtp.example.org" maxLength={116} autoComplete="off"
              onChange={e => edit({ ...draft, host: e.target.value.trim().toLowerCase(), credentialId: '', version: 0 })} />
          </label>
          <label className={s.field}>加密连接
            <Select aria-label="加密连接" value={draft.port} options={[{ value: 465, label: '465 · TLS' }, { value: 587, label: '587 · STARTTLS' }]}
              onChange={port => edit({ ...draft, port, credentialId: '', version: 0 })} />
          </label>
          <label className={s.field}>SMTP 用户名
            <Input autoComplete="off" value={draft.username} maxLength={128} onChange={e => edit({ ...draft, username: e.target.value })} />
          </label>
          <label className={s.field}>发件邮箱
            <Input autoComplete="off" type="email" value={draft.from} maxLength={254} onChange={e => edit({ ...draft, from: e.target.value.trim() })} />
          </label>
        </div>
        {draft.host && <div className={s.note}>集成凭据的连接目标<div className={s.code}>{target(draft)}</div>
          {use && <div className={s.actions}>
            <PageLink to="vault" label="在新页分配引用" newTab />
            <Button onClick={() => references ? void refs.reload() : load(true)}>刷新凭据引用</Button>
          </div>}
        </div>}
        {use && <label className={s.field}>发信凭据
          <Select aria-label="发信凭据" placeholder="选择与主机和端口匹配的引用" value={selected?.referenceId}
            onOpenChange={open => { if (open) load(true) }}
            options={options?.map(r => ({ value: r.referenceId, label: r.credentialId + ' · v' + r.version }))}
            onChange={id => {
              const ref = options?.find(v => v.referenceId === id)
              if (ref) edit({ ...draft, credentialId: ref.credentialId, version: ref.version })
            }} />
        </label>}
        {parked.hint}
        <div className={s.actions}>
          {parked.button}
          {use && <Button type="primary" disabled={busy || !selected || !draft.username || !draft.from}
            onClick={() => preview({ ...draft, enabled: true })}>复核通道</Button>}
          <Button disabled={busy} onClick={close}>取消配置</Button>
        </div>
      </>}
    </div>
    {plan && <Sensitive client={client} title="确认邮件通道" close={() => review(undefined)}
      danger={plan.settings.enabled ? '后续邮件和认证信息将交给此 SMTP 服务。变更会取消旧通道待发邮件和未完成的邮箱验证。' :
        '本空间将停止发信，待发邮件和未完成的邮箱验证会被取消。已发出的邮件无法撤回。'}
      unchanged={async () => JSON.stringify(await client.call('smtpPreview', plan.settings)) === JSON.stringify(plan.impact)}
      {...(plan.settings.enabled
        ? { verify: proof => client.call('smtpReview', { settings: plan.settings, proof }) }
        : { acknowledge: () => client.call('smtpReview', { settings: plan.settings }) })}
      submit={async token => {
        await client.call('smtpApply', { settings: plan.settings, token })
        close()
        await channel.reload()
        saved()
      }}>
      <Details values={[
        ['发信空间', account.space.name + ' · ' + (plan.settings.enabled ? '启用' : '停用')],
        ['当前通道', plan.impact.previous.enabled ? target(plan.impact.previous) + ' · ' + plan.impact.previous.from : '未启用'],
        ['通道修订', plan.settings.revision], ['连接目标', target(plan.settings)], ['用户名', plan.settings.username],
        ['发件邮箱', plan.settings.from], ['凭据版本', plan.settings.credentialId + ' · v' + plan.settings.version],
        ['接收范围', '本空间的邮箱验证、通道测试及告警。已订阅告警 ' + plan.impact.subscribers + ' 人。'],
        ['即将取消', '待发邮件 ' + plan.impact.queued + ' 封，待验证邮箱 ' + plan.impact.pending + ' 个'],
        ['正在投递', plan.impact.sending + ' 封，已发出的邮件无法撤回'],
      ]} />
    </Sensitive>}
  </Panel>
}
