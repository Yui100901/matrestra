import { useState, type ComponentType } from 'react'
import { Alert, Button, Input, InputNumber, Select } from 'antd'
import type { NodeChange, NodeDetail, NodeEndpoint, NodeImpact } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { nodeHref, PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { Addresses, NodeProfile } from './NodeProfile'
import { Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { capabilities, has, kinds } from './labels'
import { Contract, Series } from './Schema'
import Onboarding from './Onboarding'
import NodeImport from './NodeImport'
import s from '../../patterns/Fields.module.css'

const blank: NodeChange = { action: 'create', id: '', revision: 0, name: '', typeId: '', version: 0, endpoints: [] }
const endpoint = (): NodeEndpoint => ({ id: '', label: '', transport: 'https', host: '', port: 443, capabilities: [] })

type Plan = { change: NodeChange; impact: NodeImpact }
function Impact({ change: c, impact: v }: Plan) {
  return <>
    {v.current && <>
      <strong>当前 · {v.current.name} · 版本 {v.current.version}</strong>
      <Addresses endpoints={v.current.endpoints} />
      {v.referenced && <Alert type="warning" title="有分组或其他模块正在引用此节点" showIcon />}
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
  const types = useRead(client, 'nodeTypes', has(account, 'nodes.types'))
  const { node, navigate, memory, params, hasReturn } = useNavigation()
  const [kind, setKind] = useState(() => !node && canCreate && ['server', 'device'].includes(params.get('register') ?? '') ? params.get('register') : null)
  const access = useRead(client, 'capabilities', canRead && !!node)
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  useListPosition(memory, !!list.data, node ? undefined : { keyword })
  const selected = node && list.data?.find(n => n.id === node)
  const profile = useQuery(client, 'nodeDetail', { id: node }, !!selected)
  const detail = profile.data
  const [draft, edit] = useState<NodeChange | undefined>(() => kind ? blank : undefined)
  const [importing, setImporting] = useState(!node && !kind && params.get('import') === '1' && has(account, 'nodes.import'))
  const offered = types.data?.filter(t => !kind || t.kind === kind)
  const [plan, preview] = useState<Plan>()
  const [notice, announce] = useState('')
  const { run, error, busy, clear } = useAction()
  useDraft(!!draft)
  const matches = list.data?.filter(n => (n.name + ' ' + n.id).toLowerCase().includes(keyword.trim().toLowerCase()))
  const latest = types.data?.find(v => v.id === draft?.typeId)
  const schema = latest && draft?.version === latest.version ? latest.schema : detail?.schema
  const manage = detail && access.data?.objects.some(v => v.id === detail.id && v.module === 'nodes' && v.actions.includes('nodes.manage'))
  const close = () => { clear(); preview(undefined) }
  const review = (change: NodeChange) => void run(async () => preview({ change, impact: await client.call('nodePreview', change) }))
  async function submit(token: string) {
    if (!plan) return
    const saved = await client.call('nodeSave', { change: plan.change, token })
    edit(undefined)
    setKind(null)
    profile.reload()
    search('')
    announce((saved.retired ? '已删除 ' : '已保存 ') + saved.name + ' · 修订 ' + saved.revision)
    await Promise.all([list.reload(), access.reload()])
  }
  function begin(c: NodeChange) {
    edit(c)
    clear()
    announce('')
  }
  if (importing) return <NodeImport client={client} account={account} types={types.data ?? []}
    matches={matches ?? []} refresh={list.reload} close={() => setImporting(false)} />
  return <div className={s.stack}>
    <PageHeader title="节点清单" description="登记固定身份和多端点地址。保存节点时不会连接设备。"
      actions={!node && !draft && <>
        {account.permissions.includes('nodes.import') &&
          <Button onClick={() => setImporting(true)}>导入节点清单</Button>}
        {canCreate && <Button type="primary" onClick={() => begin(blank)}>登记节点</Button>}
      </>} />
    {notice && <Alert type="success" showIcon title={notice} />}
    {(error && !plan || list.error || types.error || access.error) && <Alert type="error" showIcon title={error || list.error || types.error || access.error} />}
    {draft ? <Panel title={draft.id ? '编辑节点' : '新节点'}>
      <div className={s.stack}>
        {!draft.id && kind && <Alert type="info" title={'正在登记' + kinds[kind] + '节点' + (kind === 'server' ? '，请添加 SSH 端点并填写地址和端口。' : '。')}
          description={offered && !offered.length && (has(account, 'nodes.define') ?
            <PageLink to="node-types" params={{ kind }} label={'创建' + kinds[kind] + '类型'} /> : '请联系管理员发布对应类别的节点类型。')} />}
        <div className={s.fields}>
          <label className={s.field}>节点名称<Input aria-label="节点名称" maxLength={80} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          {!draft.id ? <label className={s.field}>节点类型<Select aria-label="选择节点类型" value={draft.typeId || undefined}
            placeholder={offered?.length ? '选择已发布的类型' : '请先发布类型'} options={offered?.map(t => ({ value: t.id, label: t.name + ' · 版本 ' + t.version }))}
            onChange={typeId => edit({ ...draft, typeId, version: types.data?.find(t => t.id === typeId)?.version ?? 0,
              endpoints: draft.endpoints.map(e => ({ ...e, capabilities: [] })) })} /></label> :
            <label className={s.field}>类型版本<Select aria-label="类型版本" value={draft.version} disabled={!latest || latest.version === detail?.version}
              options={Array.from(new Set([detail?.version, latest?.version].filter(Boolean))).map(value => ({ value, label: '版本 ' + value }))}
              onChange={version => edit({ ...draft, version })} /></label>}
        </div>
        {schema && <Contract value={schema} />}
        <Series label="端点" items={draft.endpoints} template={endpoint} limit={32} change={endpoints => edit({ ...draft, endpoints })}>
          {(e, set, n) => <>
            {e.id && <CopyableID value={e.id} label="复制端点标识" />}
            <div className={s.fields}>
              <label className={s.field}>端点名称<Input aria-label={'端点' + n + '名称'} maxLength={80} value={e.label} onChange={ev => set({ ...e, label: ev.target.value })} /></label>
              <label className={s.field}>协议<Select aria-label={'端点' + n + '协议'} value={e.transport}
                options={['https', 'mqtts', 'wss', 'ssh', 'tcp'].map(value => ({ value, label: value.toUpperCase() }))}
                onChange={transport => set({ ...e, transport })} /></label>
              <label className={s.field}>主机<Input aria-label={'端点' + n + '主机'} value={e.host} placeholder="域名或 IP 地址" maxLength={253}
                onChange={ev => set({ ...e, host: ev.target.value })} /></label>
              <label className={s.field}>端口<InputNumber min={1} max={65535} precision={0} value={e.port} onChange={port => set({ ...e, port: port ?? 0 })} /></label>
            </div>
            <label className={s.field}>绑定能力<Select mode="multiple" showSearch={{ optionFilterProp: 'label' }} aria-label={'端点' + n + '绑定能力'} options={capabilities(schema)} value={e.capabilities}
              onChange={values => set({ ...e, capabilities: values })} /></label>
            {e.capabilities.some(v => !capabilities(schema).some(option => option.value === v)) &&
              <Alert type="warning" title="有能力在目标版本中已移除，请解除相应绑定" showIcon />}
          </>}
        </Series>
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!draft.name.trim() || !draft.typeId} onClick={() => review(draft)}>预览登记影响</Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined); setKind(null) }}>取消</Button>
        </div>
      </div>
    </Panel> : canRead ? <>
      {node ? <div className={s.actions}>
        {!hasReturn && <Button onClick={() => navigate('/console/nodes', true)}>全部节点</Button>}
        <Button onClick={() => { void list.reload(); void access.reload(); profile.reload() }}>刷新节点详情</Button>
        {list.data && !selected ? <Alert type="warning" title="原节点不可用或无详情权限" /> :
          profile.error ? <Alert type="error" title={profile.error} /> : !detail && !list.error && <LoadState state="loading" />}
      </div> : <Panel title="已登记节点" extra={<Button disabled={busy} onClick={() => { void list.reload(); void types.reload(); void access.reload() }}>刷新</Button>}>
        <Input aria-label="搜索节点" placeholder="名称或标识" allowClear value={keyword} onChange={e => search(e.target.value)} />
        {!matches ? !list.error && <LoadState state="loading" /> : !matches.length ? <LoadState state="empty" /> :
          matches.map(n => <div key={n.id} data-list-row={n.id} className={s.row}>
            <div className={s.grow}><strong>{n.name}</strong> · {kinds[n.kind]} · 修订 {n.revision}<div><CopyableID value={n.id} label="复制节点标识" /></div></div>
            <Button disabled={busy} onClick={() => navigate(nodeHref('/console/nodes', n.id))}>节点详情</Button>
          </div>)}
      </Panel>}
      {detail && <Panel title={detail.name}>
        <div className={s.stack}>
          <Onboarding key={detail.id} client={client} account={account} node={detail} caps={access.data}
            properties={detail.schema.properties.length} refresh={() => { void access.reload(); void list.reload() }} />
          <NodeProfile detail={detail} client={client} canReadType={has(account, 'nodes.types')}
            typeName={types.data?.find(t => t.id === detail.typeId && t.version === detail.version)?.name} />
          {Extension && <Extension key={detail.id + ':' + detail.revision} {...context} node={detail} />}
          {manage && <div className={s.actions}>
            <Button type="primary" disabled={busy} onClick={() => begin({ action: 'update', id: detail.id, revision: detail.revision, name: detail.name,
              typeId: detail.typeId, version: detail.version, endpoints: detail.endpoints })}>编辑节点</Button>
            <Button danger loading={busy} onClick={() => review({ ...blank, id: detail.id, revision: detail.revision, action: 'retire' })}>删除节点</Button>
          </div>}
        </div>
      </Panel>}
    </> : <Alert showIcon type="info" title="已授权登记，查看节点需单独授权" />}
    {plan && (plan.change.action === 'retire' && plan.impact.referenced
      ? <Review open title="无法删除" action="知道了" close={close} confirm={close}><Impact {...plan} /></Review>
      : plan.impact.requiresProof
        ? <Sensitive client={client} title="核对节点变更" danger={plan.change.action === 'retire' ? '删除后保留历史摘要，无法再访问节点详情。' : '修改后已有目标快照将失效。'}
          verify={proof => client.call('nodeReview', { change: plan.change, proof })} submit={submit} close={close}><Impact {...plan} /></Sensitive>
        : <Review open title="登记预览" action="确认登记" error={error} disabled={busy} close={() => { if (!busy) close() }}
          confirm={() => void run(async () => { await submit(''); close() })}><Impact {...plan} /></Review>)}
  </div>
}
