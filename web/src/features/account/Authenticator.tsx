import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Enrollment } from '../../api/generated'
import { reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { Review } from '../../patterns/Review'
import { LoadState, Panel, Status } from '../../ui'
import type { Context } from './Workspace'
import s from '../../patterns/Fields.module.css'

export default function Authenticator({ client }: Context) {
  const { data, error, reload } = useRead(client, 'authenticator')
  const [open, show] = useState(false)
  const [pending, start] = useState<Enrollment>()
  const [password, enter] = useState('')
  const [code, type] = useState('')
  const [busy, wait] = useState(false)
  const [problem, fail] = useState('')
  const [notice, report] = useState('')
  const needCode = data?.enabled || !!pending
  function clear() {
    enter('')
    type('')
    fail('')
    start(undefined)
    show(false)
  }
  async function cancel() {
    if (busy) return
    if (pending) {
      wait(true)
      try { await client.call('cancelAuthenticator', { ok: true }) }
      catch (err) { fail(reason(err)); return } finally { wait(false) }
    }
    clear()
  }
  async function apply() {
    if (busy || !data) return
    fail('')
    wait(true)
    try {
      if (!needCode) {
        start(await client.call('beginAuthenticator', { password }))
        return
      }
      if (data.enabled) await client.call('disableAuthenticator', { password, code })
      else await client.call('enableAuthenticator', { code })
      report(data.enabled ? '验证器已停用' : '验证器已启用，请使用下一组动态码复核操作')
      clear()
      await reload()
    } catch (err) { fail(reason(err)) } finally {
      wait(false)
      type('')
      enter('')
    }
  }
  const action = data?.enabled ? '停用验证器' : '绑定验证器'
  return <Panel title="敏感操作验证器">
    {data ? <div className={s.stack}>
      <div className={s.actions}>
        <Status tone={data.enabled ? 'success' : 'neutral'}>{data.enabled ? '已绑定' : '未绑定'}</Status>
        <Button onClick={() => { show(true); report('') }}>{action}</Button>
      </div>
      <div>用于凭据变更等需要再次确认的操作。绑定后将同时核对登录密码和 6 位动态码，适用于此账号的所有空间。</div>
      {notice && <Alert showIcon type="success" title={notice} />}
    </div> : <LoadState state={error ? 'error' : 'loading'} retry={reload} />}
    {open && <Review title={action} open danger={data?.enabled ? '停用后仅复核密码，原确认凭证会失效。' : undefined}
      error={problem} close={() => void cancel()} confirm={() => void apply()}
      disabled={busy || (!pending && !password) || (needCode && code.length !== 6)}
      action={data?.enabled ? '确认停用' : pending ? '确认绑定' : '获取配对密钥'}>
      {pending ? <>
        <Alert showIcon type="warning" title="仅本次显示，请保存在个人验证器中，不要分享或截图。"
          description={'设置基于时间、SHA-1、6 位、30 秒。请于 ' + new Date(pending.expiresAt).toLocaleTimeString('zh-CN') + ' 前完成绑定。'} />
        <code aria-label="一次性配对密钥" className={s.code}>{pending.secret}</code>
      </> : <label className={s.field}>验证登录密码
        <Input type="password" value={password} onChange={e => enter(e.target.value)} autoComplete="current-password" disabled={busy} maxLength={256} />
      </label>}
      {needCode && <label className={s.field}>动态码
        <Input type="text" autoComplete="one-time-code" inputMode="numeric" maxLength={6} value={code}
          disabled={busy} onChange={e => type(e.target.value.replace(/\D/g, ''))} />
      </label>}
    </Review>}
  </Panel>
}
