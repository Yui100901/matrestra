import { useCallback, useEffect, useRef, useState } from 'react'
import { Alert, Button } from 'antd'
import { Failure, reason } from '../../api/client'
import { shortID } from '../../patterns/identifier'
import type { Authorization, ChangeImpact, Member, PermissionTarget, RoleChange, Scope } from '../../api/generated'
import { Details, Review } from '../../patterns/Review'
import type { Context } from '../account/Workspace'

export type Directory = Authorization & { members: Member[] }
export const whole = { project: '*', environment: '*', node: '*', object: '*' }
export const scopeName = (sc: Scope) => Object.values(sc).every(v => v === '*') ? '全空间' :
  [sc.project, sc.environment, sc.node, sc.object].join(' / ')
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

export function useDirectory({ client, account, generation }: Context) {
  const [data, set] = useState<Directory>()
  const [error, setError] = useState('')
  const ticket = useRef(0)
  const members = account.permissions.includes('iam.members')
  const reload = useCallback(async () => {
    const id = ++ticket.current
    try {
      const [result, list] = await Promise.all([client.call('authorization', undefined),
        members ? client.call('members', undefined) : Promise.resolve([])])
      if (ticket.current !== id) return
      set({ ...result, members: list })
      setError('')
    } catch (err) {
      if (ticket.current === id && !client.signal.aborted) setError(reason(err))
    }
  }, [client, members])
  useEffect(() => {
    void reload()
    return () => { ticket.current++ }
  }, [reload, account.revision, generation])
  return { data, error, reload }
}

type Change = { change: RoleChange; impact: ChangeImpact; label: string }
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
    if (busy) return
    trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    pending(true)
    fail('')
    notice('')
    try {
      const impact = await client.call('previewChange', change)
      set({ change, impact, label })
    } catch (err) { handle(err) } finally { pending(false) }
  }
  async function commit() {
    if (!prepared || busy) return
    const { change, impact, label } = prepared
    pending(true)
    fail('')
    try {
      const result = await client.call('applyChange', { change, token: impact.token, expiresAt: impact.expiresAt })
      set(undefined)
      notice(label + '已完成')
      onSaved(result.roleId)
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
  const stale = data?.revision !== change?.revision
  const describe = (id: string) => {
    const b = data?.bindings.find(b => b.id === id)
    return data && b ? [who(data, b.memberId), roleName(data, b.roleId), b.scopes.map(scopeName).join('、'), deadline(b.endsAt)].join(' · ') : id
  }
  const review = prepared && impact && data && change && <Review open title={prepared.label + ' · 核对影响'}
    action="确认提交" close={cancel} confirm={() => void commit()}
    disabled={busy || stale || !!error} error={stale ? '授权记录已更新，请取消并重新预览。草稿已保留。' : error}
    danger={impact.removed.length || impact.reviews.length || change.withdraw ? '变更可能使在途操作失效' :
      impact.added.some(id => data.permissions.some(p => p.id === id && p.risk === 'high')) ? '本次变更包含高风险权限' : undefined}>
    <Details values={[
      ['角色', change.create?.name ?? change.copy?.name ?? change.update?.name ??
        roleName(data, change.grant?.roleId ?? data.bindings.find(b => b.id === change.withdraw?.id)?.roleId ?? '')],
      ['新增权限', impact.added.map(p => pointName(data, p)).join('、') || '无'],
      ['移除权限', impact.removed.map(p => pointName(data, p)).join('、') || '无'],
      ['涉及成员', impact.members.map(id => who(data, id)).join('、') || '无'],
      ...(change.grant ? [['授权范围', change.grant.scopes.map(scopeName).join('、')],
        ['有效期', (change.grant.startsAt ? deadline(change.grant.startsAt) : '立即') + ' 至 ' + deadline(change.grant.endsAt)]] as [string, string][] : []),
      ['受影响授权', impact.affected.map(describe).join('，') || '无'],
      ['其他保留授权', impact.remaining.map(describe).join('，') || '无'],
      ['需复核审批', impact.reviews.map(r => r.module + ' / ' + r.id).join('、') || '无'],
      ['确认有效至', deadline(impact.expiresAt)],
    ]} />
  </Review>
  const feedback = !prepared && error ? <Alert type="error" showIcon title={error} />
    : success ? <Alert showIcon type="success" title={success} closable onClose={reset} /> : null
  return { preview, busy, feedback, review, reset }
}

export function ErrorPanel({ error, reload }: { error: string; reload: () => void }) {
  return error && <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} />
}
