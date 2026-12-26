import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { FrozenGroup, NodeGroup, NodeGroupImpact } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { Details, Review } from '../../patterns/Review'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from './labels'
import s from '../../patterns/Fields.module.css'

const blank: NodeGroup = { id: '', revision: 0, name: '', members: [], retired: false }
type Plan = { group: NodeGroup; impact: NodeGroupImpact }
type Selection = { group: NodeGroup; snapshots: FrozenGroup[] }

export default function Groups({ client, account }: Context) {
  const { params } = useNavigation()
  const targeted = params.has('snapshot')
  const snapshot = params.getAll('snapshot').length === 1 ? params.get('snapshot') ?? '' : ''
  const editor = !targeted && has(account, 'nodes.groups')
  const reviewer = has(account, 'nodes.approve')
  const canRead = has(account, 'nodes.read')
  const list = useRead(client, 'nodeGroups', canRead && !targeted)
  const exact = useQuery(client, 'freezeDetail', { id: snapshot }, !!snapshot && canRead && reviewer)
  const nodes = useRead(client, 'nodeList', canRead)
  const rights = useRead(client, 'capabilities', editor && has(account, 'nodes.manage'))
  const [chosen, view] = useState<Selection>()
  const [draft, edit] = useState<NodeGroup | undefined>(() => editor && canRead && has(account, 'nodes.manage') &&
    params.get('create') === '1' ? blank : undefined)
  const [plan, preview] = useState<Plan>()
  const [approval, approve] = useState<FrozenGroup>()
  const [freeze, confirm] = useState<NodeGroup>()
  const [notice, announce] = useState('')
  const { run, error, busy, clear } = useAction()
  useDraft(!!draft)
  const available = new Set(rights.data?.objects.filter(o => o.module === 'nodes' && o.actions.includes('nodes.manage')).map(o => o.id))
  const byId = new Map(nodes.data?.map(n => [n.id, n]))
  const label = (id: string) => byId.get(id)?.name ?? id
  const names = (ids: string[]) => ids.map(label).join('、') || '无'
  const mayEdit = (g: NodeGroup) => editor && g.members.every(m => available.has(m.id))
  const selected = targeted ? exact.data && !notice ? { group: exact.data.group, snapshots: [exact.data] } : undefined : chosen
  const readError = list.error || nodes.error || rights.error || exact.error
  const selectedIDs = new Set(draft?.members.map(m => m.id))
  function members(g: NodeGroup) {
    return <div>{g.members.map(m => <div className={s.row} key={m.id}>
      <div className={s.grow}><strong>{byId.get(m.id)?.name || '节点'}</strong> · 修订 {m.revision}<div><CopyableID value={m.id} label="复制节点标识" /></div></div>
      <span>场景角色 · {m.sceneRole || '未指定'}</span>
    </div>)}{!g.members.length && <span>空组</span>}</div>
  }
  function check(group: NodeGroup) {
    void run(async () => preview({ group, impact: await client.call('nodeGroupPreview', group) }))
  }
  async function select(group: NodeGroup) {
    view(undefined)
    view({ group, snapshots: await client.call('nodeSnapshots', { id: group.id }) })
  }
  function refresh() {
    clear()
    view(undefined)
    announce('')
    void list.reload()
    void nodes.reload()
    void rights.reload()
  }
  if (!canRead) return <LoadState state="forbidden" />
  return <div className={s.stack}>
    <PageHeader title="节点分组" description="场景角色仅描述节点用途。冻结后的高风险目标需要另一人审批。"
      actions={editor && !draft && <Button type="primary" disabled={busy} onClick={() => { clear(); edit(blank); announce('') }}>新建分组</Button>} />
    {(error && !freeze || readError) && <Alert type="error" title={error || readError} showIcon />}
    {notice && <Alert type="success" title={notice} showIcon />}
    {draft ? <Panel title={draft.id ? '编辑分组' : '新分组'}>
      <div className={s.stack}>
        <label className={s.field}>组名<Input aria-label="组名" value={draft.name} maxLength={80}
          onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <label className={s.field}>加入节点<Select aria-label="加入节点" placeholder="搜索可管理的节点" showSearch={{ optionFilterProp: 'label' }}
          disabled={draft.members.length >= 500} value={null}
          options={nodes.data?.filter(n => available.has(n.id) && !selectedIDs.has(n.id)).map(n => ({ value: n.id, label: n.name + ' · ' + n.id }))}
          onChange={(id: string) => {
            const n = byId.get(id)
            if (n) edit({ ...draft, members: [...draft.members, { id, revision: n.revision, sceneRole: '' }] })
          }} /></label>
        {draft.members.map((m, i) => <div className={s.row} key={m.id}>
          <div className={s.grow}><strong>{byId.get(m.id)?.name || '节点'}</strong><div><CopyableID value={m.id} label="复制节点标识" /></div></div>
          <label className={s.field}>场景角色<Input aria-label={'场景角色' + (i + 1)} maxLength={80} value={m.sceneRole}
            onChange={e => edit({ ...draft, members: draft.members.with(i, { ...m, sceneRole: e.target.value }) })} /></label>
          <Button danger onClick={() => edit({ ...draft, members: draft.members.filter(v => v.id !== m.id) })}>移出</Button>
        </div>)}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!draft.name.trim()} onClick={() => check(draft)}>预览分组变更</Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined) }}>取消</Button>
        </div>
      </div>
    </Panel> : <>
      {targeted ? (!snapshot || !reviewer ? <LoadState state="forbidden" /> :
        !exact.data && !exact.error && <LoadState state="loading" />) : <Panel title="可见分组" extra={<Button disabled={busy} onClick={refresh}>刷新</Button>}>
        {!list.data ? !list.error && <LoadState state="loading" /> : !list.data.length ? <LoadState state="empty" /> :
          list.data.map(g => <div className={s.row} key={g.id}>
            <div className={s.grow}><strong>{g.name}</strong> · {g.members.length} 个节点 · 修订 {g.revision}</div>
            <Button disabled={busy} onClick={() => { announce(''); void run(() => select(g)) }}>成员与快照</Button>
          </div>)}
      </Panel>}
      {selected && <Panel title={selected.group.name}>
        <div className={s.stack}>
          {members(selected.group)}
          {mayEdit(selected.group) && <div className={s.actions}>
            <Button type="primary" disabled={busy || !selected.group.members.length} onClick={() => { confirm(selected.group); clear() }}>冻结目标</Button>
            <Button disabled={busy} onClick={() => { clear(); edit(selected.group); announce('') }}>编辑分组</Button>
            <Button danger disabled={busy} onClick={() => check({ ...selected.group, members: [], retired: true })}>删除分组</Button>
          </div>}
          <div className={s.muted}>只显示与当前成员及修订一致的近期快照。复验通过后仍需单独核对动作权限和许可。</div>
          {selected.snapshots.map(v => <div className={s.row} key={v.id}>
            <div className={s.grow}>
              <strong>{v.mine ? '我的申请' : '他人申请'}</strong> · {new Date(v.createdAt).toLocaleString()}
              <div>快照 <CopyableID value={v.id} label="复制快照编号" /></div>
              <div>高风险目标 · {names(v.highRisk)}</div>
            </div>
            <Status>{!v.highRisk.length ? '无需审批' : v.approvedAt ? '曾批准' : '待独立审批'}</Status>
            {reviewer && !v.mine && !v.approvedAt && v.highRisk.length > 0 &&
              <Button disabled={busy} onClick={() => approve(v)}>核对并批准</Button>}
            {editor && v.mine && <Button disabled={busy} onClick={() => void run(async () => {
              announce('')
              await client.call('nodeValidate', { id: v.id })
              announce('当前目标复验通过')
            })}>复验目标</Button>}
          </div>)}
        </div>
      </Panel>}
    </>}
    {plan && <Sensitive client={client} title={plan.group.retired ? '确认删除分组' : '核对分组变更'} danger="原分组快照将失效。高风险目标需冻结后另行审批。"
      verify={proof => client.call('nodeGroupReview', { group: plan.group, proof })} close={() => preview(undefined)}
      submit={async token => {
        const saved = await client.call('nodeGroupSave', { group: plan.group, token })
        edit(undefined)
        view(undefined)
        announce((saved.retired ? '已删除分组 ' : '已保存分组 ') + saved.name + ' · 修订 ' + saved.revision)
        await list.reload()
      }}>
      <Details values={[['组名', plan.group.name], ['新增', names(plan.impact.added)], ['移出', names(plan.impact.removed)],
        ['调整角色', names(plan.impact.reassigned)], ['高风险', names(plan.impact.highRisk)]]} />
      {members(plan.impact.next)}
    </Sensitive>}
    {freeze && <Review open title="冻结成员和修订" action="确认冻结" disabled={busy} error={error}
      close={() => { if (!busy) { clear(); confirm(undefined) } }}
      confirm={() => void run(async () => {
        await client.call('nodeFreeze', freeze)
        confirm(undefined)
        announce('已冻结当前目标')
        await select(freeze)
      })}>{members(freeze)}</Review>}
    {approval && <Sensitive client={client} title="批准高风险目标" danger="请逐项核对固定标识、修订与场景角色。批准只对本次目标快照有效。"
      verify={proof => client.call('nodeApprovalReview', { id: approval.id, proof })} close={() => approve(undefined)}
      submit={async token => {
        await client.call('nodeApproval', { id: approval.id, token })
        announce('已批准本次目标快照')
        view(undefined)
      }}>
      <Details values={[['组名', approval.group.name], ['快照标识', approval.id], ['高风险', names(approval.highRisk)]]} />
      {members(approval.group)}
    </Sensitive>}
  </div>
}
