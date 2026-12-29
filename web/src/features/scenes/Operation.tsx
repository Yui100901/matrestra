import { useState } from 'react'
import { Alert, Button, Input, InputNumber, Select } from 'antd'
import type { Client } from '../../api/client'
import type { FieldSpec, GraphNode, SceneChild, SceneEffect, SceneInstance, SceneOperation, SceneRole, SceneTemplate } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { actionOutputIssue, defaultArguments, endFields } from './arguments'
import type { useFlow } from './useFlow'
import { Arguments, Projection, useArgumentIssue } from './Parameters'
import { actionRoles } from './projection'
import { current, keyOf, option, ProjectChoice, replaceAt, sources, templateFor, version, type Edit } from './common'
import s from '../../patterns/Fields.module.css'

type Ends = { ends: GraphNode[]; outputs: FieldSpec[] }
function available({ ends, outputs }: Ends, id: string) {
  return endFields(outputs, ends.find(n => n.id === id))
}

function End({ ends, value, change }: { ends: GraphNode[]; value: string; change: (v: string) => void }) {
  return <label className={s.field}>成功出口
    <Select aria-label="成功出口" value={value || undefined} placeholder="选择结束节点" options={ends.map(n => option(n.id, n.label || n.id))} onChange={change} />
  </label>
}

function Effect({ client, instance, roles, used, item, flow, fields, output, change }: {
  client: Client; instance: SceneInstance; roles: SceneRole[]; item: SceneEffect; flow: boolean
  used: Set<string>
  fields: FieldSpec[]; output: Ends; change: (v: SceneEffect) => void
}) {
  const role = roles.find(r => r.key === item.role)
  const id = instance.bindings?.find(b => b.role === item.role)?.target ?? ''
  const node = useQuery(client,'nodeDetail',{ id }, !!id)
  const actions = node.data?.schema.actions?.filter(a => a.risk === 'normal' && role?.fields.includes('action.' + a.key)) ?? []
  const selected = actions.find(a => a.key === item.action)
  const values = flow ? available(output, item.end) : fields
  const outputIssue = !flow && selected ? actionOutputIssue(output.outputs, selected.outputs ?? []) : undefined
  return <div className={s.stack}>
    <div className={s.fields}>
      {flow && <End ends={output.ends} value={item.end} change={end => change({ ...item, end, inputs: [] })} />}
      <label className={s.field}>设备角色<Select aria-label="动作角色" value={item.role || undefined}
        placeholder="选择角色" options={actionRoles(roles, flow).map(r => ({
          ...option(r.key, r.key + ' · ' + r.count + ' 台'), disabled: item.role !== r.key && used.has(r.key),
        }))}
        onChange={role => change({ ...item, role, action: '', inputs: [] })} /></label>
      <label className={s.field}>设备动作<Select aria-label="设备动作" value={item.action || undefined} disabled={!role}
        placeholder="选择已允许的动作" options={actions.map(a => option(a.key))} onChange={action => {
          const spec = actions.find(v => v.key === action)
          const inputs = defaultArguments(values, spec?.inputs ?? [])
          change({ ...item, action, inputs })
        }} /></label>
    </div>
    {node.error && <Alert type="error" title={node.error} action={<Button onClick={node.reload}>重新读取动作</Button>} />}
    {item.action && id && !node.data && !node.error && <div className={s.muted}>正在读取动作参数…</div>}
    {item.action && <Arguments from={values} to={selected && (selected.inputs ?? [])} outputIssue={outputIssue}
      values={item.inputs ?? []} change={inputs => change({ ...item,inputs })} />}
  </div>
}

