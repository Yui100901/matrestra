import { Series } from '../../patterns/Series'
import { Checkbox, Input, InputNumber, Select } from 'antd'
import type { ActionSpec, EventSpec, FieldSpec, NodeSchema } from '../../api/generated'
import { options } from './labels'
import s from '../../patterns/Fields.module.css'

export { Series }

const types = { string: '字符串', boolean: '布尔值', integer: '整数', number: '数值' }
function blank(type = 'number'): FieldSpec {
  return { type, key: '', required: false, unit: '', maxLength: type === 'string' ? 80 : 0 }
}
function Policy({ item, label, change }: {
  item: { freshSeconds?: number; access?: string }; label: string; change: (v: typeof item) => void
}) {
  return <>
    <label className={s.field}>有效秒数（默认 120）<InputNumber style={{ width: '100%' }} min={1} max={86400} precision={0} value={item.freshSeconds || null}
      aria-label={label + '有效秒数'} onChange={n => change({ ...item, freshSeconds: n ?? 0 })} /></label>
    <label className={s.field}>上报许可<Select aria-label={label + '上报许可'} value={item.access || 'free'}
      options={options({ free: '无需商业许可', licensed: '需要有效许可' })}
      onChange={access => change({ ...item, access })} /></label>
  </>
}
function Fields({ label, values, change, property }: { label: string; property?: boolean; values: FieldSpec[]; change: (v: FieldSpec[]) => void }) {
  return <Series label={label} items={values} template={blank} change={change}>
    {(f, set, n) => <div className={s.fields}>
      <label className={s.field}>字段键<Input aria-label={label + n + '字段键'} maxLength={48} value={f.key} placeholder="例如 temperature"
        onChange={e => set({ ...f, key: e.target.value })} /></label>
      <label className={s.field}>数据类型<Select aria-label={label + n + '数据类型'} options={options(types)} value={f.type}
        onChange={type => set({ ...blank(type), key: f.key, required: f.required, freshSeconds: f.freshSeconds, access: f.access })} /></label>
      {f.type === 'string' && <>
        <label className={s.field}>最多字符<InputNumber min={1} max={4096} precision={0} value={f.maxLength}
          onChange={value => set({ ...f, maxLength: value ?? 0 })} /></label>
        <label className={s.field}>枚举值<Select aria-label={label + n + '枚举值'} mode="tags" maxCount={64} tokenSeparators={[',', '，']}
          placeholder="回车分隔，空为不限" value={f.choices || []} onChange={choices => set({ ...f, choices })} /></label>
      </>}
      {['integer', 'number'].includes(f.type) && <>
        <label className={s.field}>最小值<InputNumber aria-label={label + n + '最小值'} value={f.minimum ?? null}
          placeholder="不限" onChange={minimum => set({ ...f, minimum })} /></label>
        <label className={s.field}>最大值<InputNumber aria-label={label + n + '最大值'} value={f.maximum ?? null}
          placeholder="不限" onChange={maximum => set({ ...f, maximum })} /></label>
        <label className={s.field}>单位<Input value={f.unit} maxLength={32} onChange={e => set({ ...f, unit: e.target.value })} /></label>
      </>}
      {property && <Policy item={f} label={label + n} change={v => set({ ...f, ...v })} />}
      <Checkbox checked={f.required} onChange={e => set({ ...f, required: e.target.checked })}>必填</Checkbox>
    </div>}
  </Series>
}

