import { useEffect, useState } from 'react'
import type { Client } from '../../api/client'
import type { Node, NodeGroup, NodeGroupImpact } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import s from '../../patterns/Fields.module.css'

export type GroupPlan = { group: NodeGroup; impact: NodeGroupImpact }
type Names = Map<string, Node>

export function GroupMembers({ group, nodes }: { group: NodeGroup; nodes: Names }) {
  return <div>{group.members.map(m => <div className={s.row} key={m.id}>
    <div className={s.grow}><strong>{nodes.get(m.id)?.name || '节点'}</strong> · 修订 {m.revision}
      <div><CopyableID value={m.id} label="复制节点标识" /></div></div>
    <span>场景角色 · {m.sceneRole || '未指定'}</span>
  </div>)}{!group.members.length && <span>空组</span>}</div>
}

// Navigate only after the confirmed editor has cleared its draft guard.
// The receiving page re-reads the complete group. No snapshot is carried.
export function useGroupReturn() {
  const { params, links, navigate } = useNavigation()
  const [destination, redirect] = useState('')
  useEffect(() => {
    if (!destination) return
    // The visit may commit synchronously. Start it outside React's effect
    // pass, after clearing the draft, and never from an unmounted editor.
    let active = true
    queueMicrotask(() => { if (active) navigate(destination) })
    return () => { active = false }
  }, [destination, navigate])
  const batches = params.getAll('from').length === 1 && params.get('from') === 'batches' &&
    links.find(v => v.id === 'batches')
  return {
    fromBatches: !!batches,
    returnGroup(g: NodeGroup) {
      if (!batches || g.retired || !g.members.length) return false
      redirect(batches.href + '?' + new URLSearchParams({ group: g.id, revision: String(g.revision) }))
      return true
    },
  }
}

export default function GroupChange({ client, plan, nodes, close, saved }: {
  client: Client; plan: GroupPlan; nodes: Names; close: () => void; saved: (value: NodeGroup) => void
}) {
  const { group, impact } = plan
  const names = (ids: string[]) => ids.map(id => nodes.get(id)?.name ?? id).join('、') || '无'
  return <Sensitive client={client} title={group.retired ? '确认删除分组' : '核对分组变更'}
    danger={group.retired ? '删除会移出全部成员，保留节点和既有批次记录。原快照不能再用于发起新操作。' :
      '修改分组后须重新冻结。既有快照和批次的目标不变。高风险目标需另行审批。'}
    verify={proof => client.call('nodeGroupReview', { group, proof })} close={close}
    submit={async token => saved(await client.call('nodeGroupSave', { group, token }))}>
    <Details values={[['组名', group.name], ['新增', names(impact.added)], ['移出', names(impact.removed)],
      ['调整角色', names(impact.reassigned)], ['高风险', names(impact.highRisk)]]} />
    <GroupMembers group={impact.next} nodes={nodes} />
  </Sensitive>
}
