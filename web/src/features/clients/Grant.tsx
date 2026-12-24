import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { ClientField, ClientOperation, ClientScope, FieldSpec, SceneOperation } from '../../api/generated'
import type { Client } from '../../api/client'
import { useQuery } from '../../patterns/useQuery'
import { current, option, ProjectChoice, replaceAt, schema, templateFor, version } from '../scenes/common'
import s from '../../patterns/Fields.module.css'

const local = (time: number) => time ? new Date(time - new Date(time).getTimezoneOffset() * 60000).toISOString().slice(0, 16) : ''
const operationKey = (item: ClientOperation) => item.key + '.' + item.version
const match = (o: SceneOperation, item: ClientOperation) => item.key === o.ref.key && item.version === o.ref.version
const fieldKey = (f: ClientField) => f.role + '.' + f.field
const none = { operations: [], events: [], properties: [] }

export function newGrant(memberId: string): ClientScope {
  return { ...none, memberId, projectId: '', instanceId: '', bindingRevision: 0, startsAt: 0,
    expiresAt: Math.floor(Date.now() / 60000) * 60000 + 86400000, ratePerMinute: 6, quota: 100, timeoutSeconds: 30 }
}

function InputPolicy({ base, value, change }: {
  base: FieldSpec; value?: FieldSpec; change: (v?: FieldSpec) => void
}) {
  return <div className={s.stack}>
    <Checkbox checked={!!value} disabled={base.required} onChange={e => change(e.target.checked ? base : undefined)}>{schema(base)}</Checkbox>
    {value && <div className={s.fields}>
      {['integer', 'number'].includes(base.type) && (['minimum', 'maximum'] as const).map(key => {
        const label = base.key + (key === 'minimum' ? ' 授权下限' : ' 授权上限')
        return <label key={key} className={s.field}>{label}<InputNumber aria-label={label} value={value[key]}
          min={base.minimum ?? undefined} max={base.maximum ?? undefined} precision={base.type === 'integer' ? 0 : undefined}
          onChange={v => change({ ...value, [key]: v ?? base[key] })} /></label>
      })}
      {base.type === 'string' && <>
        <label className={s.field}>最多字符<InputNumber aria-label={base.key + ' 最多字符'} min={1} max={base.maxLength}
          precision={0} value={value.maxLength} onChange={n => change({ ...value, maxLength: n ?? base.maxLength })} /></label>
        <label className={s.field}>允许值<Select mode={base.choices?.length ? 'multiple' : 'tags'} aria-label={base.key + ' 允许值'}
          options={base.choices?.map(k => option(k))} value={value.choices ?? []} onChange={choices => change({ ...value, choices })} /></label>
      </>}
      {!base.required && <Checkbox checked={value.required} onChange={e => change({ ...value, required: e.target.checked })}>设为必填</Checkbox>}
    </div>}
  </div>
}

function OperationPolicy({ base, item, update }: {
  base: SceneOperation; item: ClientOperation; update: (v: ClientOperation) => void
}) {
  return <div className={s.note}>
    <strong>{base.name} · {version(base.ref)}</strong> · 操作时限 {base.timeoutSeconds} 秒
    <div className={s.stack}>
      {base.inputs?.map(f => <InputPolicy key={f.key} base={f} value={item.inputs.find(v => v.key === f.key)}
        change={next => {
          const rest = item.inputs.filter(v => v.key !== f.key)
          update({ ...item, inputs: next ? [...rest, next] : rest })
        }} />)}
      {!!base.outputs?.length && <label className={s.field}>可见输出
        <Select mode="multiple" aria-label={version(base.ref) + ' 可见输出'} value={item.outputs}
          options={base.outputs.map(f => option(f.key, schema(f)))} onChange={outputs => update({ ...item, outputs })} />
      </label>}
    </div>
  </div>
}