export default function Schema({ value: v, change }: { value: NodeSchema; change: (schema: NodeSchema) => void }) {
  return <>
    <div className={s.muted}>键以小写英文字母开头，可含数字、下划线和小写字母。上下界包含边界。</div>
    <Fields property label="属性" values={v.properties} change={properties => change({ ...v, properties })} />
    <Series<EventSpec> label="事件" items={v.events} change={events => change({ ...v, events })} template={() => ({ key: '', fields: [] })}>
      {(event, set, n) => <>
        <label className={s.field}>事件键<Input aria-label={'事件' + n + '键'} maxLength={48} value={event.key}
          onChange={e => set({ ...event, key: e.target.value })} /></label>
        <div className={s.fields}><Policy item={event} label={'事件' + n} change={v => set({ ...event, ...v })} /></div>
        <Fields label="事件字段" values={event.fields} change={fields => set({ ...event, fields })} />
      </>}
    </Series>
    <Series<ActionSpec> label="动作" items={v.actions} change={actions => change({ ...v, actions })}
      template={() => ({ key: '', risk: 'normal', access: 'free', inputs: [], outputs: [] })}>
      {(action, set, n) => <>
        <div className={s.fields}>
          <label className={s.field}>动作键<Input aria-label={'动作' + n + '键'} maxLength={48} value={action.key}
            onChange={e => set({ ...action, key: e.target.value })} /></label>
          <label className={s.field}>状态确认属性<Select aria-label={'动作' + n + '状态确认属性'}
            allowClear placeholder="仅以业务回执为准" value={action.confirm || undefined}
            options={action.inputs.filter(f => f.key && f.required && v.properties.some(p =>
              p.key === f.key && p.type === f.type && p.unit === f.unit)).map(f => ({ value: f.key, label: f.key }))}
            onChange={confirm => set({ ...action, confirm })} /></label>
          <label className={s.field}>风险<Select aria-label={'动作' + n + '风险'} value={action.risk}
            options={options({ normal: '普通', high: '高风险' })} onChange={risk => set({ ...action, risk, retrySafe: risk === 'high' ? undefined : action.retrySafe })} /></label>
          <Checkbox disabled={action.risk !== 'normal'} checked={!!action.retrySafe}
            onChange={e => set({ ...action, retrySafe: e.target.checked || undefined })}>明确失败后允许重新预检并重试</Checkbox>
          <label className={s.field}>许可<Select aria-label={'动作' + n + '许可'} value={action.access}
            options={options({ free: '无需商业许可', licensed: '需要有效许可' })} onChange={access => set({ ...action, access })} /></label>
        </div>
        <Fields label="输入" values={action.inputs} change={inputs => set({ ...action, inputs })} />
        <div className={s.muted}>如需核对实际回报，请先添加与属性同键、同类型、同单位的必填输入，再选择状态确认属性。</div>
        <Fields label="输出" values={action.outputs} change={outputs => set({ ...action, outputs })} />
      </>}
    </Series>
  </>
}

function policy(v: FieldSpec | EventSpec) {
  return '有效 ' + (v.freshSeconds || 120) + ' 秒 · ' + (v.access === 'licensed' ? '需许可' : '无需商业许可')
}
function describe(values: FieldSpec[], property = false) {
  return values.map(f => [f.key, types[f.type as keyof typeof types], f.required ? '必填' : '选填', f.unit,
    f.minimum != null ? '≥ ' + f.minimum : '', f.maximum != null ? '≤ ' + f.maximum : '',
    f.maxLength ? '最多 ' + f.maxLength + ' 字符' : '', f.choices?.join('、'), property && policy(f)].filter(Boolean).join(' ')).join('，') || '无'
}

export function Contract({ value: v }: { value: NodeSchema }) {
  return <div className={s.note}>
    <div>属性 · {describe(v.properties, true)}</div>
    {v.events.map(e => <div key={e.key}>事件 {e.key} · {policy(e)} · {describe(e.fields)}</div>)}
    {v.actions.map(a => <div key={a.key}>
      <strong>动作 {a.key}</strong> · {a.risk === 'high' ? '高风险' : '普通'} · {a.access === 'licensed' ? '需许可' : '无需商业许可'}
      {a.retrySafe && <div>明确失败后允许重新预检并重试</div>}
      {a.confirm && <div>状态确认属性 · {a.confirm}</div>}
      <div>输入 · {describe(a.inputs)}</div><div>输出 · {describe(a.outputs)}</div>
    </div>)}
  </div>
}
