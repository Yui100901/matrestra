import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Account, NodeGroup } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import type { Client } from '../../api/client'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, Panel } from '../../ui'
import GroupChange, { GroupMembers, type GroupPlan } from '../inventory/GroupChange'
import { has } from '../inventory/labels'
import { ErrorLine } from '../telemetry/common'
import s from '../../patterns/Fields.module.css'

// Selection is local to the current signed-in workspace. Never interpret
// an empty, expired or partially readable set as the entire group.
export default function BatchSelection({ client, account }: { client: Client; account: Account }) {
  const { params, workspace, replaceQuery } = useNavigation()
  const selected = workspace.batchSelection
  const allowed = ['nodes.read', 'nodes.manage', 'actions.read', 'actions.run'].every(key => has(account, key))
  const valid = allowed && !!selected?.members.length && selected.members.length <= 500 &&
    params.getAll('selection').length === 1 && selected.token === params.get('selection')
  const access = useRead(client, 'capabilities', valid)
  const devices = useRead(client, 'actionNodes', valid)
  const groups = useRead(client, 'nodeGroups', valid)
  const [requestId] = useState(newRequestId)
  const [name, rename] = useState('')
  const [plan, confirm] = useState<GroupPlan>()
  const { busy, run, error } = useAction()
  useDraft(!!name || !!plan)
  const unavailable = <Alert type="warning" title="勾选已失效，或设备与权限已变化。请返回设备总览重新选择。"
    action={<PageLink to="device-overview" />} />
  if (!valid) return unavailable
  const problem = devices.error || groups.error || access.error
  if (problem) return <ErrorLine error={problem} retry={() => {
    void access.reload(); void devices.reload(); void groups.reload()
  }} />
  if (!devices.data || !groups.data || !access.data) return <LoadState state="loading" />
  const nodes = new Map(devices.data.map(v => [v.node.id, v.node]))
  const permitted = (module: string, action: string) => new Set(access.data?.objects
    .filter(o => o.module === module && o.actions.includes(action)).map(o => o.id))
  const manage = permitted('nodes', 'nodes.manage')
  const execute = permitted('actions', 'actions.run')
  const picked = new Map(selected.members.map(m => [m.id, m.revision]))
  if (picked.size !== selected.members.length || selected.members.some(m => {
    const node = nodes.get(m.id)
    return !node || node.kind !== 'device' || node.retired || node.revision !== m.revision ||
      !manage.has(m.id) || !execute.has(m.id)
  })) return unavailable
  const matches = (g: NodeGroup) => !g.retired && g.members.length === picked.size &&
    g.members.every(m => picked.get(m.id) === m.revision)
  const exact = groups.data.filter(matches)
  const group: NodeGroup = { id: '', name: name.trim(), revision: 0, retired: false,
    members: selected.members.map(m => ({ ...m, sceneRole: '' })) }
  function proceed(g: NodeGroup) {
    if (!matches(g)) return
    replaceQuery(q => {
      q.delete('selection')
      q.set('group', g.id)
      q.set('revision', String(g.revision))
    })
    window.scrollTo(0, 0)
  }
  function inspect() {
    if (!group.name || plan) return
    void run(async () => {
      const impact = await client.call('nodeGroupPreview', group)
      if (impact.requiresConfirmation) confirm({ group, impact, requestId })
      else proceed(await client.call('nodeGroupSave', { group, requestId, token: '' }))
    })
  }
  return <Panel title={'核对勾选设备 · ' + picked.size + ' 台'}>
    <div className={s.stack}>
      <span>仅包含勾选的设备。使用成员完全相同的分组，或保存一个新分组，再手动冻结、预检和下发。</span>
      <GroupMembers group={group} nodes={nodes} />
      {exact.map(g => <div className={s.actions} key={g.id}>
        <Button disabled={busy || !!plan || !!name} onClick={() => proceed(g)}>使用分组「{g.name}」</Button>
        <span className={s.code}>{g.id} · 修订 {g.revision}</span>
      </div>)}
      <label className={s.field}>新分组名称
        <Input aria-label="新分组名称" disabled={busy || !!plan} maxLength={80} value={name} allowClear
          onChange={e => rename(e.target.value)} />
      </label>
      {error && <Alert type="error" title={error} />}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!group.name || !!plan} onClick={inspect}>预览新分组</Button>
        <span className={s.muted}>保存后可在节点分组中继续管理。</span>
      </div>
      {plan && <GroupChange client={client} plan={plan} nodes={nodes} saved={proceed} close={() => confirm(undefined)} />}
    </div>
  </Panel>
}
