import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Alert, Button } from 'antd'
import { Failure, reason } from '../../api/client'
import { shortID } from '../../patterns/identifier'
import type { Authorization, ChangeImpact, Member, PermissionTarget, RoleChange } from '../../api/generated'
import { Details, Review } from '../../patterns/Review'
import type { Context } from '../account/Workspace'
import CopyableID from '../../patterns/CopyableID'
import { ScopeList } from './ScopeDetails'
import { ScopeLabels } from './scopeLabels'
import { changeBasis } from './reviewBasis'

export { scopeName } from './scopeLabels'
export type Directory = Authorization & {
  members: Member[]
  scopeLabels: ScopeLabels
  state: 'checking' | 'ready' | 'failed'
}
export const whole = { project: '*', environment: '*', node: '*', object: '*' }
// Use only the display name supplied for this viewer, never a name
// inferred from another record, module or the inspected member.
export function objectScope({ id, scope }: PermissionTarget) {
  const parts = [scope.project, scope.environment, scope.node, scope.object]
  if (!parts.includes(id) && shortID(id) !== id) parts.push(id)
  return [...new Set(parts)].map(shortID).join(' / ')
}
export const deadline = (time: number) => time ? new Date(time).toLocaleString('zh-CN', { hour12: false }) : '长期'
export const who = (data: Directory, id: string) => data.members.find(m => m.id === id)?.displayName ?? id
export const roleName = (data: Directory, id: string) => data.roles.find(r => r.id === id)?.name ?? id
export const pointName = (data: Directory, id: string) => data.permissions.find(p => p.id === id)?.label ?? id
export const statusName: Record<string, string> = { active: '已启用', disabled: '已停用', archived: '已归档' }

export function useDirectory({ client, account, generation, reconnect, accessCheck }: Context) {
  const [snapshot, set] = useState<{ client: Context['client']; version: string; data: Directory }>()
  const version = [account.revision, generation, reconnect, accessCheck].join('/')
  const [request, setRequest] = useState<{ version: string; error?: string }>()
  const error = request?.version === version ? request.error ?? '' : ''
  const ticket = useRef(0)
  const members = account.permissions.includes('iam.members')
  // Changes to access must hide stale names immediately, including when
  // the replacement request fails. Keep the editor and its ID-only draft.
  const data = useMemo<Directory | undefined>(() => {
    if (!snapshot || snapshot.client !== client) return
    if (!request && snapshot.version === version) return snapshot.data
    const targets = snapshot.data.targets.map(t => ({ ...t, name: undefined }))
    return { ...snapshot.data, state: error ? 'failed' : 'checking',
      members: members ? snapshot.data.members : [], targets, scopeLabels: new ScopeLabels(targets) }
  }, [client, snapshot, version, request, error, members])
  const reload = useCallback(async () => {
    const id = ++ticket.current
    setRequest({ version })
    try {
      const [result, list] = await Promise.all([client.call('authorization', undefined),
        members ? client.call('members', undefined) : Promise.resolve([])])
      if (ticket.current !== id) return
      set({ client, version, data: { ...result, state: 'ready', members: list, scopeLabels: new ScopeLabels(result.targets) } })
      setRequest(undefined)
    } catch (err) {
      if (ticket.current === id && !client.signal.aborted) setRequest({ version, error: reason(err) })
    }
  }, [client, members, version])
  useEffect(() => {
    void reload()
    return () => { ticket.current++ }
  }, [reload])
  return { data, error, reload }
}

export function DirectoryCheck({ data, reload }: { data: Directory; reload: () => void }) {
  if (data.state === 'checking') return <Alert showIcon type="info" role="status" title="正在核对权限目录，请稍候再确认。" />
  if (data.state === 'failed') return <Alert showIcon type="error" title="权限目录读取失败，请重试或取消。"
    action={<Button onClick={reload}>重试核对</Button>} />
  return null
}

