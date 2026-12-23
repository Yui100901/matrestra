import { useCallback, useEffect, useState } from 'react'
import { Alert, App, Button, Form, Input } from 'antd'
import { DesktopOutlined } from '@ant-design/icons'
import { Failure, reason } from '../../api/client'
import type { ActiveSession, PasswordChange } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Review } from '../../patterns/Review'
import type { Context } from './Workspace'
import Authenticator from './Authenticator'
import { secretRules } from './rules'
import s from './account.module.css'

const stamp = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })

function Sessions({ client }: Context) {
  const [list, setList] = useState<ActiveSession[]>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [target, setTarget] = useState<ActiveSession>()
  const { message } = App.useApp()
  const load = useCallback(async () => {
    setError('')
    try { setList(await client.call('sessions', undefined)) }
    catch (e) { if (!client.signal.aborted) setError(reason(e)) }
  }, [client])
  useEffect(() => { void load() }, [load])

  async function revoke() {
    if (!target || target.current || busy) return
    setBusy(true)
    try {
      await client.call('revoke', { id: target.id })
      void message.success('已撤销会话')
    } catch (e) {
      if (!client.signal.aborted) void message.error(reason(e))
    } finally {
      setBusy(false)
      setTarget(undefined)
      if (!client.signal.aborted) void load()
    }
  }
  return <Panel title="本空间的登录会话" extra={<Button onClick={load}>刷新</Button>}>
    {error ? <LoadState state="error" retry={load} /> : !list ? <LoadState state="loading" /> :
      list.map(item => <div key={item.id} className={s.item}>
        <div className={s.info}>
          <DesktopOutlined />
          <div>
            <strong>{stamp.format(item.createdAt)} 登录</strong>
            <div className={s.muted}>{stamp.format(item.expiresAt)} 到期</div>
          </div>
        </div>
        {item.current ? <Status tone="success">当前会话</Status>
          : <Button danger onClick={() => setTarget(item)}>撤销</Button>}
      </div>)}
    <Review open={Boolean(target)} title="撤销登录会话" action="确认撤销" danger="该会话将立即失效"
      confirm={revoke} disabled={busy} close={() => setTarget(undefined)}>
      {target && stamp.format(target.createdAt) + ' 登录的会话将被退出。'}
    </Review>
  </Panel>
}

export default function Security(props: Context) {
  const { client, account, refresh } = props
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const first = account.mustChange
  async function submit({ current, next }: PasswordChange) {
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
    <PageHeader title={first ? '首次登录，请修改密码' : '个人安全'}
      description={account.member.displayName + ' · ' + account.member.handle + ' / ' + account.space.slug} />
    <div className={first ? s.single : s.columns}>
      <Panel title="修改密码">
        <div className={s.stack}>
          <Alert type={first ? 'warning' : 'info'} showIcon
            title={first ? '修改临时密码后才能继续访问' : '更新后将退出所有空间的登录会话'} />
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
            <Button type="primary" loading={saving} htmlType="submit">更新密码并退出</Button>
          </Form>
        </div>
      </Panel>
      {!first && <Sessions {...props} />}
      {!first && <Authenticator {...props} />}
    </div>
  </>
}
