import { useState } from 'react'
import { Alert, Button, Input, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, Server, SSHStatus } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { TargetActions, type Tools } from './TargetActions'
import ServerProjectsButton from './ServerProjectsButton'
import { addresses } from './ServerCard'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import GroupChange, { type GroupPlan } from '../inventory/GroupChange'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

export type Membership = { group?: NodeGroup; ids?: string[]; append?: boolean; remove?: boolean }
type Groups = { groups: NodeGroup[]; manageable: Set<string>; manage: boolean; servers: Server[] }

export function GroupEditor({ client, servers, groups, manageable, draft, close, saved }: Groups & {
  client: Client
  draft: Membership
  close: () => void
  saved: (group: NodeGroup) => void
}) {
  const [request] = useState(newRequestId)
  const [name, rename] = useState(draft.group?.name ?? '')
  const [description, describe] = useState(draft.group?.description ?? '')
  const [ids, select] = useState(() => draft.group?.members.map(m => m.id) ?? draft.ids ?? [])
  const [plan, review] = useState<GroupPlan>()
  const { run, busy, error, clear } = useAction()
  const byId = new Map(servers.map(v => [v.id, v]))
  const [existing, current] = useState(draft.group)
  const original = new Map(existing?.members.map(v => [v.id, v]))
  const changed = name.trim() !== (existing?.name ?? '') || description.trim() !== (existing?.description ?? '') ||
    original.size !== ids.length || ids.some(id => !original.has(id))
  const invalid = !draft.remove && (draft.append && !existing || !changed || !name.trim() || ids.length > 500 ||
    ids.some(id => !manageable.has(id) || !byId.has(id)))
  useDraft(changed || busy)
  const save = () => void run(async () => {
    if (invalid) return
    const group: NodeGroup = {
      servers: true, id: existing?.id ?? '', revision: existing?.revision ?? 0, name: name.trim(), retired: !!draft.remove,
      description: description.trim(),
      members: draft.remove ? [] : ids.map(id => ({ id, revision: byId.get(id)!.revision, sceneRole: original.get(id)?.sceneRole ?? '' })),
    }
    const requestId = existing ? undefined : request
    const impact = await client.call('nodeGroupPreview', group)
    if (impact.requiresConfirmation) { review({ group, requestId, impact }); return }
    saved(await client.call('nodeGroupSave', { group, requestId, token: '' }))
  })
  if (plan) return <GroupChange client={client} nodes={byId} plan={plan}
    close={() => draft.remove ? close() : review(undefined)} saved={saved} />
  return <Modal open title={draft.remove ? '移除服务器分组' : draft.append ? '加入已有分组' : existing ? '编辑服务器分组' : '新建服务器分组'}
    confirmLoading={busy} onCancel={busy ? undefined : close} okText={draft.remove ? '核对移除范围' : '保存分组'}
    okButtonProps={{ disabled: invalid, danger: draft.remove }} cancelText="取消" onOk={save}>
    <div className={css.fields}>
      {error && <Alert type="error" title={error} />}
      {draft.append ? <>
        <div className={s.field}>已有分组
          <Select aria-label="已有分组" showSearch={{ optionFilterProp:'label' }} value={existing?.id}
            placeholder="选择要加入的服务器分组" disabled={busy}
            options={groups.filter(g => g.members.every(m => manageable.has(m.id))).map(g => ({ value:g.id, label:g.name + ' · ' + g.id }))}
            onChange={id => {
              const group = groups.find(g => g.id === id)
              current(group); clear(); rename(group?.name ?? ''); describe(group?.description ?? '')
              select([...new Set([...(group?.members.map(v => v.id) ?? []), ...(draft.ids ?? [])])])
            }} />
        </div>
        {existing && <div>保留原有 {original.size} 个成员和角色，本次新增 {ids.length-original.size} 个。</div>}
        {existing?.description && <div className={css.info}>{existing.description}</div>}
        {ids.length > 500 && <Alert type="warning" title="加入后超过 500 台，请减少所选服务器。" />}
      </> : draft.remove ? <span>将移除「{name}」及其分组关系，保留组内 {ids.length} 台服务器。</span> : <>
        <label className={s.field}>分组名称<Input value={name} autoFocus maxLength={80} aria-label="服务器分组名称"
          onChange={e => { clear(); rename(e.target.value) }} /></label>
        <label className={s.field}>分组说明<Input.TextArea value={description} maxLength={500} aria-label="服务器分组说明"
          placeholder="选填，记录用途、值班联系人或维护约定。请勿填写凭据。" autoSize={{ minRows: 2, maxRows: 5 }}
          onChange={e => { clear(); describe(e.target.value) }} /></label>
        {existing && <span className={s.muted}>修改名称或说明会更新分组修订，后续群体操作需重新冻结成员。</span>}
        <div className={s.field}>组内服务器 · {ids.length}
          <Select mode="multiple" aria-label="组内服务器" maxCount={500} showSearch={{ optionFilterProp: 'label' }}
            placeholder="按名称或地址查找，也可先创建空组" value={ids} onChange={v => { clear(); select(v) }}
            options={servers.filter(v => manageable.has(v.id)).map(v => ({
              value: v.id, label: [v.name, v.endpoints.find(e => e.transport === 'ssh')?.host].filter(Boolean).join(' · '),
            }))} />
        </div>
      </>}
    </div>
  </Modal>
}

