import { useCallback, useEffect, useState } from 'react'
import { Alert, Avatar, Button, Form, Input, Select } from 'antd'
import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import type { AddMember, Member } from '../../api/generated'
import { reason } from '../../api/client'
import EditorModal from '../../patterns/EditorModal'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { Rename, ResetPassword } from './Maintenance'
import { matchesMember } from './member'
import type { Context } from './Workspace'
import { accountRule, secretRules } from './rules'
import s from './account.module.css'

const kinds: Record<string, string> = { person: '人员', automation: '自动化账号', application: '应用', device: '接入设备' }

export default function Members({ client, account, refresh }: Context) {
  const [form] = Form.useForm<AddMember>()
  const kind = Form.useWatch('kind', form)
  const [members, setMembers] = useState<Member[]>()
  const [failed, setFailed] = useState(false)
  const { memory } = useNavigation()
  const [input, setInput] = useState(memory.filters?.keyword ?? '')
  useListPosition(memory, !!members, { keyword: input })
  const [create, setCreate] = useState(false)
  const [rename, setRename] = useState<Member>()
  const [reset, setReset] = useState<Member>()
  const [target, setTarget] = useState<Member>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const load = useCallback(async () => {
    setFailed(false)
    try { setMembers(await client.call('members', undefined)) }
    catch { if (!client.signal.aborted) setFailed(true) }
  }, [client])
  useEffect(() => { void load() }, [load])

  function close() {
    if (busy) return
    setCreate(false)
    setTarget(undefined)
    setError('')
  }

  async function commit(values?: AddMember) {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (target) await client.call('updateMember', { id: target.id, revision: target.revision, enabled: !target.enabled })
      else if (values) await client.call('addMember', { ...values, initialPassword: values.kind === 'person' ? values.initialPassword : '' })
      refresh()
    } catch (err) {
      if (!client.signal.aborted) { setBusy(false); setError(reason(err)) }
    }
  }

  const filtered = members?.filter(m => matchesMember(m, input))
  return <>
    <PageHeader title="成员管理" description={account.space.name + ' · 仅显示当前空间的成员'}
      actions={<Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={() => setCreate(true)}>添加成员</Button>} />
    <Panel title={'成员列表' + (filtered ? ' · ' + filtered.length : '')} extra={
      <Input allowClear aria-label="搜索成员" placeholder="搜索姓名或账号" prefix={<SearchOutlined />}
        className={s.search} value={input} onChange={e => setInput(e.target.value)} />
    }>
      {failed ? <LoadState state="error" retry={load} /> : !filtered ? <LoadState state="loading" />
        : !filtered.length ? <LoadState state="empty" /> : filtered.map(m =>
          <div key={m.id} role="group" aria-label={m.handle} data-list-row={m.id} className={s.member}>
            <div className={s.info}>
              <Avatar shape="square" size={40} style={{ color: '#08685e', background: '#e6f5f1', flexShrink: 0 }}>
                {Array.from(m.displayName)[0]}
              </Avatar>
              <div>
                <strong>{m.displayName}</strong>{m.id === account.member.id && <span className={s.muted}>（我）</span>}
                <div className={s.muted}>{m.handle}</div>
                {!m.installationRoot && m.id === account.member.id &&
                  <div className={s.muted}>禁用自己会中断访问，系统会保护最后一位管理员。</div>}
                <div className={s.memberLinks}>
                  {!m.installationRoot && <Button onClick={() => setRename(m)}>修改显示名称</Button>}
                  {m.canResetPassword && <Button onClick={() => setReset(m)}>重置密码</Button>}
                  {account.permissions.includes('iam.bindings') && <>
                    <PageLink to="grants" params={{ member: m.id }} label="查看授权" />
                    {m.enabled && <PageLink to="effective" params={{ member: m.id }} label="试算此成员" />}
                  </>}
                </div>
              </div>
            </div>
            <span className={s.muted}>{kinds[m.kind]}</span>
            <Status tone={m.enabled ? 'success' : 'danger'}>{m.enabled ? '已启用' : '已禁用'}</Status>
            {m.installationRoot ? <span className={s.muted}>安装账号</span> :
              <Button danger={m.enabled && m.id !== account.member.id} onClick={() => setTarget(m)}>
                {m.id === account.member.id ? '禁用自己' : m.enabled ? '禁用' : '启用'}
              </Button>}
          </div>)}
    </Panel>
    {rename && <Rename client={client} refresh={refresh} target={rename} close={() => setRename(undefined)} />}
    {reset && <ResetPassword client={client} refresh={refresh} target={reset} close={() => setReset(undefined)} />}
    <EditorModal width={520} open={create} destroyOnHidden title="添加成员" okText="添加" cancelText="取消" onCancel={close}
      confirmLoading={busy} onOk={() => form.submit()}>
      <Form<AddMember> form={form} layout="vertical" requiredMark={false} preserve={false} clearOnDestroy
        initialValues={{ kind: 'person' }} onFinish={values => void commit(values)}>
        <Form.Item name="kind" label="身份类型">
          <Select options={Object.entries(kinds).map(([value, label]) => ({ value, label }))} />
        </Form.Item>
        <Form.Item name="handle" label="账号" rules={[accountRule]}>
          <Input autoComplete="off" maxLength={48} />
        </Form.Item>
        <Form.Item name="displayName" label="显示名称" rules={[{ required: true, whitespace: true, message: '请填写显示名称' }]}>
          <Input maxLength={64} />
        </Form.Item>
        {kind === 'person' && <Form.Item name="initialPassword" label="临时密码" rules={secretRules}>
          <Input.Password autoComplete="new-password" placeholder="至少 12 个字符，首次登录须修改" />
        </Form.Item>}
        <Alert type="info" showIcon title="新成员没有业务权限" />
        {error && <Alert type="error" showIcon title={error} />}
      </Form>
    </EditorModal>
    <Review title={target?.enabled ? '禁用成员' : '启用成员'} action={target?.enabled ? '确认禁用' : '确认启用'}
      open={Boolean(target)} close={close} danger={target?.enabled ? '将立即撤销该成员在当前空间的会话' : undefined}
      disabled={busy} error={error} confirm={() => void commit()}>
      {target && <Details values={[['当前空间', account.space.name], ['成员', target.displayName], ['账号', target.handle]]} />}
    </Review>
  </>
}