function Child({ client, project, output, item, timeout, change }: {
  client: Client; project: string; output: Ends; item: SceneChild; timeout: number; change: (next: SceneChild) => void
}) {
  const [id, choose] = useState(project)
  const list = useQuery(client,'sceneCatalog',{ id },!!id)
  const items = list.data?.operations.filter(o => o.source === 'FLOW_CALL' && o.callerProject === project &&
    list.data?.instances.some(v => v.id === o.ref.instanceId && current(v,o))) ?? []
  const op = items.find(v => keyOf(v.ref) === keyOf(item.operation))
  // A retained pin can belong to a different project. Only infer a stale
  // version when the target instance is actually visible in this catalog.
  const known = list.data?.instances.some(v => v.id === item.operation.instanceId)
  const issue = op && op.timeoutSeconds > timeout ? '子操作时限为 ' + op.timeoutSeconds + ' 秒，超过总时限，请调整总时限或改选子操作。' :
    !op && known ? '所选子操作已停用、绑定已变化或不再允许当前项目调用，请重新选择或移除。' : ''
  useArgumentIssue(!!issue)
  return <div className={s.stack}>
    <div className={s.fields}>
      <End ends={output.ends} value={item.end} change={end => change({ ...item,end,inputs: [] })} />
      <ProjectChoice label="被调用项目" client={client} value={id} choose={value => {
        choose(value); change({ ...item, operation: { instanceId: '', key: '', version: 0 }, inputs: [] })
      }} />
      <label className={s.field}>已授权的子操作
        <Select aria-label="子操作版本" value={item.operation.key ? keyOf(item.operation) : undefined}
          placeholder="选择实例与版本" options={items.map(o => option(keyOf(o.ref), (list.data?.instances.find(v => v.id === o.ref.instanceId)?.name ?? '') + ' · ' + version(o.ref)))}
          onChange={key => {
            const child = items.find(c => keyOf(c.ref) === key)
            if (child) change({ ...item, operation: child.ref, inputs: [] })
          }} />
      </label>
    </div>
    {list.error && <Alert type="error" title={list.error} action={<Button onClick={list.reload}>重新读取子操作</Button>} />}
    {issue && <Alert type="warning" title={issue} />}
    {!op && !issue && item.operation.key && <div className={s.muted}>已固定 {version(item.operation)}。跨项目调整时，请重新选择被调用项目。</div>}
    {(op || item.operation.key && !list.data && !list.error) &&
      <Arguments from={available(output,item.end)} to={op && (op.inputs ?? [])} values={item.inputs ?? []} change={inputs => change({ ...item,inputs })} />}
  </div>
}

function Trigger({ roles, operation: o, change }: {
  roles: SceneRole[]; operation: SceneOperation; change: (patch: Partial<SceneOperation>) => void
}) {
  const t = o.trigger ?? { role: '', field: '', kind: '' }
  const fields = roles.filter(r => r.count === 1).flatMap(r => r.fields.filter(f => /^(event|property)\./.test(f))
    .map(field => ({ role: r.key, field })))
  return <div className={s.fields}>
    <label className={s.field}>事件来源<Select aria-label="事件来源" value={t.field ? t.role + '.' + t.field : undefined}
      placeholder="选择单台设备的字段" options={fields.map(v => option(v.role + '.' + v.field, v.role + ' · ' + v.field))}
      onChange={key => {
        const v = fields.find(f => f.role + '.' + f.field === key)
        if (v) change({ trigger: { ...v, kind: v.field.startsWith('event.') ? 'event' : 'sustained' } })
      }} /></label>
    {t.field.startsWith('property.') && <label className={s.field}>触发时机<Select aria-label="触发时机" value={t.kind}
      options={[option('sustained','持续超限'), option('recovery','解除告警')]} onChange={kind => change({ trigger: { ...t, kind } })} /></label>}
  </div>
}

const blankEffect = (end = ''): SceneEffect => ({ role: '', action: '', end, inputs: [] })
export function fresh(v: SceneInstance, t: SceneTemplate, devices: boolean): SceneOperation {
  const direct = devices && actionRoles(t.roles ?? [], false).length > 0
  return {
    ref: { instanceId: v.id, key: '', version: 1 }, name: '', bindingRevision: v.revision,
    disabled: false, source: 'API', callerProject: '', trigger: null, kind: direct ? 'action' : 'flow',
    graphId: '', graphVersion: 0, entry: '', inputs: t.inputs ?? [], outputs: t.outputs ?? [],
    effects: direct ? [blankEffect()] : [], children: [], timeoutSeconds: 60, concurrency: 1, maxExpanded: 16,
  }
}

