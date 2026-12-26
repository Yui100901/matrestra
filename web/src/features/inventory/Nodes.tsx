import { useLayoutEffect, useState, type ComponentType } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { Node, NodeChange, NodeDetail, NodeImpact } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { nodeHref, NodeLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition, type ListMemory } from '../../patterns/visits'
import CopyableID from '../../patterns/CopyableID'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { Addresses, NodeProfile } from './NodeProfile'
import { Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has, kinds, typeTitle } from './labels'
import { Contract } from './Schema'
import EndpointFields from './EndpointFields'
import RegisterNode, { type Intake } from './RegisterNode'
import Onboarding from './Onboarding'
import RecentActions from './RecentActions'
import NodeImport from './NodeImport'
import GroupSelection from './GroupSelection'
import { useGroupReturn } from './GroupChange'
import s from '../../patterns/Fields.module.css'

type Plan = { change: NodeChange; impact: NodeImpact }
function Impact({ change: c, impact: v }: Plan) {
  return <>
    {v.current && <>
      <strong>当前 · {v.current.name} · 版本 {v.current.version} · 修订 {v.current.revision}</strong>
      <CopyableID value={v.current.id} label="复制节点标识" />
      <Addresses endpoints={v.current.endpoints} />
      {v.referenced && <Alert type="warning" title={c.action === 'retire' ? '请先移出分组并解除其他模块对节点的引用。' :
        '有分组或其他模块正在引用此节点，请重新核对使用旧修订的任务。'} showIcon />}
      {v.frozen && <Alert type="warning" title="此修订已被快照固定，保存后需重新冻结目标。" showIcon />}
    </>}
    {c.action !== 'retire' && <>
      <strong>提交后 · {c.name} · 版本 {c.version}</strong>
      <Addresses endpoints={c.endpoints} />
    </>}
    {v.breaking.map(item => <div key={item}>{item}</div>)}
  </>
}

