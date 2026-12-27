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
  checking: boolean
  setup?: () => void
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

export default function Editor({ draft: c, product, checking, setup, current, edit, check, park, latest, busy }: Props) {
  const { terms, limits } = c
  const choices = [...new Set(product?.features.filter(f => f.access === 'licensed').map(f => f.entitlement))]
  const unavailable = product ? terms?.entitlements.filter(key => !choices.includes(key)) ?? [] : []
  const guidance = checking ? '正在核对该产品的可用权益。' :
    !product ? '无法读取本产品的功能。请向产品管理员确认可用权益，输入标识并按回车添加。' :
    !product.features.length ? '此产品尚未定义功能，签发前请先添加受限功能。' :
    !choices.length ? '此产品仅有免许可功能，签发前请先添加受限功能。' :
    !terms?.entitlements.length ? '请至少勾选一项权益，再预览签发。' : ''
  const patch = (value: Partial<LicenseChange>) => edit({ ...c, ...value })
  const invalid = !!((limits && (limits.bindingLimit < 0 || limits.seatLimit < 0)) ||
    (terms && (checking || unavailable.length > 0 || !terms.entitlements.length || terms.bindingLimit < 0 || terms.seatLimit < 0 ||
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
        <div className={s.field}>授予权益
          {product && <div className={s.muted}>产品修订 {product.revision}</div>}
          {guidance && <div role="status" className={s.note}>{guidance}</div>}
          {!checking && !setup && product && !choices.length && <div className={s.muted}>
            {c.cutover ? '请先在产品中配置功能，再转入旧许可。' : '请联系有该产品功能设置权限的管理员添加权益。'}
          </div>}
          {unavailable.length > 0 && <Alert type="warning" showIcon title={'原选权益已失效：' + unavailable.join('、')}
            description="请清除失效项并重新核对，系统不会自动选择新增权益。"
            action={<Button onClick={() => patch({ terms: { ...terms, entitlements: terms.entitlements.filter(k => choices.includes(k)) } })}>清除失效权益</Button>} />}
          {product ? <div className={s.actions}>{choices.map(key =>
            <Checkbox key={key} checked={terms.entitlements.includes(key)}
              onChange={e => patch({ terms: { ...terms, entitlements: e.target.checked ?
                [...terms.entitlements, key] : terms.entitlements.filter(k => k !== key) } })}>{key}</Checkbox>)}</div> :
            !checking && <Select mode="tags" aria-label="输入权益标识" value={terms.entitlements}
              onChange={entitlements => patch({ terms: { ...terms, entitlements } })} />}
          {setup && <div className={s.actions}><Button disabled={busy} onClick={setup}>为本产品设置功能权益</Button></div>}
        </div>
        <Checkbox checked={!!c.cutover} onChange={e => patch({ count: 1, cutover: e.target.checked ? blankCutover() : undefined,
          terms: { ...terms, durationSeconds: e.target.checked ? 0 : 30 * 86400 } })}>旧许可转入</Checkbox>
        {c.cutover ? <Cutover value={c.cutover} edit={cutover => patch({ cutover })} /> : <>
          <label className={s.field}>签发份数<InputNumber aria-label="签发份数" min={1} max={1000} precision={0} value={c.count}
            onChange={count => patch({ count: count ?? 0 })} /></label>
          <Interval seconds={terms.durationSeconds} update={durationSeconds => patch({ terms: { ...terms, durationSeconds } })} />
        </>}
        <Limits value={terms} edit={values => patch({ terms: { ...terms, ...values } })} />
      </>}
      {limits && <Limits value={limits} edit={values => patch({ limits: { ...limits, ...values } })} />}
      {c.seconds !== undefined && <Interval seconds={c.seconds} update={seconds => patch({ seconds })} />}
      {c.action === 'transfer' && <label className={s.field}>目标安装标识
        <Input aria-label="目标安装标识" value={c.destination ?? ''} maxLength={80}
          onChange={e => patch({ destination: e.target.value.trim() })} />
        <span className={s.muted}>从同一产品的安装实例中选择已准入且尚未绑定的目标。</span></label>}
      {c.action === 'cleanup' && <div className={s.note}>仅清理该条已归档的许可。将保留清理操作的审计。</div>}
      {terms && !c.cutover && <div className={s.muted}>条款可暂存在当前页面，离开或刷新后清除。暂存不会签发许可或密钥。</div>}
      {terms && invalid && <div role="status" className={s.muted}>{checking ? '请等待权益核对完成。' :
        unavailable.length ? '清除失效权益后才能预览。' : !terms.entitlements.length ? '尚未授予有效权益，暂不能预览。' :
        c.cutover ? '请补全旧许可转入信息并核对上限。' : '请核对份数、时长和上限。'}</div>}
      <div className={s.actions}>
        {terms && !c.cutover && <Button disabled={busy} onClick={park}>暂存条款</Button>}
        <Button type="primary" aria-label="预览变更" aria-busy={busy} loading={busy} disabled={busy || invalid || !!stale} onClick={check}>预览变更</Button>
        {current && <Button disabled={busy} onClick={latest}>核对最新修订</Button>}
        <Button disabled={busy} onClick={() => edit()}>取消</Button>
      </div>
    </div>
  </Panel>
}
