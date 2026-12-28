import { useState } from 'react'
import { Alert, Form, Button, Input } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import CopyableID from '../../patterns/CopyableID'
import EditorModal from '../../patterns/EditorModal'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import type { CreateSpace, Space } from '../../api/generated'
import { Rename } from './Maintenance'
import SpaceControls from './SpaceLifecycle'
import { useDirectoryContext, useDirectoryPage } from './directoryPage'
import MemberState from './MemberState'
import { matchesMember } from './member'
import type { Context } from './Workspace'
import { accountRule } from './rules'
import s from './account.module.css'

function NewSpace({ client, refresh, close }: Context & { close: () => void }) {
  const [form] = Form.useForm<CreateSpace>()
  const slug = Form.useWatch('slug', form)
  const name = Form.useWatch('name', form)
  const ready = accountRule.pattern.test(slug ?? '') && !!name?.trim()
  const { busy, error, run } = useAction()
  function create(input: CreateSpace) {
    if (!ready) return
    void run(async () => {
      await client.call('createSpace', { ...input, name: input.name.trim() })
      close()
      refresh('空间已创建，当前空间未切换')
    })
  }
  return <EditorModal title="新建空间" width={500} okText="创建空间" confirmLoading={busy}
    okButtonProps={{ disabled: !ready }} onCancel={close} onOk={() => form.submit()}>
    <Form<CreateSpace> form={form} layout="vertical" requiredMark={false} onFinish={create}>
      <Form.Item label="空间标识" name="slug" rules={[accountRule]}><Input maxLength={48} /></Form.Item>
      <Form.Item label="空间名称" name="name" rules={[{ required: true, whitespace: true, message: '请填写空间名称' }]}>
        <Input maxLength={64} />
      </Form.Item>
      <div className={s.muted}>成员和授权独立管理。创建后仍停留在当前空间。</div>
      {error && <Alert type="error" showIcon title={error} />}
    </Form>
  </EditorModal>
}

function SpaceList(props: Context) {
  const { account, client, refresh } = props
  const [create, open] = useState(false)
  const [target, rename] = useState<Space>()
  const writable = !account.spaceState || account.spaceState === 'active'
  const { rows, total, input, pages } = useDirectoryPage(account.spaces, '空间', '名称、标识或完整编号',
    (v, q) => (v.name + ' ' + v.slug).toLowerCase().includes(q.trim().toLowerCase()) || v.id === q.trim())
  return <>
    <PageHeader title="空间管理" description="仅列出你可以进入的空间。查看详情不会切换当前空间。"
      actions={writable && <Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={() => open(true)}>新建空间</Button>} />
    <Panel title={'我的空间 · ' + total} extra={input}>
      {!rows?.length ? <LoadState state="empty" /> : rows.map(space =>
        <div key={space.id} role="group" aria-label={space.slug} className={s.item} data-list-row={space.id}>
          <div><strong>{space.name}</strong><div className={s.muted}>{space.slug}</div></div>
          {space.id === account.space.id ? <Status tone="success">当前空间</Status> : <Status>可切换</Status>}
          <div className={s.memberLinks}>
            <PageLink to="spaces" label="查看空间" params={{ space: space.id }} />
            {writable && space.id === account.space.id && <Button onClick={() => rename(space)}>重命名</Button>}
          </div>
        </div>)}
      {pages}
    </Panel>
    {create && <NewSpace {...props} close={() => open(false)} />}
    {target && <Rename client={client} refresh={refresh} target={target} close={() => rename(undefined)} />}
  </>
}

function SpaceView({ client, account, refresh, space, accessCheck, reconnect }: Context & { space: Space }) {
  const [editing, rename] = useState(false)
  const { switchSpace } = useNavigation()
  const scope = [account.viewKey, account.revision, accessCheck, reconnect].join('/')
  const { data, error, denied, reload } = useQuery(client, 'spaceDetail', { id: space.id }, true, scope)
  const lifecycle = useQuery(client, 'spaceLifecycle', { id: space.id }, !!data?.canRename, scope)
  const writable = (!account.spaceState || account.spaceState === 'active') &&
    (lifecycle.data?.state === 'active' || lifecycle.denied)
  const active = account.space.id === space.id
  const { rows, total, input, pages } = useDirectoryPage(data?.members, '空间成员', '姓名、账号或完整编号', matchesMember)
  if (denied) return <Alert type="warning" title="该空间不可用，请重新选择" />
  if (!data) return <LoadState state={error ? 'error' : 'loading'} retry={reload} />
  return <>
    <Panel title={data.space.name + ' · ' + data.space.slug} extra={
      active ? <Status tone="success">当前空间</Status> : <Status>可切换</Status>}>
      <div className={s.stack}>
        <div>空间编号 <CopyableID value={space.id} label="复制空间编号" /></div>
        <div>当前空间为 {account.space.name} · {account.space.slug}。
          {!active && '这里只查看目标空间。切换后将回到工作台，成员和权限按新空间重新载入。'}</div>
        <div className={s.memberLinks}>
          {data.canRename && writable && <Button onClick={() => rename(true)}>重命名</Button>}
          {active ? <PageLink to="members" label="管理成员" /> : switchSpace &&
            <Button type="primary" onClick={() => switchSpace(space.id)}>切换到此空间</Button>}
          <Button onClick={() => { reload(); lifecycle.reload() }}>刷新详情</Button>
        </div>
      </div>
    </Panel>
    {data.canRename && !lifecycle.denied && <SpaceControls key={space.id + scope} client={client} refresh={refresh}
      space={data.space} value={lifecycle.data} error={lifecycle.error} reload={lifecycle.reload} />}
    {data.canListMembers ? <Panel title={'空间成员 · ' + total} extra={input}>
      {!rows?.length ? <LoadState state="empty" /> : rows.map(m =>
        <div key={m.id} role="group" aria-label={m.handle} data-list-row={m.id} className={s.item}>
          <div><strong>{m.displayName}</strong><div className={s.muted}>{m.handle}</div></div>
          <MemberState member={m} />
          {active && <PageLink to="members" label="查看成员" params={{ member: m.id }} />}
        </div>)}
      {pages}
    </Panel> : <Alert type="info" title="当前权限不能查看此空间的成员目录" />}
    {editing && data.canRename && writable && <Rename client={client} refresh={refresh} target={data.space} close={() => rename(false)} />}
  </>
}

export default function Spaces(context: Context) {
  const props = useDirectoryContext(context)
  const { params } = useNavigation()
  const ids = params.getAll('space')
  if (!ids.length) return <SpaceList {...props} />
  const space = ids.length === 1 && props.account.spaces.find(v => v.id === ids[0])
  return <>
    <PageHeader title="空间详情" description="管理目标由空间标识和编号共同区分。"
      actions={<PageLink to="spaces" label="查看全部空间" />} />
    {space ? <SpaceView {...props} space={space} /> : <Alert type="warning" title="该空间不可用，请重新选择" />}
  </>
}
