import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { SMTP } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useRead } from '../../patterns/useRead'
import { useDraft } from '../../patterns/useDraft'
import { Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

type Props = Context & { saved: () => void }
const target = (v: SMTP) => 'smtp.' + v.host + '.' + v.port

export default function Channel({ client, account, saved }: Props) {
  const use = account.permissions.includes('vault.use')
  const channel = useRead(client, 'smtpSettings')
  const refs = useRead(client, 'vaultReferences', use)
  const [draft, edit] = useState<SMTP>()
  const [plan, review] = useState<SMTP>()
  useDraft(!!draft || !!plan)
  const current = channel.data
  const options = refs.data?.filter(r => draft && r.kind === 'connection' && r.purpose === 'integration' &&
    r.state === 'active' && r.target === target(draft))
  const selected = options?.find(v => v.credentialId === draft?.credentialId && v.version === draft.version)
  return <Panel title="邮件通道设置" extra={current && !draft && <div className={s.actions}>
    {use && <Button onClick={() => edit({ ...current, enabled: true, port: current.port || 465 })}>配置 SMTP</Button>}
    {current.enabled && <Button danger onClick={() => review({ ...current, enabled: false })}>停用发信</Button>}
  </div>}>
    <div className={s.stack}>
      {(channel.error || refs.error) && <Alert type="error" title={channel.error || refs.error} />}
      {current && <div className={s.actions}>
        <Status tone={current.enabled ? 'success' : 'neutral'}>{current.enabled ? '已启用发信' : '未启用发信'}</Status>
        <span className={s.code}>{current.revision > 0 && current.host + ' · ' + current.port + ' · 修订 ' + current.revision}</span>
      </div>}
      <div>先在凭据管理为本人分配「集成」用途的「连接」引用。设置通道后，验证本人邮箱并发送测试邮件。仅支持证书校验通过的公网邮件服务。</div>
      {!use && <Alert type="info" title="设置通道需要凭据使用权。请向管理员申请。" />}
      {draft && <>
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
          <div className={s.actions}>
            <PageLink to="vault" label="在新页分配引用" newTab />
            <Button onClick={() => void refs.reload()}>刷新凭据引用</Button>
          </div>
        </div>}
        <label className={s.field}>发信凭据
          <Select aria-label="发信凭据" placeholder="选择与主机和端口匹配的引用" value={selected?.referenceId}
            options={options?.map(r => ({ value: r.referenceId, label: r.credentialId + ' · v' + r.version }))}
            onChange={id => {
              const ref = options?.find(v => v.referenceId === id)
              if (ref) edit({ ...draft, credentialId: ref.credentialId, version: ref.version })
            }} />
        </label>
        <div className={s.actions}>
          <Button type="primary" disabled={!selected || !draft.username || !draft.from} onClick={() => review(draft)}>复核通道</Button>
          <Button onClick={() => edit(undefined)}>取消配置</Button>
        </div>
      </>}
    </div>
    {plan && <Sensitive client={client} title="确认邮件通道" close={() => review(undefined)}
      danger="变更会取消旧通道待发邮件和未完成的邮箱验证。凭据轮换或撤权后须重新配置。"
      verify={proof => client.call('smtpReview', { settings: plan, proof })}
      submit={async token => {
        await client.call('smtpApply', { settings: plan, token })
        edit(undefined)
        await channel.reload()
        saved()
      }}>
      <Details values={[[ '发信', plan.enabled ? '启用' : '停用' ], ['连接目标', target(plan)], ['用户名', plan.username],
        ['发件邮箱', plan.from], ['凭据版本', plan.credentialId + ' · v' + plan.version]]} />
    </Sensitive>}
  </Panel>
}
