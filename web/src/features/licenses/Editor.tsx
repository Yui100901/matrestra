import { newRequestId } from '../../api/requestId'
import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { License, LicenseChange, LicenseLimits, Product } from '../../api/generated'
import { Panel } from '../../ui'
import { at, duration, titles } from './policy'
import Cutover, { blankCutover, ready } from './Cutover'
import s from '../../patterns/Fields.module.css'

type Props = {
  draft: LicenseChange
  product?: Product
  current?: License
  edit: (value?: LicenseChange) => void
  check: () => void
  park: () => void
  latest: () => void
  busy: boolean
}

function Limits({ value, edit }: { value: LicenseLimits; edit: (patch: Partial<LicenseLimits>) => void }) {
  return <div className={s.fields}>
    <label className={s.field}>绑定上限，0 表示不限<InputNumber aria-label="绑定上限" min={0} max={2147483647}
      precision={0} value={value.bindingLimit} onChange={v => edit({ bindingLimit: v ?? -1 })} /></label>
    <label className={s.field}>并发上限，0 表示不限<InputNumber aria-label="并发上限" min={0} max={2147483647}
      precision={0} value={value.seatLimit} onChange={v => edit({ seatLimit: v ?? -1 })} /></label>
  </div>
}

function Interval({ seconds, update }: { seconds: number; update: (seconds: number) => void }) {
  const [unit, set] = useState(() => seconds % 3600 === 0 ? 3600 : seconds % 60 === 0 ? 60 : 1)
  const amount = seconds / unit
  return <div className={s.fields}>
    <label className={s.field}>时长<InputNumber aria-label="时长" value={amount} min={1} max={Math.floor(253402300799 / unit)}
      precision={0} onChange={v => update((v ?? 0) * unit)} /></label>
    <label className={s.field}>单位<Select aria-label="时长单位" value={unit}
      options={[{ value: 86400, label: '天' }, { value: 3600, label: '小时' }, { value: 60, label: '分钟' }, { value: 1, label: '秒' }]}
      onChange={v => { set(v); update(amount * v) }} /></label>
  </div>
}

export default function Editor({ draft: c, product, current, edit, check, park, latest, busy }: Props) {
  const { terms, limits } = c
  const choices = [...new Set(product?.features.filter(f => f.access === 'licensed').map(f => f.entitlement))]
  const patch = (value: Partial<LicenseChange>) => edit({ ...c, ...value })
  const invalid = !!((limits && (limits.bindingLimit < 0 || limits.seatLimit < 0)) ||
    (terms && (!terms.entitlements.length || terms.bindingLimit < 0 || terms.seatLimit < 0 ||
      (c.cutover ? !ready(c.cutover) : terms.durationSeconds < 1) || !c.count || c.count > 1000)) ||
    (c.action === 'transfer' && !c.destination?.trim()) ||
    (['renew', 'shorten'].includes(c.action) && (!c.seconds || c.seconds < 1)))
  const stale = current && current.revision !== c.revision
  return <Panel title={titles[c.action] + ' · ' + (product?.name || c.productId)}>
    <div className={s.stack}>
      {current && <>
        <div className={s.code}>许可 {current.id}</div>
        <div className={s.note}>修订 {current.revision} · 当前时长 {duration(current.terms.durationSeconds)} · 截止 {at(current.expiresAt)}</div>
        {stale && <Alert type="warning" showIcon title={'修订已从 ' + c.revision + ' 变为 ' + current.revision + '，请重新核对'}
          action={<Button disabled={busy} onClick={() => patch({ revision: current.revision, requestId: newRequestId() })}>使用最新修订</Button>} />}
      </>}
      {terms && <>
        <Checkbox checked={!!c.cutover} onChange={e => patch({ count: 1, cutover: e.target.checked ? blankCutover() : undefined,
          terms: { ...terms, durationSeconds: e.target.checked ? 0 : 30 * 86400 } })}>旧许可转入</Checkbox>
        {c.cutover ? <Cutover value={c.cutover} edit={cutover => patch({ cutover })} /> : <>
          <label className={s.field}>签发份数<InputNumber aria-label="签发份数" min={1} max={1000} precision={0} value={c.count}
            onChange={count => patch({ count: count ?? 0 })} /></label>
          <Interval seconds={terms.durationSeconds} update={durationSeconds => patch({ terms: { ...terms, durationSeconds } })} />
        </>}
        <Limits value={terms} edit={values => patch({ terms: { ...terms, ...values } })} />
        <div className={s.field}>授予权益
          {product ? choices.length > 0 ? <div className={s.actions}>{choices.map(key =>
            <Checkbox key={key} checked={terms.entitlements.includes(key)}
              onChange={e => patch({ terms: { ...terms, entitlements: e.target.checked ?
                [...terms.entitlements, key] : terms.entitlements.filter(k => k !== key) } })}>{key}</Checkbox>)}</div> :
            <div className={s.muted}>此产品尚未配置受限功能。</div> :
            <Select mode="tags" aria-label="输入权益标识" value={terms.entitlements}
              onChange={entitlements => patch({ terms: { ...terms, entitlements } })} />}
        </div>
      </>}
      {limits && <Limits value={limits} edit={values => patch({ limits: { ...limits, ...values } })} />}
      {c.seconds !== undefined && <Interval seconds={c.seconds} update={seconds => patch({ seconds })} />}
      {c.action === 'transfer' && <label className={s.field}>目标安装标识
        <Input aria-label="目标安装标识" value={c.destination ?? ''} maxLength={80}
          onChange={e => patch({ destination: e.target.value.trim() })} />
        <span className={s.muted}>从同一产品的安装实例中选择已准入且尚未绑定的目标。</span></label>}
      {c.action === 'cleanup' && <div className={s.note}>仅清理该条已归档的许可。将保留清理操作的审计。</div>}
      {terms && !c.cutover && <div className={s.muted}>条款可暂存在当前页面，离开或刷新后清除。暂存不会签发许可或密钥。</div>}
      <div className={s.actions}>
        {terms && !c.cutover && <Button disabled={busy} onClick={park}>暂存条款</Button>}
        <Button type="primary" aria-label="预览变更" aria-busy={busy} loading={busy} disabled={busy || invalid || !!stale} onClick={check}>预览变更</Button>
        {current && <Button disabled={busy} onClick={latest}>核对最新修订</Button>}
        <Button disabled={busy} onClick={() => edit()}>取消</Button>
      </div>
    </div>
  </Panel>
}
