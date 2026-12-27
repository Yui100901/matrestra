import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Node, NodeGroup, NodePlacement } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import type { useAction } from '../../patterns/useAction'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import GroupChange, { type GroupPlan } from './GroupChange'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; nodes: Map<string, Node>; selected: NodePlacement[]; available: Set<string>
  previewAction: ReturnType<typeof useAction>; clearSelection: () => void; saved: (group: NodeGroup) => void
}

export default function GroupSelection({ client, selected, available, nodes, previewAction, clearSelection, saved }: Props) {
  const [mode, choose] = useState<'create' | 'add' | 'remove'>()
  const [name, rename] = useState('')
  const [target, select] = useState('')
  const [plan, confirm] = useState<GroupPlan>()
  const [requestId] = useState(newRequestId)
  const { busy, run, error, clear } = previewAction
  const removing = mode === 'remove'
  const groups = useRead(client, 'nodeGroups', mode === 'add' || removing)
  useDraft(!!mode && (!!name || !!target || !!plan))
  const current = (m: NodePlacement) => available.has(m.id) && nodes.get(m.id)?.revision === m.revision
  const stale = !selected.every(current)
  const choices = groups.data?.filter(g => !g.retired && g.members.every(current))
  const existing = choices?.find(g => g.id === target)
  const members = new Set(existing?.members.map(m => m.id))
  const additions = selected.filter(m => !members.has(m.id))
  const removals = new Set(selected.filter(m => members.has(m.id)).map(m => m.id))
  const changed = removing ? removals.size : additions.length
  const tooMany = !removing && members.size + additions.length > 500
  function preview() {
    if (stale || !changed || tooMany || !mode) return
    const base = mode !== 'create' ? existing : { id: '', revision: 0, retired: false, name: name.trim(), members: [] }
    if (!base?.name) return
    const group = { ...base, members: removing ? base.members.filter(m => !removals.has(m.id)) : [...base.members, ...additions] }
    void run(async () => confirm({
      group, requestId: group.id ? undefined : requestId, impact: await client.call('nodeGroupPreview', group),
    }))
  }
  return <section className={s.stack} aria-label="多选建组">
    <div className={s.actions}>
      <strong aria-live="polite">已选 {selected.length} 台</strong>
      {!mode && <>
        <Button type="primary" disabled={stale} onClick={() => choose('create')}>新建分组</Button>
        <Button disabled={stale} onClick={() => choose('add')}>加入已有分组</Button>
        <Button disabled={stale} onClick={() => choose('remove')}>从分组移出</Button>
      </>}
      <Button disabled={busy} onClick={() => requestLeave(clearSelection)}>清空选择</Button>
    </div>
    {stale ? <Alert type="warning" title="所选节点或权限已变化，请清空后重新选择。" /> : <>
      <div className={s.note}>{selected.map(m => nodes.get(m.id)?.name).join('、')}</div>
      {mode === 'create' && <label className={s.field}>组名<Input aria-label="组名" disabled={busy} value={name} maxLength={80}
        onChange={e => rename(e.target.value)} /></label>}
      {(mode === 'add' || removing) && <>
        <label className={s.field}>已有分组<Select aria-label="已有分组" disabled={busy} value={existing?.id} onChange={select}
          loading={!groups.data && !groups.error} placeholder="选择可完整管理的分组" showSearch={{ optionFilterProp: 'label' }}
          options={choices?.map(g => ({ value: g.id, label: g.name + ' · ' + g.id }))} /></label>
        {choices && !choices.length && <span>暂无可完整管理的分组，请先新建分组。</span>}
        {existing && removing && <span>移出 {removals.size} 个成员，保留其余节点和角色。不会删除节点。</span>}
        {existing && !removing && <span>保留原有 {members.size} 个成员和角色，本次新增 {additions.length} 个。</span>}
        {tooMany && <Alert type="warning" title="合并后超过分组上限 500 个节点，请减少选择。" />}
        {groups.error && <Alert type="error" title={groups.error} action={<Button onClick={groups.reload}>重试</Button>} />}
      </>}
      {mode && <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={tooMany || !changed || (mode === 'create' ? !name.trim() : !existing)}
          onClick={preview}>预览分组变更</Button>
        <Button disabled={busy} onClick={() => { choose(undefined); rename(''); select(''); clear() }}>{removing ? '取消移出' : '取消建组'}</Button>
      </div>}
      {error && <Alert type="error" title={error} />}
    </>}
    {plan && <GroupChange client={client} plan={plan} nodes={nodes} close={() => confirm(undefined)} saved={saved} />}
  </section>
}
