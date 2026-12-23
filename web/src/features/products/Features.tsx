import { Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { ProductChange, ProductFeature } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

const blank: ProductFeature = {
  key: '', label: '', capability: 1, access: 'licensed', entitlement: '', seatMode: 'seat',
  local: false, highRisk: false,
}

export default function Features({ change, update }: { change: ProductChange; update: (next: Partial<ProductChange>) => void }) {
  const items = change.features
  function edit(index: number, patch: Partial<ProductFeature>) {
    update({ features: items.map((f, i) => i === index ? { ...f, ...patch } : f) })
  }
  return <div className={s.stack}>
    <div className={s.note}>未声明的功能不可用。功能和权益标识以小写字母开头，可含数字、点、短横线和下划线。</div>
    {items.map((f, i) => <div className={s.row} key={i}>
      <div className={s.grow}>
        <div className={s.fields}>
          <label className={s.field}>功能名称<Input aria-label="功能名称" value={f.label} maxLength={80}
            onChange={e => edit(i, { label: e.target.value })} /></label>
          <label className={s.field}>功能标识<Input aria-label="功能标识" value={f.key} maxLength={64}
            onChange={e => edit(i, { key: e.target.value })} /></label>
          <label className={s.field}>能力版本<InputNumber aria-label="能力版本" min={1} max={2147483647} precision={0}
            value={f.capability} onChange={v => edit(i, { capability: v ?? 0 })} /></label>
          <label className={s.field}>准入方式<Select aria-label="准入方式" value={f.access}
            options={[{ label: '受限功能', value: 'licensed' }, { label: '免许可', value: 'free' }]}
            onChange={access => edit(i, { access, entitlement: '', seatMode: access === 'free' ? '' : 'seat' })} /></label>
          {f.access === 'licensed' && <>
            <label className={s.field}>权益标识<Input aria-label="权益标识" value={f.entitlement} maxLength={64}
              onChange={e => edit(i, { entitlement: e.target.value })} /></label>
            <label className={s.field}>并发要求<Select aria-label="并发要求" value={f.seatMode}
              options={[{ label: '需要席位', value: 'seat' }, { label: '仅需绑定', value: 'binding' }]}
              onChange={seatMode => edit(i, { seatMode })} /></label>
          </>}
        </div>
        <div className={s.actions}>
          <Checkbox checked={f.highRisk} onChange={e => edit(i, { highRisk: e.target.checked, local: false })}>高风险，在线复核</Checkbox>
          <Checkbox checked={f.local} disabled={f.highRisk} onChange={e => edit(i, { local: e.target.checked })}>本地功能</Checkbox>
          <Button danger onClick={() => update({ features: items.filter((_, n) => n !== i) })}>移除功能</Button>
        </div>
      </div>
    </div>)}
    <div className={s.actions}>
      <Button disabled={items.length >= 128} onClick={() => update({ features: [...items, { ...blank }] })}>添加功能</Button>
      <Checkbox checked={change.grace} onChange={e => update({ grace: e.target.checked })}>允许客户端申请离线宽限</Checkbox>
    </div>
    <div className={s.muted}>仅限双方开启且最近在线确认的本地功能，最长 120 秒。高风险操作始终在线复核。</div>
  </div>
}
