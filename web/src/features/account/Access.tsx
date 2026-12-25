import { useState } from 'react'
import { Alert, Button, Form, Input, Radio } from 'antd'
import { ArrowRightOutlined, KeyOutlined, LockOutlined, UserOutlined } from '@ant-design/icons'
import { Client, Failure, reason } from '../../api/client'
import type { Login, SetupStatus } from '../../api/generated'
import { Brand } from '../../patterns/Shell'
import { accountRule, secretRules } from './rules'
import s from './Access.module.css'

type Values = Login & { name: string; displayName: string; code: string; choice: string }
type Props = {
  client: Client
  setup: SetupStatus
  notice?: string
  refresh: (message?: string) => void
}

export default function Access({ client, setup, notice, refresh }: Props) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const first = !setup.initialized
  const blocked = first && !setup.ready
  async function submit(values: Values) {
    setBusy(true)
    setError('')
    try {
      const { space, handle, password, code, name, displayName, choice } = values
      if (first) {
        await client.call('bootstrap', {
          space, handle, password, code, name, displayName,
          business: choice === 'none' ? [] : [choice],
        })
      } else await client.call('login', { space, handle, password })
      refresh(first ? '初始化完成，请使用刚创建的管理员账号登录' : undefined)
    } catch (err) {
      if (client.signal.aborted) return
      setError(err instanceof Failure && err.status === 401 ? '空间、账号或密码不正确' : reason(err))
      setBusy(false)
    }
  }
  return <main className={s.outer}>
    <div className={s.container}>
      <div className={s.intro}>
        <Brand />
        <div className={s.identity}>
          <strong>{first ? '创建首个空间' : '空间管理控制台'}</strong>
          <p>{first ? '首位管理员将分别获得平台管理和空间管理权限。' : '使用所在空间的标识与个人账号登录。'}</p>
        </div>
        <svg className={s.lines} viewBox="0 0 400 276" aria-hidden="true">
          <defs>
            <pattern id="grid" width="21" height="21" patternUnits="userSpaceOnUse">
              <circle cx="10" cy="10" r="1.2" fill="#98c8bb" />
            </pattern>
          </defs>
          <rect width="400" height="276" fill="url(#grid)" />
          <g fill="none" strokeWidth="24" strokeLinejoin="round">
            <path d="M-16 220 88 116 200 228 314 114 430 230" stroke="#8dd8bf" />
            <path d="M-16 182 88 78 200 190 314 76 430 192" stroke="#23837b" />
            <path d="M-16 144 88 40 200 152 314 38 430 154" stroke="#0d554f" />
          </g>
        </svg>
      </div>
      <div className={s.form}>
        <h1>{blocked ? '等待本机引导' : first ? '初始化管理员' : '登录'}</h1>
        {notice && <Alert showIcon type="info" title={notice} />}
        {error && <Alert showIcon type="error" title={error} />}
        {blocked ? <>
          <p>请在服务所在机器上停服并运行 <code>matrestra setup-code</code>，使用相同的数据目录和密钥文件。重新启动后，在 10 分钟内完成初始化。</p>
          <Button block type="primary" onClick={() => refresh()}>重新检查</Button>
        </> : <Form<Values> layout="vertical" requiredMark={false} onFinish={submit}>
          {first && <Form.Item label="一次性引导码" name="code" rules={[{ required: true, message: '请输入本机生成的引导码' }]}>
            <Input.Password autoComplete="one-time-code" prefix={<KeyOutlined />} placeholder="有效期 10 分钟" />
          </Form.Item>}
          <div className={first ? s.row : undefined}>
            <Form.Item label="空间标识" name="space" rules={[accountRule]}>
              <Input autoComplete="organization" placeholder={first ? '如 studio' : '输入空间标识，默认安装为 default'} maxLength={48} />
            </Form.Item>
            {first && <Form.Item label="空间名称" name="name" rules={[{ required: true, whitespace: true, message: '请填写空间名称' }]}>
              <Input maxLength={64} />
            </Form.Item>}
          </div>
          <div className={first ? s.row : undefined}>
            <Form.Item label="账号" name="handle" rules={[accountRule]}>
              <Input prefix={<UserOutlined />} autoComplete="username" placeholder="个人账号" maxLength={48} />
            </Form.Item>
            {first && <Form.Item label="姓名" name="displayName" rules={[{ required: true, whitespace: true, message: '请填写姓名' }]}>
              <Input autoComplete="name" maxLength={64} />
            </Form.Item>}
          </div>
          <Form.Item label="密码" name="password" rules={first ? secretRules : [{ required: true, message: '请输入密码' }]}>
            <Input.Password autoComplete={first ? 'new-password' : 'current-password'} prefix={<LockOutlined />}
              placeholder={first ? '至少 12 个字符' : '输入密码'} />
          </Form.Item>
          {first && <Form.Item label="初始业务权限" name="choice" rules={[{ required: true, message: '请明确选择是否授予业务权限' }]}>
            <Radio.Group>
              <Radio value="none">暂不授予</Radio>
              {setup.choices.includes('audit_viewer') && <Radio value="audit_viewer">审计查看员</Radio>}
            </Radio.Group>
          </Form.Item>}
          <Button loading={busy} type="primary" htmlType="submit" block icon={<ArrowRightOutlined aria-hidden="true" />} iconPlacement="end">
            {first ? '创建管理员' : '登录空间'}
          </Button>
        </Form>}
      </div>
    </div>
  </main>
}
