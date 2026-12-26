import { useState } from 'react'
import { Alert, Form, Button, Input } from 'antd'
import { PageHeader, Panel, Status } from '../../ui'
import { Rename } from './Maintenance'
import type { CreateSpace, Space } from '../../api/generated'
import { reason } from '../../api/client'
import type { Context } from './Workspace'
import { accountRule } from './rules'
import s from './account.module.css'

export default function Spaces({ account, client, refresh }: Context) {
  const [target, rename] = useState<Space>()
  const [form] = Form.useForm<CreateSpace>()
  const slug = Form.useWatch('slug', form)
  const name = Form.useWatch('name', form)
  const ready = accountRule.pattern.test(slug ?? '') && !!name?.trim()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function create(input: CreateSpace) {
    setBusy(true)
    setError('')
    try {
      await client.call('createSpace', input)
      refresh()
    } catch (err) {
      if (!client.signal.aborted) { setError(reason(err)); setBusy(false) }
    }
  }
  return <>
    <PageHeader title="空间管理" description="创建后可在顶部切换空间。不同空间独立管理成员和授权。" />
    <div className={s.columns}>
      <Panel title="创建空间">
        <div className={s.stack}>
          {error && <Alert type="error" showIcon title={error} />}
          <Form<CreateSpace> form={form} layout="vertical" requiredMark={false} onFinish={create}>
            <Form.Item label="空间标识" name="slug" rules={[accountRule]}><Input maxLength={48} /></Form.Item>
            <Form.Item label="空间名称" name="name" rules={[{ required: true, whitespace: true, message: '请填写空间名称' }]}>
              <Input maxLength={64} />
            </Form.Item>
            <Button htmlType="submit" type="primary" disabled={!ready} loading={busy}>创建空间</Button>
          </Form>
        </div>
      </Panel>
      <Panel title="我的空间">
        {account.spaces.map(space => <div key={space.id} role="group" aria-label={space.slug} className={s.item}>
          <div><strong>{space.name}</strong><div className={s.muted}>{space.slug}</div></div>
          {space.id === account.space.id && <Status tone="success">当前空间</Status>}
          <Button onClick={() => rename(space)}>重命名</Button>
        </div>)}
      </Panel>
    </div>
    {target && <Rename client={client} refresh={refresh} target={target} close={() => rename(undefined)} />}
  </>
}