export default function Nodes({ nodePanel: Extension, ...context }: Context & { nodePanel?: ComponentType<Context & { node: NodeDetail }> }) {
  const { client, account } = context
  const canRead = has(account, 'nodes.read')
  const canCreate = has(account, 'nodes.create')
  const list = useRead(client, 'nodeList', canRead)
  const { node, navigate, memory, params, hasReturn, replaceQuery } = useNavigation()
  const [intake, register] = useState<(Intake & { origin?: ListMemory }) | undefined>(() => {
    if (node || !canCreate || params.getAll('register').length !== 1 || params.has('import')) return
    const kind = params.get('register')
    if (kind === '1') return {}
    return kind === 'server' || kind === 'device' ? { kind } : undefined
  })
  // Restore on direct cancellation and on leaving the workspace page.
  // Browser Back then has the original list position, never the form's.
  useLayoutEffect(() => {
    const origin = intake?.origin
    if (origin) return () => { Object.assign(memory, origin) }
  }, [intake, memory])
  const types = useRead(client, 'nodeTypes', has(account, 'nodes.types') && !intake)
  const { fromBatches, returnGroup } = useGroupReturn()
  const canGroup = canRead && has(account, 'nodes.groups') && has(account, 'nodes.manage')
  const access = useRead(client, 'capabilities', canRead && (!!node || canGroup && !intake))
  const manageable = new Set(access.data?.objects.filter(v => v.module === 'nodes' && v.actions.includes('nodes.manage')).map(v => v.id))
  const [picks, pick] = useState(memory.filters?.nodeSelection ?? [])
  // The preview and the list edit one target set. Keep the rows fixed
  // until the server returns the exact membership for confirmation.
  const groupPreview = useAction()
  const picked = new Set(picks.map(m => m.id))
  function clearPicks() {
    groupPreview.clear()
    pick([])
  }
  function toggle(n: Node, checked: boolean) {
    if (!checked && picks.length === 1) { requestLeave(clearPicks); return }
    groupPreview.clear()
    pick(checked ? [...picks, { id: n.id, revision: n.revision }] : picks.filter(m => m.id !== n.id))
  }
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  useListPosition(memory, !!list.data && !intake, node || intake ? undefined : { keyword, nodeSelection: picks })
  const selected = node && list.data?.find(n => n.id === node)
  const profile = useQuery(client, 'nodeDetail', { id: node }, !!selected)
  const detail = profile.data?.id === node ? profile.data : undefined
  const granted = (module: string, point: string) => access.data?.objects.some(o =>
    o.id === node && o.module === module && o.actions.includes(point))
  const [draft, edit] = useState<NodeChange>()
  const importing = !node && !params.has('register') && params.getAll('import').length === 1 &&
    params.get('import') === '1' && has(account, 'nodes.import')
  const [plan, preview] = useState<Plan>()
  const [notice, announce] = useState<{ text: string; created?: string }>()
  const { run, error, busy, clear } = useAction()
  useDraft(!!draft)
  const matches = list.data?.filter(n => (n.name + ' ' + n.id).toLowerCase().includes(keyword.trim().toLowerCase()))
  const latest = types.data?.find(v => v.id === draft?.typeId)
  const pinned = types.data?.find(t => t.id === detail?.typeId && t.version === detail.version)
  const schema = latest && draft?.version === latest.version ? latest.schema : detail?.schema
  const manage = detail && manageable.has(detail.id)
  const close = () => { clear(); preview(undefined) }
  const review = (change: NodeChange) => void run(async () => {
    const impact = await client.call('nodePreview', change)
    if (change.action === 'update' && !impact.requiresConfirmation) await submit(change, '')
    else preview({ change, impact })
  })
  async function submit(change: NodeChange, token: string) {
    const saved = await client.call('nodeSave', { change, token })
    edit(undefined)
    if (!saved.retired) profile.reload()
    search('')
    announce({ text: (saved.retired ? '已删除 ' : '已保存 ') + saved.name + ' · 修订 ' + saved.revision })
    await Promise.all([list.reload(), access.reload()])
  }
  function begin(c: NodeChange) {
    edit(c)
    clear()
    announce(undefined)
  }
  function start(source: Node) {
    clear()
    announce(undefined)
    register({
      same: { id: source.typeId, version: source.version },
      origin: { y: window.scrollY, row: !node ? source.id : undefined, filters: !node ? { keyword, nodeSelection: picks } : undefined },
    })
    window.scrollTo(0, 0)
  }
  function finish(refresh = false) {
    if (refresh) void list.reload()
    register(undefined)
    replaceQuery(q => q.delete('register'))
  }
  if (importing) return <NodeImport client={client} account={account} types={types.data ?? []}
    matches={matches ?? []} refresh={list.reload} close={() => replaceQuery(q => q.delete('import'))} />
  return <div className={s.stack}>
    <PageHeader title={intake ? '登记节点' : '节点清单'} description="登记固定身份和多端点地址。保存节点时不会连接设备。"
      actions={!node && !draft && !intake && <>
        {canCreate && <Button disabled={groupPreview.busy} onClick={() => navigate('/console/nodes?register=server')}>登记服务器</Button>}
        {account.permissions.includes('nodes.import') &&
          <Button disabled={groupPreview.busy} onClick={() => requestLeave(() => {
            replaceQuery(q => { q.delete('register'); q.set('import', '1') })
            window.scrollTo(0, 0)
          })}>导入节点清单</Button>}
        {canCreate && <Button type="primary" disabled={groupPreview.busy} onClick={() => navigate('/console/nodes?register=1')}>登记节点</Button>}
      </>} />
    {notice && <Alert type="success" showIcon title={notice.text}
      action={notice.created && list.data?.some(n => n.id === notice.created) &&
        <NodeLink to="nodes" node={notice.created} label="查看新节点" />} />}
    {(error && !plan || list.error || types.error || access.error) && <Alert type="error" showIcon title={error || list.error || types.error || access.error} />}
    {intake && canCreate ? <RegisterNode client={client} account={account} intake={intake}
      close={refresh => {
        if (hasReturn && params.get('register') === '1' && !refresh) history.back()
        else finish(refresh)
      }}
      saved={(saved, more) => {
        if (!more) {
          finish()
          announce({ text: '已保存 ' + saved.name + ' · 修订 ' + saved.revision, created: saved.id })
        }
        void list.reload()
        void access.reload()
      }} /> : draft ? <Panel title="编辑节点">
      <div className={s.stack} inert={busy}>
        <div className={s.fields}>
          <label className={s.field}>节点名称<Input aria-label="节点名称" maxLength={80} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <label className={s.field}>类型版本<Select aria-label="类型版本" value={draft.version} disabled={!latest || latest.version === detail?.version}
            options={Array.from(new Set([detail?.version, latest?.version].filter(Boolean))).map(value => ({ value, label: '版本 ' + value }))}
            onChange={version => edit({ ...draft, version })} /></label>
        </div>
        {schema && <Contract value={schema} />}
        <EndpointFields endpoints={draft.endpoints} schema={schema} change={endpoints => edit({ ...draft, endpoints })} />
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!draft.name.trim() || !draft.typeId || (
            draft.name.trim() === detail?.name && draft.version === detail.version && JSON.stringify(draft.endpoints) === JSON.stringify(detail.endpoints)
          )} onClick={() => review({ ...draft, name: draft.name.trim() })}>保存节点</Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined) }}>取消</Button>
        </div>
      </div>
    </Panel> : canRead ? <>
      {node ? <div className={s.actions}>
        {!hasReturn && <Button onClick={() => navigate('/console/nodes', true)}>全部节点</Button>}
        <Button onClick={() => { void list.reload(); void access.reload(); profile.reload() }}>刷新节点详情</Button>
        {list.data && !selected ? <Alert type="warning" title="原节点不可用或无详情权限" /> :
          profile.error ? <Alert type="error" title={profile.error} /> : !detail && !list.error && <LoadState state="loading" />}
      </div> : <Panel title="已登记节点" extra={<Button disabled={busy || groupPreview.busy} onClick={() => { void list.reload(); void types.reload(); void access.reload() }}>刷新</Button>}>
        {canGroup && fromBatches && <Alert type="info" title="勾选设备并建组，保存后将返回群组控制。冻结和预检需分别确认。" />}
        {canGroup && !!picks.length && list.data && access.data && <GroupSelection client={client} previewAction={groupPreview}
          selected={picks.map(m => ({ ...m, sceneRole: '' }))} available={manageable}
          nodes={new Map(list.data.map(n => [n.id, n]))} clearSelection={clearPicks}
          saved={g => {
            clearPicks()
            if (!returnGroup(g)) announce({ text: '已保存分组 ' + g.name + ' · 修订 ' + g.revision })
          }} />}
        <Input aria-label="搜索节点" placeholder="名称或标识" allowClear value={keyword} onChange={e => search(e.target.value)} />
        {!matches ? !list.error && <LoadState state="loading" /> : !matches.length ? <LoadState state="empty" /> :
          matches.map(n => <div key={n.id} data-list-row={n.id} className={s.row}>
            {canGroup && manageable.has(n.id) && (!fromBatches || n.kind === 'device') &&
              <Checkbox aria-label={'选择节点 ' + n.name} checked={picked.has(n.id)}
                disabled={groupPreview.busy || !picked.has(n.id) && picks.length >= 500}
                onChange={e => toggle(n, e.target.checked)} />}
            <div className={s.grow}><strong>{n.name}</strong> · {kinds[n.kind]} · 修订 {n.revision}<div><CopyableID value={n.id} label="复制节点标识" /></div></div>
            {canCreate && <Button disabled={busy || groupPreview.busy} onClick={() => requestLeave(() => start(n))}>按同类新增</Button>}
            <Button disabled={busy} onClick={() => navigate(nodeHref('/console/nodes', n.id))}>节点详情</Button>
          </div>)}
      </Panel>}
      {detail && <Panel title={detail.name}>
        <div className={s.stack}>
          <Onboarding key={detail.id} client={client} account={account} node={detail} caps={access.data}
            properties={detail.schema.properties.length} refresh={() => { void access.reload(); void list.reload() }} />
          {Extension && detail.kind === 'server' && granted('ssh', 'ssh.read') &&
            <Extension key={detail.id + ':' + detail.revision} {...context} node={detail} />}
          {endpoints.actionReceipts && granted('actions', 'actions.read') && (detail.kind === 'device' || !!detail.schema.actions.length) &&
            <RecentActions key={detail.id} client={client} node={detail.id} />}
          <NodeProfile detail={detail} client={client} canReadType={has(account, 'nodes.types')}
            typeName={pinned && typeTitle(pinned)} />
          {canCreate && <div><Button disabled={busy} onClick={() => start(detail)}>按同类新增</Button></div>}
          {manage && <div className={s.actions}>
            <Button type="primary" disabled={busy} onClick={() => begin({ action: 'update', id: detail.id, revision: detail.revision, name: detail.name,
              typeId: detail.typeId, version: detail.version, endpoints: detail.endpoints })}>编辑节点</Button>
            <Button danger loading={busy} onClick={() => review({ action: 'retire', id: detail.id,
              revision: detail.revision, name: '', typeId: '', version: 0, endpoints: [] })}>删除节点</Button>
          </div>}
        </div>
      </Panel>}
    </> : <Alert showIcon type="info" title="已授权登记，查看节点需单独授权" />}
    {plan && (plan.change.action === 'retire' && plan.impact.referenced
      ? <Review open title="无法删除" action="知道了" close={close} confirm={close}><Impact {...plan} /></Review>
      : <Sensitive client={client} title="核对节点变更" danger={plan.change.action === 'retire' ?
        '删除将清除全部当前端点并保留历史摘要，无法再访问节点详情。' : '保存会提升节点修订，请核对类型、端点和能力变化。'}
        acknowledge={() => client.call('nodeReview', { change: plan.change })}
        unchanged={async () => JSON.stringify(await client.call('nodePreview', plan.change)) === JSON.stringify(plan.impact)}
        submit={token => submit(plan.change, token)} close={close}><Impact {...plan} /></Sensitive>)}
  </div>
}