type Change = { change: RoleChange; impact: ChangeImpact; label: string; basis: string }
export function useChange({ client }: Context, data: Directory | undefined, reload: () => Promise<void>, onSaved: (id: string) => void) {
  const trigger = useRef<HTMLElement | null>(null)
  const [prepared, set] = useState<Change>()
  const [busy, pending] = useState(false)
  const [error, fail] = useState('')
  const [success, notice] = useState('')
  const handle = (err: unknown) => {
    if (!client.signal.aborted) {
      fail(reason(err))
      if (err instanceof Failure && err.status === 409) void reload()
    }
  }
  async function preview(change: RoleChange, label: string) {
    if (busy || data?.state !== 'ready') return
    trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    pending(true)
    fail('')
    notice('')
    try {
      const impact = await client.call('previewChange', change)
      set({ change, impact, label, basis: changeBasis(data, change, impact) })
    } catch (err) { handle(err) } finally { pending(false) }
  }
  async function commit() {
    if (!prepared || blocked) return
    const { change, impact, label } = prepared
    pending(true)
    fail('')
    try {
      const { token, expiresAt } = impact
      const confirmation = { spaceRevision: change.revision, token, expiresAt }
      let id: string
      if (change.createGroup) {
        id = (await client.call('createGroup', { ...change.createGroup, confirmation })).id
      } else if (change.updateGroup) {
        id = (await client.call('updateGroup', { ...change.updateGroup, confirmation })).id
      } else {
        id = (await client.call('applyChange', { change, token, expiresAt })).roleId
      }
      set(undefined)
      notice(label + '已完成' + (change.createGroup || change.updateGroup ? '，已记录审计。' : ''))
      onSaved(id)
      await reload()
    } catch (err) { handle(err) } finally { pending(false) }
  }
  function cancel() {
    if (busy) return
    set(undefined)
    requestAnimationFrame(() => trigger.current?.focus())
  }
  function reset() { set(undefined); fail(''); notice('') }
  const { impact, change } = prepared ?? {}
  const stale = prepared && data?.state === 'ready' &&
    (data.revision !== prepared.change.revision || prepared.basis !== changeBasis(data, prepared.change, prepared.impact))
  const blocked = busy || data?.state !== 'ready' || !!stale || !!error
  const withdrawal = data?.bindings.find(b => b.id === change?.withdraw?.id)
  const group = change?.createGroup ?? data?.groups.find(g => g.id === change?.updateGroup?.id)
  const next = change?.createGroup ?? change?.updateGroup
  const before = change?.updateGroup && group
  const names = (members: string[]) => members.map(id => {
    const m = data?.members.find(v => v.id === id)
    return m ? m.displayName + ' · ' + m.handle : id
  }).join('、') || '无'
  const bindings = (ids: string[]) => !ids.length || !data ? '无' : ids.map(id => {
    const b = data.bindings.find(v => v.id === id)
    if (!b) return <CopyableID key={id} value={id} label="复制授权编号" />
    const origin = b.groupId ? '组授权 · ' + (data.groups.find(g => g.id === b.groupId)?.name ?? shortID(b.groupId)) : '直接授权'
    return <section key={id}>
      <strong>{names([b.memberId])} · {roleName(data, b.roleId)}</strong>
      <br />{origin} · {deadline(b.endsAt)} · <CopyableID value={id} label="复制授权编号" />
      <ScopeList data={data} roleId={b.roleId} scopes={b.scopes} />
    </section>
  })
  type Row = [string, ReactNode]
  const groupRows: Row[] = group && next && data ? [
    ['授权组', group.name + ' · 角色 v' + group.roleRevision],
    ['新增成员', names(next.memberIds.filter(id => !before?.memberIds.includes(id)))],
    ['移除成员', names(before?.memberIds.filter(id => !next.memberIds.includes(id)) ?? [])],
    ['提交后成员', names(next.memberIds)],
    ...(before ? [['原范围', <ScopeList data={data} roleId={group.roleId} scopes={before.scopes} />]] as Row[] : []),
    ['提交后范围', <ScopeList data={data} roleId={group.roleId} scopes={next.scopes} />],
    ['有效期', (group.startsAt ? deadline(group.startsAt) : '立即') + ' 至 ' + deadline(group.endsAt)],
  ] : []
  const effect = change?.grant ? '直接授权将角色权限授予所选成员，受下列范围与有效期限制。' :
    group ? '组授权按成员分别生效。调整组成员和范围不改变直接授权。' :
    withdrawal ? (withdrawal.groupId ? '仅撤回该成员的这条组授权。' : '仅撤回这条直接授权。') + '其他保留授权仍可能提供相同权限。' : ''
  const review = prepared && impact && data && change && <Review open title={prepared.label + ' · 核对影响'}
    action="确认提交" close={cancel} confirm={() => void commit()}
    disabled={blocked} error={stale ? '授权记录已更新，请取消并重新预览。草稿已保留。' : error}
    danger={impact.removed.length || impact.reviews.length || change.withdraw ? '变更可能使在途操作失效' :
      impact.added.some(id => data.permissions.some(p => p.id === id && p.risk === 'high')) ? '本次变更包含高风险权限' : undefined}>
    <DirectoryCheck data={data} reload={reload} />
    {effect && <span>{effect}</span>}
    <Details values={[
      ['角色', change.create?.name ?? change.copy?.name ?? change.update?.name ??
        roleName(data, group?.roleId ?? change.grant?.roleId ?? withdrawal?.roleId ?? '')],
      ...groupRows,
      ['新增权限', impact.added.map(p => pointName(data, p)).join('、') || '无'],
      ['移除权限', impact.removed.map(p => pointName(data, p)).join('、') || '无'],
      ['涉及成员', names(impact.members)],
      ...(change.grant ? [['授权范围', <ScopeList data={data} roleId={change.grant.roleId} scopes={change.grant.scopes} />],
        ['有效期', (change.grant.startsAt ? deadline(change.grant.startsAt) : '立即') + ' 至 ' + deadline(change.grant.endsAt)]] as Row[] : []),
      [change.withdraw ? '撤回记录' : '受影响授权', bindings(change.withdraw ? [change.withdraw.id] : impact.affected)],
      ['其他保留授权', bindings(impact.remaining)],
      ['需复核审批', impact.reviews.map(r => r.module + ' / ' + r.id).join('、') || '无'],
      ['确认有效至', deadline(impact.expiresAt)],
    ]} />
  </Review>
  const feedback = !prepared && error ? <Alert type="error" showIcon title={error} />
    : success ? <Alert showIcon type="success" title={success} closable onClose={reset} /> : null
  return { preview, busy, checking: data?.state !== 'ready', feedback, review, reset }
}

export function ErrorPanel({ error, reload }: { error: string; reload: () => void }) {
  return error && <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} />
}
