import { useCallback, useEffect, useRef, useState } from 'react'
import { Alert, App, Button, Form, Input, Space } from 'antd'
import { DesktopOutlined } from '@ant-design/icons'
import { Failure, reason } from '../../api/client'
import type { ActiveSession, PasswordChange } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Review } from '../../patterns/Review'
import { useNavigation } from '../../patterns/Navigation'
import type { Context } from './Workspace'
import Authenticator from './Authenticator'
import { secretRules } from './rules'
import s from './account.module.css'

const stamp = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'medium', hour12: false })

function SessionSummary({ session }: { session: ActiveSession }) {
  const source = [session.system, session.browser].filter(Boolean).join(' · ') || '未记录设备信息'
  return <div>
    <strong>会话标记 <code>{session.marker}</code></strong>
    <div>{session.current ? '当前设备' : '其他会话'} · {source}</div>
    <div>{stamp.format(session.createdAt)} 登录</div>
    <div className={s.muted}>{stamp.format(session.expiresAt)} 到期</div>
  </div>
}

function Sessions({ client }: Context) {
  const [list, setList] = useState<ActiveSession[]>()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [target, setTarget] = useState<ActiveSession>()
  const ticket = useRef(0)
  const { message } = App.useApp()
  const load = useCallback(async () => {
    const request = ++ticket.current
    setLoading(true)
    setError('')
    try {
      const sessions = await client.call('sessions', undefined)
      if (ticket.current === request) setList(sessions)
    } catch (e) {
      if (ticket.current === request && !client.signal.aborted) setError(reason(e))
    } finally {
      if (ticket.current === request) setLoading(false)
    }
  }, [client])
  useEffect(() => {
    void load()
    return () => { ticket.current++ }
  }, [load])
  useEffect(() => {
    if (!target) return
    const timer = window.setTimeout(load, Math.max(0, target.expiresAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [load, target])

  // A refresh may reorder or remove sessions. Never retarget an open review.
  const valid = target && !target.current && list?.some(item => !item.current && item.id === target.id &&
    item.marker === target.marker && item.createdAt === target.createdAt && item.expiresAt === target.expiresAt)
  const blocked = busy || loading || !!error || !valid
  async function revoke() {
    if (!target || blocked) return
    setBusy(true)
    try {
      await client.call('revoke', { id: target.id })
      void message.success('已撤销会话')
    } catch (e) {
      if (!client.signal.aborted) void message.error(e instanceof Failure && e.status === 403 ?
        '会话已失效或不可撤销，请核对最新列表。' : reason(e))
    } finally {
      setBusy(false)
      setTarget(undefined)
      if (!client.signal.aborted) void load()
    }
  }
  return <Panel title="本空间的登录会话" extra={<Button loading={loading} disabled={busy} onClick={load}>刷新</Button>}>
    <p className={s.muted}>设备信息由登录客户端提供，仅供辨认。可在另一台设备上核对当前会话标记。</p>
    {error && !target ? <LoadState state="error" retry={load} /> : !list ? <LoadState state="loading" /> :
      list.map(item => <div key={item.id} role="group" aria-label={'会话 ' + item.marker} className={s.item}>
        <div className={s.info}>
          <DesktopOutlined />
          <SessionSummary session={item} />
        </div>
        {item.current ? <Status tone="success">当前会话</Status>
          : <Button danger disabled={loading || busy} onClick={() => { setTarget(item); void load() }}>撤销</Button>}
      </div>)}
    <Review open={Boolean(target)} title="撤销登录会话" action="确认撤销" danger="该会话将立即失效"
      confirm={revoke} disabled={blocked} close={() => { if (!busy) setTarget(undefined) }}>
      {target && <SessionSummary session={target} />}
      {loading ? <span role="status">正在核对会话</span> : error ?
        <Alert type="error" title={error} action={<Button onClick={load}>重试</Button>} /> :
        !valid && <Alert type="warning" title="所选会话已失效，请取消并核对最新列表。" />}
    </Review>
  </Panel>
}

export default function Security(props: Context) {
  const { client, account, refresh } = props
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const { navigate } = useNavigation()
  const suggested = account.passwordChangeRecommended && !account.mustChange
  const first = account.mustChange || suggested
  const [skipping, setSkipping] = useState(false)
  async function skip() {
    if (!suggested || skipping || saving) return
    setSkipping(true)
    setError('')
    try {
      await client.call('skipPasswordPrompt', undefined)
      if (client.signal.aborted) return
      navigate('/console/home', true)
      refresh()
    } catch (err) {
      if (!client.signal.aborted) {
        setError(reason(err))
        setSkipping(false)
      }
    }
  }
  async function submit({ current, next }: PasswordChange) {
    if (skipping || saving) return
    setError('')
    if (current === next) { setError('新密码不能与原密码相同'); return }
    setSaving(true)
    try {
      await client.call('password', { current, next })
      refresh('密码已更新，原会话均已失效，请重新登录')
    } catch (err) {
      if (!client.signal.aborted) {
        setError(err instanceof Failure && err.status === 403 ? '当前密码不正确' : reason(err))
        setSaving(false)
      }
    }
  }
  return <>
    <PageHeader title={suggested ? '首次登录，建议修改初始密码' : first ? '首次登录，请修改密码' : '个人安全'}
      description={account.member.displayName + ' · ' + account.member.handle + ' / ' + account.space.slug} />
    <div className={first ? s.single : s.columns}>
      <Panel title="修改密码">
        <div className={s.stack}>
          <Alert type={first ? 'warning' : 'info'} showIcon
            title={suggested ? 'root 可管理所有空间和已安装功能' : first ? '修改临时密码后才能继续访问' : '更新后将退出所有空间的登录会话'}
            description={suggested ? '可跳过此次提醒，稍后在「个人安全」修改。修改密码后，所有空间的登录会话都会失效。' : undefined} />
          {error && <Alert showIcon type="error" title={error} />}
          <Form<PasswordChange> requiredMark={false} layout="vertical" onFinish={submit}>
            <Form.Item label="当前密码" name="current" rules={[{ required: true, message: '请输入当前密码' }]}>
              <Input.Password autoComplete="current-password" />
            </Form.Item>
            <Form.Item label="新密码" name="next" rules={secretRules}>
              <Input.Password autoComplete="new-password" placeholder="至少 12 个字符" />
            </Form.Item>
            <Form.Item label="再次输入新密码" name="repeat" dependencies={['next']} rules={[
              ({ getFieldValue }) => ({ validator: async (_, value) => {
                if (!value || value !== getFieldValue('next')) throw new Error('两次输入的密码不一致')
              } }),
            ]}>
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            <Space wrap>
              <Button type="primary" loading={saving} disabled={skipping} htmlType="submit">更新密码并退出</Button>
              {suggested && <Button htmlType="button" loading={skipping} disabled={saving} onClick={() => void skip()}>跳过并进入工作台</Button>}
            </Space>
          </Form>
        </div>
      </Panel>
      {!first && <Sessions {...props} />}
      {!first && <Authenticator {...props} />}
    </div>
  </>
}