export function Grant({ value: g, client, set }: { value: ClientScope; client: Client; set: (v: ClientScope) => void }) {
  const patch = (p: Partial<ClientScope>) => set({ ...g, ...p })
  const { data, error } = useQuery(client, 'sceneCatalog', { id: g.projectId }, !!g.projectId)
  const instances = data?.instances.filter(v => !v.disabled) ?? []
  const room = instances.find(v => v.id === g.instanceId)
  const template = room && data && templateFor(data.templates, room)
  const operations = room ? data?.operations.filter(o => o.ref.instanceId === room.id && o.source === 'APP' && current(room, o)) ?? [] : []
  const fields = template?.roles?.flatMap(r => r.fields.filter(f => /^(property|event)\./.test(f))
    .map(field => ({ role: r.key, field }))) ?? []
  function pick(kind: 'properties' | 'events', label: string, source: ClientField[]) {
    if (!source.length) return null
    return <label className={s.field}>{label}
      <Select aria-label={label} mode="multiple" value={g[kind].map(fieldKey)} options={source.map(f => option(fieldKey(f), f.role + ' · ' + f.field))}
        onChange={(keys: string[]) => patch({ [kind]: source.filter(f => keys.includes(fieldKey(f))) })} />
    </label>
  }
  function limit(key: 'ratePerMinute' | 'quota' | 'timeoutSeconds', label: string, max: number) {
    return <label className={s.field}>{label}
      <InputNumber aria-label={label} min={1} max={max} precision={0} value={g[key]} onChange={n => patch({ [key]: n ?? 1 })} />
    </label>
  }
  return <>
    <ProjectChoice client={client} label="授权项目" value={g.projectId}
      choose={projectId => patch({ ...none, projectId, instanceId: '', bindingRevision: 0 })} />
    {error && <Alert type="error" title={error} />}
    {data && <label className={s.field}>授权实例
      <Select aria-label="授权实例" value={room?.id} placeholder="选择一个有效实例"
        options={instances.map(v => option(v.id, v.name + ' · 修订 ' + v.revision))}
        onChange={instanceId => patch({ ...none, instanceId, bindingRevision: instances.find(v => v.id === instanceId)?.revision ?? 0 })} />
    </label>}
    {room && <>
      {operations.length ? <label className={s.field}>应用操作版本
        <Select aria-label="应用操作版本" mode="multiple" maxCount={16} value={g.operations.map(operationKey)}
          options={operations.map(o => option(o.ref.key + '.' + o.ref.version, o.name + ' · ' + version(o.ref)))}
          onChange={(keys: string[]) => patch({ operations: operations.filter(o => keys.includes(o.ref.key + '.' + o.ref.version))
            .map(o => g.operations.find(item => match(o, item)) ?? { key: o.ref.key, version: o.ref.version, inputs: o.inputs ?? [], outputs: [] }) })} />
      </label> : <Alert type="info" title="此实例尚未发布应用入口。可在场景与操作中选择控制端应用作为来源。" />}
      {g.operations.map((v, i) => {
        const base = operations.find(o => match(o, v))
        return base && <OperationPolicy key={operationKey(v)} base={base} item={v} update={item => patch({ operations: replaceAt(g.operations, i, item) })} />
      })}
      {pick('properties', '可读属性', fields.filter(f => f.field.startsWith('property.')))}
      {pick('events', '订阅字段', fields)}
      <div className={s.muted}>仅开放所选版本和字段。参数可进一步缩小，实际时限取授权与操作时限中的较小值。</div>
    </>}
    <div className={s.fields}>
      <label className={s.field}>生效时间（留空立即生效）<Input aria-label="生效时间" type="datetime-local" value={local(g.startsAt)}
        onChange={e => patch({ startsAt: Date.parse(e.target.value) || 0 })} /></label>
      <label className={s.field}>失效时间<Input aria-label="失效时间" type="datetime-local" value={local(g.expiresAt)}
        onChange={e => patch({ expiresAt: Date.parse(e.target.value) || 0 })} /></label>
      {limit('ratePerMinute', '每分钟调用次数', 6000)}
      {limit('quota', '调用总配额', 1000000000)}
      {limit('timeoutSeconds', '超时秒数', 3600)}
    </div>
    <Button type="link" href="/console/scenes" target="_blank" rel="noopener noreferrer">在新页面查看场景与操作</Button>
  </>
}