export default function Operation({ client, catalog, draft, update, detail, availability, prepare }: Edit & {
  availability: ReturnType<typeof useFlow>
  prepare?: () => void
}) {
  const o = draft.operation!
  // Child owns the selected project and its catalog query. An array index
  // would move that state to the next operation after a preceding removal.
  const [childKeys, setChildKeys] = useState(() => (o.children ?? []).map((_, i) => i))
  const instance = catalog.instances.find(i => i.id === o.ref.instanceId)
  const t = instance && templateFor(catalog.templates, instance)
  if (!instance || !t) return null
  const flow = o.kind === 'flow'
  const { versions, entries, ends, issue, guide, loading, pending, retry } = availability
  const output = { ends, outputs: o.outputs ?? [] }
  const effects = o.effects ?? []
  const used = new Set(effects.map(e => e.role))
  const children = o.children ?? []
  const roles = t.roles ?? []
  const kinds = [catalog.devices && option('action','单台动作'),catalog.flows && option('flow','固定流程')].filter(v => !!v)
  const set = (patch: Partial<SceneOperation>) => {
    if (patch.children?.length === 0) setChildKeys([])
    update({ ...draft, operation: { ...o, ...patch } })
  }
  function addChild() {
    setChildKeys([...childKeys, (childKeys.at(-1) ?? -1) + 1])
    set({ children: [...children, { end: ends[0]?.id ?? '', operation: { instanceId: '', key: '', version: 0 }, inputs: [] }] })
  }
  function removeChild(index: number) {
    setChildKeys(childKeys.filter((_, i) => i !== index))
    set({ children: children.filter((_, i) => i !== index) })
  }
  function pin(graphId: string, graphVersion: number) {
    // Returning to a previous version while another read is pending must await a fresh result.
    availability.reloadVersion()
    set({ graphId, graphVersion, entry: '', effects: [], children: [] })
  }
  const reference = (key: string) => {
    const versions = catalog.operations.filter(v => v.ref.instanceId === instance.id && v.ref.key === key)
    set({ ref: { ...o.ref, key, version: 1 + Math.max(0, ...versions.map(v => v.ref.version)) } })
  }
  return <div className={s.stack}>
    <div className={s.note}>{instance.name} · 绑定修订 {instance.revision} · {t.name} v{t.version}</div>
    <div className={s.fields}>
      <label className={s.field}>操作名称<Input aria-label="操作名称" value={o.name} maxLength={80} onChange={e => set({ name: e.target.value })} /></label>
      <label className={s.field}>操作标识 · 发布 v{o.ref.version}<Input aria-label="操作标识" placeholder="例如 meeting" value={o.ref.key} maxLength={48} onChange={e => reference(e.target.value)} /></label>
      <label className={s.field}>调用来源<Select aria-label="调用来源" value={o.source} options={Object.entries(sources).filter(([k]) => k !== 'RESOURCE_EVENT' || catalog.devices).map(([k,v]) => option(k,v))}
        onChange={source => set({ source, trigger: null, callerProject: '', ...(flow && { entry: '', effects: [], children: [] }), inputs: source === 'RESOURCE_EVENT' ? [] : t.inputs ?? [] })} /></label>
      <label className={s.field}>操作类型<Select aria-label="操作类型" value={o.kind} options={kinds}
        onChange={kind => set({ kind, entry: '', effects: kind === 'action' ? [blankEffect()] : [], children: [], graphId: '', graphVersion: 0 })} /></label>
    </div>
    {o.source === 'FLOW_CALL' && <ProjectChoice label="允许的上游项目" value={o.callerProject} choose={callerProject => set({ callerProject })} client={client} />}
    {o.source === 'RESOURCE_EVENT' && <Trigger roles={roles} operation={o} change={set} />}
    {flow && <>
      <div className={s.fields}>
        <label className={s.field}>固定流程<Select aria-label="固定流程" value={o.graphId || undefined} placeholder="选择已发布流程"
          loading={loading} disabled={!versions.length} options={versions.map(v => option(v.id,v.name + ' · 最新 v' + v.latest))}
          onChange={graphId => pin(graphId, versions.find(v => v.id === graphId)?.latest ?? 0)} /></label>
        <label className={s.field}>流程版本<InputNumber aria-label="流程版本" min={1} precision={0} disabled={!o.graphId} value={o.graphVersion || null}
          max={versions.find(g => g.id === o.graphId)?.latest} onChange={v => pin(o.graphId, v ?? 0)} /></label>
        <label className={s.field}>固定入口<Select aria-label="固定入口" value={o.entry || undefined} placeholder="选择匹配来源的入口"
          disabled={!entries.length} loading={pending} options={entries.map(n => option(n.id,n.label || n.id))} onChange={entry => set({ entry })} /></label>
      </div>
      {issue && <Alert type={retry ? 'error' : loading || pending ? 'info' : 'warning'} title={issue}
        description={guide || retry ? <div className={s.stack}>
          {guide && <div>{guide}{!prepare && '请联系有发布权限的成员准备流程。'}</div>}
          <div className={s.actions}>
            {retry && <Button onClick={retry}>重新读取流程</Button>}
            {guide && prepare && <Button onClick={prepare}>去准备执行图</Button>}
          </div>
        </div> : undefined} />}
    </>}
    <div className={s.fields}>
      {o.source !== 'RESOURCE_EVENT' && <Projection label="开放输入" all={t.inputs ?? []} specs={o.inputs ?? []} change={inputs => set({ inputs })} />}
      <Projection label="开放输出" all={t.outputs ?? []} specs={output.outputs} change={outputs => set({ outputs })} />
    </div>
    {effects.map((item,i) => <div className={s.note} key={i}>
      <Effect client={client} instance={instance} roles={roles} used={used} item={item} flow={flow} fields={o.inputs ?? []} output={output}
        change={value => set({ effects: replaceAt(effects,i,value), entry: flow ? o.entry : value.action })} />
      {flow && <Button size="small" danger onClick={() => set({ effects: effects.filter((_,j) => i !== j) })}>移除动作</Button>}
    </div>)}
    {children.map((item,i) => <div className={s.note} key={childKeys[i]}>
      <Child client={client} project={detail.project.id} output={output} item={item} timeout={o.timeoutSeconds}
        change={value => set({ children: replaceAt(children,i,value) })} />
      <Button size="small" danger onClick={() => removeChild(i)}>移除子操作</Button>
    </div>)}
    {flow && <div className={s.actions}>
      {roles.length > 0 && <Button disabled={!ends.length || effects.length >= actionRoles(roles, true).length}
        onClick={() => set({ effects: [...effects,blankEffect(ends[0]?.id)] })}>添加角色动作</Button>}
      <Button disabled={!ends.length || children.length >= 16} onClick={addChild}>添加子操作</Button>
    </div>}
    <div className={s.fields}>
      <label className={s.field}>总时限（秒）<InputNumber min={1} max={3600} precision={0} aria-label="总时限" value={o.timeoutSeconds} onChange={v => set({ timeoutSeconds: v ?? 1 })} /></label>
      <label className={s.field}>最大并发<InputNumber min={1} max={64} precision={0} aria-label="最大并发" value={o.concurrency} onChange={v => set({ concurrency: v ?? 1 })} /></label>
      <label className={s.field}>累计展开上限<InputNumber min={1} max={128} precision={0} aria-label="累计展开上限" value={o.maxExpanded} onChange={v => set({ maxExpanded: v ?? 1 })} /></label>
    </div>
  </div>
}
