import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Alert, Button, Input, Select } from 'antd'
import { CopyOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons'
import type { Binding, Role, RoleChange } from '../../api/generated'
import { useDraft } from '../../patterns/useDraft'
import CopyableID from '../../patterns/CopyableID'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { scopeKey } from './scopeLabels'
import { ErrorPanel, statusName, useChange, useDirectory } from './shared'
import { delegation, holds } from './delegation'
import PermissionTree from './PermissionTree'
import InstanceList from './InstanceList'
import RoleReferences from './RoleReferences'
import { useGrantClock } from './useGrantClock'
import { useInstancePath } from './useInstancePath'
import layout from './instances.module.css'
import s from './access.module.css'

type Draft = { mode: 'create' | 'copy' | 'update'; name: string; permissions: string[]; state: string; original?: Role }

export default function Roles(props: Context) {
  const { data, error, reload } = useDirectory(props)
  const path = useInstancePath('role')
  const [draft, edit] = useState<Draft | undefined>(() => path.creating ?
    { mode: 'create', name: '', state: 'active', permissions: [] } : undefined)
  const editor = useRef<HTMLDivElement>(null)
  const editButton = useRef<HTMLButtonElement>(null)
  const copyButton = useRef<HTMLButtonElement>(null)
  const discard = useDraft(!!draft)
  const now = useGrantClock(data, props.account.member.id, 0, reload)
  const role = data?.roles.find(r => r.id === path.id)
  const hasRefs = props.account.permissions.includes('iam.bindings')
  const labels = { create: '新建角色', copy: '复制角色', update: '编辑角色' }
  const original = draft?.original
  const current = data?.roles.find(r => r.id === original?.id)
  const stale = original && original.revision !== current?.revision
  const keepingInactive = draft?.mode === 'update' && draft.state !== 'active' &&
    draft.permissions.length === original?.permissions.length && draft.permissions.every(id => original.permissions.includes(id))
  const point = (id: string) => data?.permissions.find(p => p.id === id)
  const locked = new Set(draft?.permissions.filter(id => keepingInactive ? !holds(point(id)) : !point(id)?.assignable))
  if (draft?.mode === 'update') for (const id of original?.permissions ?? []) if (!holds(point(id))) locked.add(id)
  const blocked = locked.size > 0 || draft?.permissions.some(id => point(id)?.requires.some(dep => !draft.permissions.includes(dep)))
  const active = draft?.permissions ?? role?.permissions ?? []

  const action = useChange(props, data, reload, id => {
    edit(undefined)
    path.open(id)
    window.scrollTo(0, 0)
  }, !!stale || !!blocked)
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const references = new Map<string, Binding[]>()
  if (hasRefs) for (const b of data.bindings) {
    if (b.revoked || b.endsAt && b.endsAt <= now) continue
    const list = references.get(b.roleId) ?? []
    list.push(b)
    references.set(b.roleId, list)
  }
  function start(mode: 'copy' | 'update', source: Role) {
    action.reset()
    edit({ mode, name: mode === 'update' ? source.name : '', state: mode === 'update' ? source.state : 'active',
      permissions: source.permissions, original: source })
    requestAnimationFrame(() => editor.current?.querySelector('input')?.focus())
  }
  function cancel() {
    action.reset()
    flushSync(() => edit(undefined))
    if (path.creating) path.list()
    else (draft?.mode === 'copy' ? copyButton : editButton).current?.focus()
  }
  function open(id: string) {
    const enter = () => {
      action.reset()
      edit(undefined)
      path.open(id)
      window.scrollTo(0, 0)
    }
    if (draft) discard(enter, '切换角色将丢失当前角色草稿。', '放弃并切换')
    else enter()
  }
  function prepare() {
    if (!data || !draft || action.checking || action.busy || !draft.name.trim()) return
    const { mode, name, permissions, state } = draft
    const change: RoleChange = { revision: data.revision }
    if (mode === 'create') change.create = { name: name.trim(), permissions }
    if (mode === 'copy' && original) change.copy = { id: original.id, revision: original.revision, name: name.trim() }
    if (mode === 'update' && original) change.update = { id: original.id, revision: original.revision, name: name.trim(), permissions, state }
    void action.preview(change, labels[mode])
  }

  return <div className={s.stack}>
    <PageHeader title="角色管理" description="选择角色查看权限和引用。新建或复制只保存角色定义，成员授权需单独办理。"
      actions={<div className={s.controls}>
        {path.targeted && !draft && <Button onClick={path.list}>全部角色</Button>}
        <Button type="primary" data-list-row="new-role" icon={<PlusOutlined aria-hidden="true" />} disabled={!!draft || action.busy || action.checking}
          onClick={path.start}>新建角色</Button>
      </div>} />
    <ErrorPanel error={error} reload={reload} />
    {action.feedback}
    {path.targeted && !role && !draft && !action.busy && !action.checking &&
      <Alert type="warning" showIcon title="角色不可用，请重新选择。" />}
    <div className={role || draft ? layout.withEditor : undefined}>
      <InstanceList label="角色" side={!!role || !!draft} items={data.roles} selected={role?.id} terms={r => [r.builtin, statusName[r.state] ?? '']}
        open={open} disabled={action.busy} summary={r => {
          const refs = references.get(r.id) ?? []
          const scopes = new Map(refs.flatMap(b => b.scopes.map(sc => [scopeKey(sc), sc] as const)))
          const first = scopes.values().next().value
          return <>
            <span className={s.head}><strong>{r.name}</strong><Status tone={r.state === 'active' ? 'success' : 'neutral'}>{statusName[r.state]}</Status></span>
            <span className={s.muted}>{r.builtin ? '内置' : '自定义'} · 修订 {r.revision} · {r.permissions.length} 项权限
              {hasRefs && ' · ' + new Set(refs.map(b => b.memberId)).size + ' 位成员'}</span>
            {hasRefs && <span className={s.muted}>{first ? data.scopeLabels.text(first, r.permissions) : '未分配范围'}{scopes.size > 1 && ' 等 ' + scopes.size + ' 个范围'}</span>}
          </>
        }} />
      {(role || draft) && <div ref={editor} className={s.stack}>
        <Panel title={draft ? labels[draft.mode] : role?.name} extra={!draft && role && role.state !== 'archived' && <div className={s.controls}>
          {role.builtin === 'installation_root' ? <span className={s.muted}>root 专属，随安装包更新</span> :
            <Button ref={copyButton} disabled={action.busy || action.checking} icon={<CopyOutlined aria-hidden="true" />} onClick={() => start('copy', role)}>复制</Button>}
          {!role.builtin && <Button ref={editButton} disabled={action.busy || action.checking} icon={<EditOutlined aria-hidden="true" />} onClick={() => start('update', role)}>编辑</Button>}
        </div>}>
          <div className={s.stack} inert={action.busy}>
            {!draft && role && (hasRefs ? <RoleReferences data={data} role={role} references={references.get(role.id) ?? []} /> :
              <div>角色修订 {role.revision} · <CopyableID value={role.id} label="复制角色编号" /></div>)}
            {!draft && role?.builtin && <Alert type="info" showIcon title={role.builtin === 'installation_root'
              ? '安装超级管理员为只读角色，仅供安装账号使用，不能复制或修改。'
              : '内置角色只读。如需调整权限，可复制为自定义角色。'} />}
            {draft && <>
              <label className={s.label}>角色名称<Input autoFocus={path.creating} aria-label="角色名称" maxLength={64} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
              {draft.mode === 'copy' && <Alert type="info" showIcon title={'复制自 ' + original?.name + '，保存后可单独编辑'} />}
              {draft.mode === 'update' && <label className={s.label}>角色状态
                <Select aria-label="角色状态" value={draft.state} onChange={state => edit({ ...draft, state })}
                  options={Object.entries(statusName).map(([value, label]) => ({ label, value }))} />
              </label>}
              {draft.state === 'archived' && <Alert type="warning" title="归档后无法重新启用" showIcon />}
              {stale && <Alert type="warning" showIcon title="原角色已更新，草稿已保留"
                description={current && <div>现有权限 · {current.permissions.join('、') || '无'}</div>}
                action={current && current.state !== 'archived' && <Button onClick={() => edit({ ...draft, original: current,
                  permissions: draft.mode === 'copy' ? current.permissions : draft.permissions })}>按新修订核对</Button>} />}
            </>}
            {draft && locked.size > 0 && <Alert type="warning" showIcon title="当前账号无法委派角色中的部分权限"
              description={<div className={s.id}>{[...locked].map(id => {
                const p = point(id)
                return <div key={id}>{id} {p ? 'v' + p.version + ' · ' + delegation(p) : '未安装'}</div>
              })}
                {draft.mode === 'update' && <div>修改角色时，原权限也会复核。请由具备相应委派资格的管理员处理。</div>}
              </div>} />}
            <PermissionTree key={draft?.mode ?? role?.id} data={data} selected={active}
              edit={draft && draft.mode !== 'copy' ? permissions => edit({ ...draft, permissions }) : undefined} />
            {draft && <div className={s.controls}>
              <Button type="primary" aria-busy={action.busy} disabled={action.busy || action.checking || !draft.name.trim()}
                onClick={prepare}>{draft.mode === 'update' ? '保存变更' : '保存角色'}</Button>
              <Button disabled={action.busy} onClick={cancel}>取消编辑</Button>
            </div>}
          </div>
        </Panel>
      </div>}
    </div>
    {action.review}
  </div>
}
