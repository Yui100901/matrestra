import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Alert, Input } from 'antd'
import type { Proof, Ticket } from '../api/generated'
import { Client, Failure, reason } from '../api/client'
import { useRead } from './useRead'
import { Review } from './Review'
import s from './Fields.module.css'

type Operation = {
  client: Client
  title: string
  danger: string
  children: ReactNode
  // Compare live dependencies with the visible preview. The server still
  // binds and consumes the exact operation within the write transaction.
  unchanged?: () => Promise<boolean>
  submit: (token: string, value: string) => Promise<void>
  close: () => void
}

type Identity = Operation & {
  secretLabel?: string
  verify: (proof: Proof, value: string) => Promise<Ticket>
  acknowledge?: never
}

type Impact = Operation & {
  acknowledge: () => Promise<Ticket>
  verify?: never
  secretLabel?: never
}

export default function Sensitive(props: Identity | Impact) {
  // Keep the authenticator request and credential state out of this path.
  return props.acknowledge ? <ImpactReview {...props} /> : <IdentityReview {...props} />
}

function ImpactReview({ client, title, danger, children, acknowledge, unchanged, submit, close }: Impact) {
  const [error, fail] = useState('')
  const [busy, pending] = useState(false)
  const started = useRef(false)
  const active = useRef(true)
  useEffect(() => {
    active.current = true
    return () => { active.current = false }
  }, [client])

  async function confirm() {
    if (started.current) return
    started.current = true
    pending(true)
    let token = ''
    try {
      token = (await acknowledge()).token
      if (!active.current) return
      if (unchanged && !await unchanged()) {
        fail('影响已变化，请取消并重新预览。')
        return
      }
      if (!active.current || client.signal.aborted) return
      await submit(token, '')
      token = ''
      if (active.current) close()
    } catch (err) {
      if (active.current) fail(reason(err) + '。请取消并重新核对。')
    } finally {
      if (token && !client.signal.aborted) {
        await client.call('cancelConfirmation', { token }).catch(() => {})
      }
      if (active.current) pending(false)
    }
  }
  return <Review open title={title} danger={danger} action="确认执行" error={error}
    disabled={busy || !!error} close={() => { if (!busy) close() }} confirm={() => void confirm()}>
    {children}
  </Review>
}

// Mount for one immutable operation. No shared cache, URL or browser
// storage ever holds the password, command value or confirmation token.
function IdentityReview({ client, title, danger, children, secretLabel, verify, unchanged, submit, close }: Identity) {
  const factor = useRead(client, 'authenticator')
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [value, setValue] = useState('')
  const [ticket, setTicket] = useState<Ticket>()
  const [error, fail] = useState('')
  const [busy, pending] = useState(false)
  const [expired, expire] = useState(false)
  const token = useRef('')
  const running = useRef(false)
  const active = useRef(true)
  useEffect(() => {
    active.current = true
    return () => {
      active.current = false
      if (token.current && !client.signal.aborted) {
        void client.call('cancelConfirmation', { token: token.current }).catch(() => {})
      }
    }
  }, [client])
  useEffect(() => {
    if (!ticket) return
    const id = window.setTimeout(() => expire(true), Math.max(0, ticket.expiresAt - Date.now()))
    return () => window.clearTimeout(id)
  }, [ticket])
  async function cancel() {
    if (busy) return
    setPassword('')
    setValue('')
    if (token.current) {
      pending(true)
      try {
        await client.call('cancelConfirmation', { token: token.current })
        token.current = ''
      } catch (err) {
        expire(true)
        fail(reason(err) + '。撤销未确认，请重试或等凭证到期。')
        return
      } finally { pending(false) }
    }
    close()
  }
  async function currentPreview() {
    if (!unchanged) return true
    try {
      if (await unchanged()) return true
      fail('影响已变化，请取消并重新预览。')
    } catch (err) {
      fail(reason(err) + '。请取消并重新核对影响。')
    }
    expire(true)
    return false
  }
  async function run() {
    if (running.current || busy || expired) return
    running.current = true
    pending(true)
    fail('')
    let issued = ''
    try {
      if (ticket) {
        await submit(ticket.token, value)
        token.current = ''
        setValue('')
        close()
      } else {
        if (!await currentPreview() || !active.current || client.signal.aborted) return
        const next = await verify({ password, code }, value)
        issued = next.token
        if (!active.current || client.signal.aborted) return
        // A dependency may change between the last read and the server
        // issuing a ticket. Never offer execution against a different plan.
        if (!await currentPreview() || !active.current || client.signal.aborted) return
        token.current = next.token
        issued = ''
        setTicket(next)
      }
    } catch (err) {
      if (ticket || issued) expire(true)
      fail(err instanceof Failure && err.status === 403
        ? '验证或授权未通过。请检查登录密码、未使用的动态码和操作权限。' : reason(err))
    } finally {
      setCode('')
      setPassword('')
      if (issued && !client.signal.aborted) {
        await client.call('cancelConfirmation', { token: issued }).catch(() => {})
      }
      running.current = false
      pending(false)
    }
  }
  return <Review open title={title} danger={danger} action={ticket ? '确认执行' : '验证身份'}
    error={error || factor.error || (expired ? '复核已失效，请取消并重新预览' : '')}
    disabled={busy || expired || !ticket && (!factor.data || factor.data.enabled && code.length !== 6 || !password || !!secretLabel && !value)}
    close={() => void cancel()} confirm={() => void run()}>
    {children}
    {ticket ? <Alert showIcon type="success" title={'已验证 · 有效至 ' + new Date(ticket.expiresAt).toLocaleTimeString('zh-CN')} /> : <>
      {secretLabel && <label className={s.field}>{secretLabel}
        <Input type="password" aria-label={secretLabel} autoComplete="new-password" value={value}
          disabled={busy} onChange={e => setValue(e.target.value)} maxLength={16384} />
      </label>}
      <label className={s.field}>当前登录密码
        <Input type="password" aria-label="当前登录密码" autoComplete="current-password" value={password}
          disabled={busy} onChange={e => setPassword(e.target.value)} maxLength={256} />
      </label>
      {factor.data?.enabled && <label className={s.field}>动态码
        <Input autoComplete="one-time-code" inputMode="numeric" value={code} maxLength={6} disabled={busy}
          onChange={e => setCode(e.target.value.replace(/\D/g, ''))} />
      </label>}
    </>}
  </Review>
}
