import { useState } from 'react'
import { Alert, Button } from 'antd'
import { SafetyCertificateOutlined } from '@ant-design/icons'
import { reason } from '../../api/client'
import { Brand } from '../../patterns/Shell'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import { Scope, when } from './Scope'
import s from './Clients.module.css'

export default function Consent({ client, account, accessCheck }: Context) {
  const requestId = new URLSearchParams(location.search).get('request') ?? ''
  // The visitor need not have clients.read. Revalidate the request itself
  // after a module change, without resetting an in-flight decision.
  const { data, error } = useQuery(client, 'clientConsent', { requestId }, true, String(accessCheck))
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')
  async function decide(allow: boolean) {
    if (busy || !data) return
    setBusy(true)
    try {
      const { location: dest } = await client.call('clientDecision', { requestId, allow })
      if (!dest.startsWith(data.redirectUri + '?')) throw new Error()
      window.location.replace(dest)
    } catch (err) {
      if (!client.signal.aborted) setFailure(reason(err))
    }
  }

  return <main className={s.outer}>
    <section className={s.prompt}>
      <Brand />
      <h1>确认应用授权</h1>
      <p>{account.space.name} · {account.member.displayName}（{account.member.handle}）</p>
      {failure || error ? <>
        <Alert type="error" showIcon title={failure || error} description="请核对登录账号和授权有效期，从原应用重新发起授权。" />
        <a href="/console/security">返回个人安全</a>
      </> : data ? <>
        <div className={s.app}>
          <SafetyCertificateOutlined aria-hidden="true" />
          <div><strong>{data.name}</strong><br />{data.appId}</div>
        </div>
        <p>此应用请求以你的身份访问 <strong>{data.instanceName}</strong>。本次登录最多有效 15 分钟。授权后将返回以下地址，请核对应用和地址。</p>
        <code>{data.redirectUri}</code>
        <Scope value={data.scope} />
        <div className={s.hint}>请在 {when(data.expiresAt)} 前确认。若非本人发起，请拒绝。</div>
        <div className={s.decisions}>
          <Button size="large" disabled={busy} onClick={() => void decide(false)}>拒绝授权</Button>
          <Button size="large" type="primary" disabled={busy} onClick={() => void decide(true)}>同意并返回应用</Button>
        </div>
      </> : <LoadState state="loading" />}
    </section>
  </main>
}
