import { Alert, Button, Input, InputNumber, Select } from 'antd'
import type { FieldSpec, SceneInstance, SceneRole, SceneTemplate } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { capabilities } from '../inventory/labels'
import { option, replaceAt, templateFor, type Edit } from './common'
import { Parameters } from './Parameters'
import type { useRoleTypes } from './useRoleTypes'
import s from '../../patterns/Fields.module.css'

function extend(fields: FieldSpec[], more: FieldSpec[]) {
  return [...fields, ...more.filter(f => !fields.some(v => v.key === f.key))]
}

export function Template({ types, draft, update }: Edit & { types: ReturnType<typeof useRoleTypes> }) {
  const t = draft.template!
  const roles = t.roles ?? []
  const set = (patch: Partial<SceneTemplate>) => update({ ...draft, template: { ...t, ...patch } })
  const { devices, message } = types
  return <div className={s.stack}>
    <label className={s.field}>模板名称<Input aria-label="模板名称" maxLength={80} value={t.name} onChange={e => set({ name: e.target.value })} /></label>
    {(types.allowed || roles.length > 0) && <>
      <div className={s.actions}>
        <strong>设备角色</strong>
        {types.allowed && <Button disabled={!!message || roles.length >= 32}
          onClick={() => set({ roles: [...roles, { key: '', typeId: '', capability: 0, count: 1, fields: [] }] })}>添加设备角色</Button>}
      </div>
      <p className={s.muted}>角色指定设备类型和能力。人员的查看、控制和自动化权限需单独授予。纯计算模板可以不添加设备。</p>
      {message ? <>
        <Alert type={types.failed ? 'warning' : 'info'} title={message} />
        {roles.map((r, i) => r.typeId && <div className={s.note} key={i}>
          {r.key} × {r.count} · {r.typeId} v{r.capability} · {r.fields.join('、')}
        </div>)}
        <div className={s.actions}>
          {types.reload && <Button onClick={types.reload}>重新读取类型</Button>}
          {roles.length === 1 && !roles[0]!.typeId && <Button onClick={() => set({ roles: [] })}>取消添加设备角色</Button>}
        </div>
      </> : roles.map((r,i) => {
        const patch = (v: Partial<SceneRole>) => set({ roles: replaceAt(roles, i, { ...r, ...v }) })
        const def = devices.find(v => v.id === r.typeId && v.version === r.capability)
        const actions = def?.schema.actions?.filter(v => v.risk === 'normal' && r.fields.includes('action.' + v.key)) ?? []
        const label = '角色' + (i + 1)
        return <div className={s.note} key={i}>
          <div className={s.fields}>
            <label className={s.field}>角色标识<Input aria-label={label + '标识'} placeholder="例如 lamp" value={r.key} onChange={e => patch({ key: e.target.value })} /></label>
            <label className={s.field}>设备类型与能力版本
              <Select aria-label={label + '类型'} value={r.typeId ? r.typeId + '.' + r.capability : undefined}
                placeholder="选择已发布类型" options={devices.map(v => option(v.id + '.' + v.version, v.name + ' · v' + v.version))}
                onChange={id => {
                  const type = devices.find(v => v.id + '.' + v.version === id)
                  if (type) patch({ typeId: type.id, capability: type.version, fields: [] })
                }} />
            </label>
            <label className={s.field}>数量<InputNumber aria-label={label + '数量'} min={1} max={64} precision={0} value={r.count} onChange={v => patch({ count: v ?? 1 })} /></label>
            <label className={s.field}>允许的能力
              <Select mode="multiple" aria-label={label + '能力'} placeholder="属性、事件或普通动作" value={r.fields}
                options={def ? capabilities({ properties: def.schema.properties ?? [], events: def.schema.events ?? [],
                  actions: (def.schema.actions ?? []).filter(a => a.risk === 'normal') }) : []}
                onChange={fields => patch({ fields })} />
            </label>
          </div>
          <div className={s.actions}>
            {actions.map(a => <Button size="small" key={a.key} onClick={() => set({ inputs: extend(t.inputs ?? [], a.inputs ?? []), outputs: extend(t.outputs ?? [], a.outputs ?? []) })}>导入 {a.key} 的参数和输出</Button>)}
            <Button size="small" danger onClick={() => set({ roles: roles.filter((_,j) => j !== i) })}>移除{label}</Button>
          </div>
        </div>
      })}
    </>}
    <Parameters label="输入参数" specs={t.inputs ?? []} change={inputs => set({ inputs })} />
    <Parameters label="输出字段" specs={t.outputs ?? []} change={outputs => set({ outputs })} />
  </div>
}

