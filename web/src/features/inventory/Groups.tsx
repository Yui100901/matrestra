import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { FrozenGroup, NodeGroup } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import NameEditor from '../../patterns/NameEditor'
import { useDraft } from '../../patterns/useDraft'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { Details, Review } from '../../patterns/Review'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from './labels'
import GroupChange, { GroupMembers, useGroupReturn, type GroupPlan } from './GroupChange'
import s from '../../patterns/Fields.module.css'

const blank: NodeGroup = { id: '', revision: 0, name: '', members: [], retired: false }
type Selection = { group: NodeGroup; snapshots: FrozenGroup[] }

export default function Groups({ client, account }: Context) {
  const { params, replaceQuery } = useNavigation()
  const { fromBatches, returnGroup } = useGroupReturn()
  const targeted = params.has('snapshot')
  const snapshot = params.getAll('snapshot').length === 1 ? params.get('snapshot') ?? '' : ''
  const editor = !targeted && has(account, 'nodes.groups')
  const reviewer = has(account, 'nodes.approve')
  const canRead = has(account, 'nodes.read')
  const canManage = canRead && editor && has(account, 'nodes.manage')
  const allGroups = useRead(client, 'nodeGroups', canRead && !targeted)
  const list = { ...allGroups, data: allGroups.data?.filter(g => !g.servers) }
  const exact = useQuery(client, 'freezeDetail', { id: snapshot }, !!snapshot && canRead && reviewer)
  const nodes = useRead(client, 'nodeList', canRead)
  const rights = useRead(client, 'capabilities', canManage)
  const [chosen, view] = useState<Selection>()
  const [name, quick] = useState<string>()
  const [savedId, locate] = useState('')
  const [draftValue, edit] = useState<NodeGroup | undefined>(() => canManage &&
    params.getAll('create').length === 1 && params.get('create') === '1' ? blank : undefined)
  const [plan, preview] = useState<GroupPlan>()
  const [requestId, nextRequest] = useState(newRequestId)
  const [approval, approve] = useState<FrozenGroup>()
  const [freeze, confirm] = useState<NodeGroup>()
  const [notice, announce] = useState('')
  const { run, error, busy, clear } = useAction()
  const available = new Set(rights.data?.objects.filter(o => o.module === 'nodes' && o.actions.includes('nodes.manage')).map(o => o.id))
  const byId = new Map(nodes.data?.map(n => [n.id, n]))
  const label = (id: string) => byId.get(id)?.name ?? id
  const names = (ids: string[]) => ids.map(label).join('、') || '无'
  const mayEdit = (g: NodeGroup) => canManage && g.members.every(m => available.has(m.id))
  const groupTarget = !targeted && !params.has('create') && params.has('group')
  const id = groupTarget && params.getAll('group').length === 1 ? params.get('group') : ''
  const linked = id ? list.data?.find(g => g.id === id) : undefined
  const snapshots = useQuery(client, 'nodeSnapshots', { id: linked?.id ?? '' }, !!linked, String(linked?.revision))
  const selected = targeted ? exact.data && !notice ? { group: exact.data.group, snapshots: [exact.data] } : undefined :
    groupTarget ? linked && { group: linked, snapshots: snapshots.data ?? [] } : chosen
  const linkedEditor = linked && params.get('edit') === '1' && mayEdit(linked) ? linked : undefined
  const draft = draftValue ?? linkedEditor
  const original = draft?.id ? selected?.group : blank
  const membersChanged = JSON.stringify(draft?.members) !== JSON.stringify(original?.members)
  const descriptionChanged = !!draft && (draft.description?.trim() ?? '') !== (original?.description ?? '')
  const dirty = !!draft && (draft.name !== original?.name || descriptionChanged || membersChanged)
  useDraft(dirty)
  const readError = list.error || nodes.error || rights.error || exact.error || snapshots.error
  const selectedIDs = new Set(draft?.members.map(m => m.id))
  const members = (group: NodeGroup) => <GroupMembers group={group} nodes={byId} />
  function saved(group: NodeGroup) {
    quick(undefined)
    locate(group.retired ? '' : group.id)
    edit(undefined)
    view(undefined)
    if (params.get('create') === '1') replaceQuery(q => { q.delete('create'); q.delete('from'); q.delete('edit') })
    if (groupTarget) replaceQuery(q => { q.delete('edit'); if (group.retired) q.delete('group') })
    if (group.revision === 1) {
      nextRequest(newRequestId())
      if (returnGroup(group)) return
    }
    announce((group.retired ? '已删除分组 ' : '已保存分组 ') + group.name + ' · 修订 ' + group.revision)
    void list.reload()
  }
  function check(group: NodeGroup) {
    void run(async () => {
      const key = group.id ? undefined : requestId
      if (group.id || group.members.length) {
        const impact = await client.call('nodeGroupPreview', group)
        if (impact.requiresConfirmation) {
          preview({ group, impact, requestId: key })
          return
        }
      }
      saved(await client.call('nodeGroupSave', { group, requestId: key, token: '' }))
    })
  }
  async function select(group: NodeGroup) {
    if (groupTarget) { snapshots.reload(); return }
    view(undefined)
    view({ group, snapshots: await client.call('nodeSnapshots', { id: group.id }) })
  }
  function refresh() {
    if (groupTarget) snapshots.reload()
    clear()
    view(undefined)
    announce('')
    void list.reload()
    void nodes.reload()
    void rights.reload()
  }
  if (groupTarget && list.data && !linked) return <div className={s.stack}>
    <PageHeader title="节点分组" actions={<PageLink to="node-groups" label="全部分组" />} />
    <Alert type="warning" title="原分组不可用或无查看权限" />
  </div>
  if (!canRead) return <div className={s.stack}>
    <PageHeader title="节点分组" />
    <Alert type="info" title="查看分组需要组内全部节点的读取权限。请联系管理员分配可见范围。" />
  </div>
  return <div className={s.stack}>
    <PageHeader title="节点分组" description="场景角色仅描述节点用途。冻结后的高风险目标需要另一人审批。"
      actions={canManage && !draft && !groupTarget && <Button type="primary" disabled={busy} onClick={() => {
        clear(); announce(''); locate('')
        if (fromBatches) edit(blank)
        else quick('')
      }}>新建分组</Button>} />
    {(error && !freeze && name === undefined || readError) && <Alert type="error" title={error || readError} showIcon />}
    {notice && <Alert type="success" title={notice} showIcon />}
    {canManage && name !== undefined && !plan && <NameEditor title="新建分组" label="组名" limit={80}
      value={name} change={value => { clear(); quick(value) }} busy={busy} error={error}
      action="保存空组" submit={() => check({ ...blank, name: name.trim() })} close={() => { clear(); quick(undefined) }}>
      <span className={s.muted}>可先创建空组，稍后再添加成员。</span>
      <Button disabled={busy} onClick={() => {
        clear(); quick(undefined); edit({ ...blank, name })
        replaceQuery(q => q.set('create', '1'))
      }}>配置成员与角色</Button>
    </NameEditor>}
    {draft ? <Panel title={draft.id ? '编辑分组' : '新分组'}>
      <div className={s.stack}>
        <label className={s.field}>组名<Input aria-label="组名" disabled={busy} value={draft.name} maxLength={80}
          onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <label className={s.field}>分组说明<Input.TextArea aria-label="分组说明" disabled={busy} value={draft.description ?? ''}
          maxLength={500} autoSize={{ minRows: 2, maxRows: 5 }} placeholder="选填，请勿填写凭据"
          onChange={e => edit({ ...draft, description: e.target.value })} /></label>
        {draft.id && <span className={s.muted}>修改名称或说明会更新分组修订，后续操作需重新冻结成员。</span>}
        <label className={s.field}>加入节点<Select aria-label="加入节点" placeholder="搜索可管理的节点" showSearch={{ optionFilterProp: 'label' }}
          disabled={busy || !available.size || draft.members.length >= 500} value={null}
          options={nodes.data?.filter(n => n.kind !== 'server' && available.has(n.id) && !selectedIDs.has(n.id)).map(n => ({ value: n.id, label: n.name + ' · ' + n.id }))}
          onChange={(id: string) => {
            const n = byId.get(id)
            if (n) edit({ ...draft, members: [...draft.members, { id, revision: n.revision, sceneRole: '' }] })
          }} /></label>
        {draft.members.map((m, i) => <div className={s.row} key={m.id}>
          <div className={s.grow}><strong>{byId.get(m.id)?.name || '节点'}</strong><div><CopyableID value={m.id} label="复制节点标识" /></div></div>
          <label className={s.field}>场景角色<Input aria-label={'场景角色' + (i + 1)} maxLength={80} disabled={busy} value={m.sceneRole}
            onChange={e => edit({ ...draft, members: draft.members.with(i, { ...m, sceneRole: e.target.value }) })} /></label>
          <Button danger disabled={busy} onClick={() => edit({ ...draft, members: draft.members.filter(v => v.id !== m.id) })}>移出</Button>
        </div>)}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!dirty || !draft.name.trim() || fromBatches && !draft.members.length}
            onClick={() => check({ ...draft, name: draft.name.trim() })}>
            {membersChanged || fromBatches ? '预览分组变更' : draft.id ? descriptionChanged ? '保存组信息' : '保存组名' : '保存空组'}
          </Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined); replaceQuery(q => { q.delete('create'); q.delete('from'); q.delete('edit') }) }}>取消</Button>
        </div>
      </div>
    </Panel> : <>
      {targeted ? (!snapshot || !reviewer ? <LoadState state="forbidden" /> :
        !exact.data && !exact.error && <LoadState state="loading" />) : groupTarget ? <div className={s.actions}>
          <PageLink to="node-groups" label="全部分组" />
          {linked && <PageLink to="nodes" params={{ group: linked.id }} label="筛选组内节点" />}
          <Button disabled={busy} onClick={() => { refresh(); snapshots.reload() }}>刷新分组</Button>
          {!linked && (list.data ? <Alert type="warning" title="原分组不可用或无查看权限" /> : !list.error && <LoadState state="loading" />)}
        </div> : <Panel title="可见分组"  extra={<Button disabled={busy} onClick={refresh}>刷新</Button>}>
        {!list.data ? !list.error && <LoadState state="loading" /> : !list.data.length ? <LoadState state="empty" /> :
          groupTarget ? <PageLink to="node-groups" label="全部分组" /> :
          list.data.map(g => <div className={s.row} key={g.id}>
            <div className={s.grow}><strong>{g.name}</strong> · {g.members.length} 个节点 · 修订 {g.revision}
              {g.description && <div className={s.muted}>{g.description}</div>}
            </div>
            <Button disabled={busy} autoFocus={savedId === g.id}
              onClick={() => { announce(''); void run(() => select(g)) }}>成员与快照</Button>
          </div>)}
      </Panel>}
      {selected && <Panel title={selected.group.name}>
        <div className={s.stack}>
          {selected.group.description && <div className={s.muted}>{selected.group.description}</div>}
          {members(selected.group)}
          {mayEdit(selected.group) && <div className={s.actions}>
            <Button type="primary" disabled={busy || !selected.group.members.length} onClick={() => { confirm(selected.group); clear() }}>冻结目标</Button>
            <Button disabled={busy} onClick={() => { clear(); edit(selected.group); announce(''); replaceQuery(q => { q.set('group', selected.group.id); q.set('edit', '1') }) }}>编辑分组</Button>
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
              <Button disabled={busy} onClick={() => void run(async () => {
                approve(await client.call('freezeDetail', { id: v.id }))
              })}>核对并批准</Button>}
            {canManage && v.mine && <Button disabled={busy} onClick={() => void run(async () => {
              announce('')
              await client.call('nodeValidate', { id: v.id })
              announce('当前目标复验通过')
            })}>复验目标</Button>}
          </div>)}
        </div>
      </Panel>}
    </>}
    {plan && <GroupChange client={client} nodes={byId} plan={plan} close={() => preview(undefined)} saved={saved} />}
    {freeze && <Review open title="冻结成员和修订" action="确认冻结" disabled={busy} error={error}
      close={() => { if (!busy) { clear(); confirm(undefined) } }}
      confirm={() => void run(async () => {
        await client.call('nodeFreeze', freeze)
        confirm(undefined)
        announce('已冻结当前目标')
        await select(freeze)
      })}>{members(freeze)}</Review>}
    {approval && <Sensitive client={client} title="批准高风险目标" danger="批准后，申请人可将这些高风险目标用于后续操作。请核对固定标识、修订与场景角色，本次批准仅对该快照有效。"
      verify={proof => client.call('nodeApprovalReview', { id: approval.id, proof })} close={() => approve(undefined)}
      submit={async token => {
        await client.call('nodeApproval', { id: approval.id, token })
        announce('已批准本次目标快照')
        view(undefined)
        if (groupTarget) snapshots.reload()
      }}>
      <Details values={[['组名', approval.group.name], ['快照标识', approval.id], ['高风险', names(approval.highRisk)]]} />
      {members(approval.group)}
    </Sensitive>}
  </div>
}
