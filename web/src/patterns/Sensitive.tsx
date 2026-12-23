import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Alert, Input } from 'antd'
import type { Proof, Ticket } from '../api/generated'
import { Client, reason } from '../api/client'
import { Review } from './Review'
import s from './Fields.module.css'

type Props = {
  client: Client
  title: string
  danger: string
  children: ReactNode
  secretLabel?: string
  verify: (proof: Proof, value: string) => Promise<Ticket>
  submit: (token: string, value: string) => Promise<void>
  close: () => void
}

// Mount for one immutable operation. No shared cache, URL or browser
// storage ever holds the password, command value or confirmation token.
export default function Sensitive({ client, title, danger, children, secretLabel, verify, submit, close }: Props) {
  const [password, setPassword] = useState('')
  const [value, setValue] = useState('')
  const [ticket, setTicket] = useState<Ticket>()
  const [error, fail] = useState('')
  const [busy, pending] = useState(false)
  const [expired, expire] = useState(false)
  const token = useRef('')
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
  async function run() {
    if (busy || expired) return
    pending(true)
    fail('')
    try {
      if (ticket) {
        await submit(ticket.token, value)
        token.current = ''
        setValue('')
        close()
      } else {
        const next = await verify({ password }, value)
        if (!active.current) {
          if (!client.signal.aborted) await client.call('cancelConfirmation', { token: next.token })
          return
        }
        token.current = next.token
        setTicket(next)
      }
    } catch (err) {
      if (ticket) expire(true)
      fail(reason(err))
    } finally {
      setPassword('')
      pending(false)
    }
  }
  return <Review open title={title} danger={danger} action={ticket ? '确认执行' : '验证身份'}
    error={error || (expired ? '复核已失效，请取消并重新预览' : '')}
    disabled={busy || expired || !ticket && (!password || !!secretLabel && !value)}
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
    </>}
  </Review>
}
