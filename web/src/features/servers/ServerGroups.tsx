import { useState } from 'react'
import { Alert, Button, Input, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, Server } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { PageLink } from '../../patterns/Navigation'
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
  const [ids, select] = useState(() => draft.group?.members.map(m => m.id) ?? draft.ids ?? [])
  const [plan, review] = useState<GroupPlan>()
  const { run, busy, error, clear } = useAction()
  const byId = new Map(servers.map(v => [v.id, v]))
  const [existing, current] = useState(draft.group)
  const original = new Map(existing?.members.map(v => [v.id, v]))
  const changed = name.trim() !== (existing?.name ?? '') || original.size !== ids.length || ids.some(id => !original.has(id))
  const invalid = !draft.remove && (draft.append && !existing || !changed || !name.trim() || ids.some(id => !manageable.has(id) || !byId.has(id)))
  useDraft(changed || busy)
  const save = () => void run(async () => {
    if (invalid) return
    const group: NodeGroup = {
      servers: true, id: existing?.id ?? '', revision: existing?.revision ?? 0, name: name.trim(), retired: !!draft.remove,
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
              current(group); clear(); rename(group?.name ?? '')
              select([...new Set([...(group?.members.map(v => v.id) ?? []), ...(draft.ids ?? [])])])
            }} />
        </div>
        {existing && <div>保留原有 {original.size} 个成员和角色，本次新增 {ids.length-original.size} 个。</div>}
      </> : draft.remove ? <span>将移除「{name}」及其分组关系，保留组内 {ids.length} 台服务器。</span> : <>
        <label className={s.field}>分组名称<Input value={name} autoFocus maxLength={80} aria-label="服务器分组名称"
          onChange={e => { clear(); rename(e.target.value) }} /></label>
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

export function ServerGroups({ groups, manageable, manage, servers, edit, inspect }: Groups & { inspect?: boolean; edit: (m: Membership) => void }) {
  const byId = new Map(servers.map(v => [v.id, v]))
  return !groups.length ? <Alert type="info" showIcon title="暂无服务器分组"
    description={manage ? '可以先按环境或用途建组，也可以在清单勾选服务器后建组。' : '请向管理人员申请可见的服务器分组。'} /> :
    <div className={css.rows}>{groups.map(g => <article className={css.card} key={g.id}>
      <div className={css.title}><strong>{g.name}</strong><span>{g.members.length} 台</span></div>
      <div className={css.actions}>
        {g.members.slice(0, 8).map(v => <Tag className={css.tag} key={v.id}>{byId.get(v.id)?.name ?? '待刷新'}</Tag>)}
        {g.members.length > 8 && <span>另有 {g.members.length - 8} 台</span>}
        {!g.members.length && <span className={s.muted}>可在编辑分组时选择服务器</span>}
      </div>
      <footer className={css.actions}>
        <PageLink to="servers" params={{ group: g.id }} label="查看成员" />
        {inspect && !!g.members.length && g.members.length <= 32 &&
          <PageLink to="servers" params={{ group: g.id, view: 'compare' }} label="分组巡检" />}
        {!!g.members.length && <PageLink to="ops" params={{ group: g.id, kind: 'command' }} label="群体控制" />}
        {manage && g.members.every(m => manageable.has(m.id)) && <>
          <Button onClick={() => edit({ group: g })}>编辑分组</Button>
          <Button danger type="text" onClick={() => edit({ group: g, remove: true })}>移除</Button>
        </>}
      </footer>
    </article>)}</div>
}
