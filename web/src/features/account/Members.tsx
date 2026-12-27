import { useState } from 'react'
import { Alert, Avatar, Button, Form, Input, Select } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { AddMember, Member } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import EditorModal from '../../patterns/EditorModal'
import { LoadState, PageHeader, Panel } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { Rename, ResetPassword } from './Maintenance'
import { useDirectoryContext, useDirectoryPage } from './directoryPage'
import MemberAccess from './MemberAccess'
import MemberState from './MemberState'
import { canInspect, matchesMember } from './member'
import type { Context } from './Workspace'
import { accountRule, secretRules } from './rules'
import s from './account.module.css'

const kinds: Record<string, string> = { person: '人员', automation: '自动化账号', application: '应用', device: '接入设备' }

function AddPerson({ client, refresh, close }: Context & { close: () => void }) {
  const [form] = Form.useForm<AddMember>()
  const kind = Form.useWatch('kind', form)
  const { run, error, busy } = useAction()
  function commit(values: AddMember) {
    void run(async () => {
      await client.call('addMember', { ...values, initialPassword: values.kind === 'person' ? values.initialPassword : '' })
      close()
      refresh('已添加成员，尚未分配业务权限')
    })
  }
  return (
    <EditorModal width={520} open destroyOnHidden title="添加成员" okText="添加" cancelText="取消" onCancel={close}
      confirmLoading={busy} onOk={() => form.submit()}>
      <Form<AddMember> form={form} layout="vertical" requiredMark={false} preserve={false} clearOnDestroy
        initialValues={{ kind: 'person' }} onFinish={commit}>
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
  )
}

type Person = Context & { member: Member }

function Identity({ account, member }: Person) {
  return <div className={s.info}>
    <Avatar shape="square" size={40} style={{ color: '#08685e', background: '#e6f5f1', flexShrink: 0 }}>
      {Array.from(member.displayName)[0]}
    </Avatar>
    <div>
      <strong>{member.displayName}</strong>{member.id === account.member.id && <span className={s.muted}>（我）</span>}
      <div className={s.muted}>{member.handle}</div>
      {member.installationRoot && <span className={s.muted}>安装账号</span>}
    </div>
  </div>
}

function Links({ member }: Person) {
  const params = { member: member.id }
  return <>
    <PageLink to="grants" params={params} label="查看授权" />
    {canInspect(member) && <PageLink to="effective" params={params} label="试算此成员" />}
  </>
}

function MemberList({ members, ...props }: Context & { members?: Member[] }) {
  const [create, open] = useState(false)
  const { rows, total, input, pages } = useDirectoryPage(members, '成员', '姓名、账号或完整编号', matchesMember)
  const space = props.account.space
  return <>
    <PageHeader title="成员管理" description={space.name + ' · ' + space.slug + ' · 仅显示当前空间的成员'}
      actions={<Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={() => open(true)}>添加成员</Button>} />
    <Panel title={'成员列表' + (total === undefined ? '' : ' · ' + total)} extra={input}>
      {!rows ? <LoadState state="loading" /> : !rows.length ? <LoadState state="empty" /> : rows.map(m =>
        <div key={m.id} role="group" aria-label={m.handle} data-list-row={m.id} className={s.member}>
          <Identity {...props} member={m} />
          <span className={s.muted}>{kinds[m.kind]}</span>
          <MemberState member={m} />
          <div className={s.memberLinks}>
            <PageLink to="members" params={{ member: m.id }} label="查看成员" />
            <Links {...props} member={m} />
          </div>
        </div>)}
      {pages}
    </Panel>
    {create && <AddPerson {...props} close={() => open(false)} />}
  </>
}

function Profile(props: Person) {
  const { client, refresh, account, member: m } = props
  const [edit, select] = useState<'name' | 'password' | 'status'>()
  const { busy, run, error, clear } = useAction()
  const own = m.id === account.member.id
  const space = account.space
  const location = space.name + ' · ' + space.slug
  function close() {
    if (!busy) { select(undefined); clear() }
  }
  async function update() {
    await client.call('updateMember', { id: m.id, revision: m.revision, enabled: !m.enabled })
    select(undefined)
    refresh(m.enabled ? '已禁用成员' : '已启用成员')
  }
  return <>
    <Panel title={location} extra={<MemberState member={m} />}>
      <div role="group" aria-label={m.handle} data-list-row={m.id} className={s.stack}>
        <Identity {...props} />
        {m.enabled && m.passwordChangeRequired && <Alert type="info" title="等待成员修改临时密码，完成后才能试算权限" />}
        <div>{kinds[m.kind]} · 成员编号 <CopyableID value={m.id} label="复制成员编号" /></div>
        <div className={s.memberLinks}>
          <PageLink to="spaces" params={{ space: space.id }} label="所属空间" />
          <Links {...props} />
          <PageLink to="delegation" params={{ member: m.id }} label="查看委派上限" />
          {own && <PageLink to="security" label="管理我的会话" />}
        </div>
        {!m.installationRoot && <>
          <div className={s.memberLinks}>
            <Button onClick={() => select('name')}>修改显示名称</Button>
            {m.canResetPassword && <Button onClick={() => select('password')}>重置密码</Button>}
            <Button danger={m.enabled && !own} onClick={() => select('status')}>
              {own ? '禁用自己' : m.enabled ? '禁用' : '启用'}
            </Button>
          </div>
          {own && <span className={s.muted}>禁用自己会中断访问，系统会保护最后一位管理员。</span>}
        </>}
      </div>
    </Panel>
    <MemberAccess {...props} />
    {edit === 'name' && <Rename client={client} refresh={refresh} target={m} close={close} />}
    {edit === 'password' && m.canResetPassword && <ResetPassword client={client} refresh={refresh} space={space} target={m} close={close} />}
    <Review title={m.enabled ? '禁用成员' : '启用成员'} action={m.enabled ? '确认禁用' : '确认启用'}
      open={edit === 'status'} close={close} danger={m.enabled ? '将立即撤销该成员在当前空间的会话' : undefined}
      disabled={busy} error={error} confirm={() => void run(update)}>
      <Details values={[['当前空间', location], ['成员', m.displayName], ['账号', m.handle], ['成员编号', m.id]]} />
      {!m.enabled && <span>重新启用后，仍在有效期内的授权可继续使用。原会话不会恢复。</span>}
    </Review>
  </>
}

export default function Members(context: Context) {
  const props = useDirectoryContext(context)
  const { params } = useNavigation()
  const ids = params.getAll('member')
  const { client, account, reconnect, accessCheck } = props
  // A write and its delayed event can report the same revision twice.
  // A changed revision, authority or connection must invalidate the profile.
  const scope = [account.viewKey, account.revision, reconnect, ...account.permissions].join('/')
  const { data, error, reload } = useRead(client, 'members', true, scope, accessCheck)
  if (error) return <LoadState state="error" retry={reload} />
  if (!ids.length) return <MemberList {...props} members={data} />
  const member = ids.length === 1 && data?.find(m => m.id === ids[0])
  return <>
    <PageHeader title="成员详情" description="请核对空间、账号和成员编号，再查看授权或维护账号。"
      actions={<PageLink to="members" label="查看全部成员" />} />
    {!data ? <LoadState state="loading" /> : member ? <Profile {...props} member={member} /> :
      <Alert type="warning" title="该成员不可用，请重新选择" />}
  </>
}