export function Bindings({ client, catalog, detail, draft, update }: Edit) {
  const v = draft.instance!
  const t = templateFor(catalog.templates, v)
  const set = (patch: Partial<SceneInstance>) => update({ ...draft, instance: { ...v, ...patch } })
  const roles = t?.roles ?? []
  const bindings = v.bindings ?? []
  const nodes = useRead(client, 'nodeList', !!roles.length)
  const links = detail.references.filter(r => r.environment === v.environment && !r.resource.retired && !r.resource.historical)
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>实例名称<Input aria-label="实例名称" maxLength={80} value={v.name} onChange={e => set({ name: e.target.value })} /></label>
      <label className={s.field}>项目环境<Select aria-label="项目环境" disabled={!!v.id} value={v.environment || undefined} placeholder="选择环境"
        options={detail.environments.map(e => option(e.id,e.name))} onChange={environment => set({ environment, bindings: [] })} /></label>
      <label className={s.field}>模板版本<Select aria-label="模板版本" value={t && t.id + '.' + t.version} placeholder="选择模板"
        options={catalog.templates.map(t => option(t.id + '.' + t.version, t.name + ' · v' + t.version))}
        onChange={id => {
          const next = catalog.templates.find(v => v.id + '.' + v.version === id)
          if (next) set({ templateId: next.id, templateVersion: next.version, bindings: [] })
        }} /></label>
    </div>
    {nodes.error && <Alert type="error" title={nodes.error} />}
    {roles.map(r => {
      const selected = bindings.filter(b => b.role === r.key)
      // A device can have multiple project entries, but only one binding in the whole instance.
      const eligible = links.filter(link => !bindings.some(b => b.target === link.resource.id && (b.role !== r.key || b.reference !== link.id)) &&
        link.capability === r.capability && link.purposes.includes('READ') &&
        r.fields.every(f => link.fields.includes(f)) && nodes.data?.some(n => n.id === link.resource.id && !n.retired &&
          n.typeId === r.typeId && n.version === r.capability && n.revision === link.resource.revision))
      const available = new Set(eligible.map(link => link.resource.id)).size
      function change(refs: string[]) {
        // Never rebuild untouched bindings from a partial or still-loading node list.
        const next = bindings.filter(b => b.role !== r.key || refs.includes(b.reference))
        for (const link of eligible) {
          if (!refs.includes(link.id) || next.some(b => b.target === link.resource.id)) continue
          next.push({ role: r.key, reference: link.id, entry: link.entry, target: link.resource.id, targetRevision: link.resource.revision })
        }
        set({ bindings: next })
      }
      return <div key={r.key} className={s.field}>
        <span>{r.key} · v{r.capability} · 已绑定 {selected.length} / {r.count} 台</span>
        <Select aria-label={'绑定 ' + r.key} mode="multiple" maxCount={r.count} placeholder="选择项目中的设备引用"
          value={selected.map(b => b.reference)} loading={!nodes.data && !nodes.error}
          options={eligible.map(l => option(l.id, l.resource.name + ' · ' + l.entry))}
          onChange={change} />
        <span className={s.muted}>{r.fields.join(' · ')}</span>
        {nodes.data && available < r.count && <Alert type="warning" title="可选设备不足。请到项目管理核对引用、字段、设备版本和读取权限。" />}
      </div>
    })}
  </div>
}