export function ServerGroups({ client, groups, manageable, manage, servers, edit, tools, statusOf }: Groups & {
  client: Client
  tools: Tools; edit: (m: Membership) => void; statusOf: (v: Server) => SSHStatus | undefined
}) {
  const { navigate } = useNavigation()
  const [term, search] = useState('')
  const keyword = term.trim().toLowerCase()
  const byId = new Map(servers.map(v => [v.id, v]))
  const matches = groups.filter(g => !keyword || [g.id, g.name, g.description ?? ''].some(v => v.toLowerCase().includes(keyword)) ||
    g.members.some(m => {
      const v = byId.get(m.id)
      return v && [v.name, addresses(v), ...v.profile.tags].join(' ').toLowerCase().includes(keyword)
    }))
  return !groups.length ? <Alert type="info" showIcon title="暂无服务器分组"
    description={manage ? '可以先按环境或用途建组，也可以在清单勾选服务器后建组。' : '请向管理人员申请可见的服务器分组。'} /> :
    <>
    <div className={css.toolbar}>
      <Input allowClear className={css.search} aria-label="搜索服务器分组" placeholder="分组名称、说明、编号、成员、IP 或标签"
        value={term} onChange={e => search(e.target.value)} />
      <span className={s.muted}>{matches.length} 个分组</span>
    </div>
    {!matches.length && <Alert type="info" title="没有匹配的服务器分组" />}
    <div className={css.rows}>{matches.map(g => {
      const available = g.members.every(m => byId.get(m.id)?.revision === m.revision)
      const visible = available ? g.members.map(m => statusOf(byId.get(m.id)!)).filter((v): v is SSHStatus => !!v) : []
      const passed = visible.filter(v => v.state === 'trusted' && v.probeStatus === 'connected').length
      const issues = visible.filter(v => ['stale', 'credential_expired', 'changed'].includes(v.state) ||
        v.state === 'trusted' && v.probeStatus && v.probeStatus !== 'connected').length
      return <article className={css.card} key={g.id} aria-label={g.name}>
      <div className={css.title}><strong>{g.name}</strong><span>{g.members.length} 台</span></div>
      {g.description && <div className={css.info}>{g.description}</div>}
      {groups.some(other => g.id !== other.id && g.name === other.name) && <div className={css.info}>分组编号 {g.id}</div>}
      {!!visible.length && <div className={css.actions}>
        <Tag color="green">上次测试通过 {passed}</Tag><Tag color={issues ? 'orange' : 'default'}>需检查 {issues}</Tag>
        <span className={s.muted}>可见接入 {visible.length} 台</span>
      </div>}
      {!available && <span className={s.muted}>分组成员已变化，请刷新后操作。</span>}
      <div className={css.actions}>
        {g.members.slice(0, 8).map(v => <Button key={v.id} size="small" className={css.member} disabled={!byId.has(v.id)}
          onClick={() => navigate('/console/servers?' + new URLSearchParams({ server: v.id }))}>{byId.get(v.id)?.name ?? '待刷新'}</Button>)}
        {g.members.length > 8 && <span>另有 {g.members.length - 8} 台</span>}
        {!g.members.length && <span className={s.muted}>可在编辑分组时选择服务器</span>}
      </div>
      <footer className={css.actions}>
        <PageLink to="servers" params={{ group: g.id }} label="查看成员" />
        {available && !!g.members.length && <ServerProjectsButton client={client} account={tools.account} subject={g} />}
        {available && <TargetActions tools={tools} group={g} ids={g.members.map(m => m.id)} />}
        {manage && g.members.every(m => manageable.has(m.id)) && <>
          <Button onClick={() => edit({ group: g })}>编辑分组</Button>
          <Button danger type="text" onClick={() => edit({ group: g, remove: true })}>移除</Button>
        </>}
      </footer>
    </article>})}</div>
    </>
}
