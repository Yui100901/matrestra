import { newRequestId } from '../../api/requestId'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { LicenseChange, LicenseDetail, Product } from '../../api/generated'
import { Panel } from '../../ui'
import { at, initialTerm, term, titles } from './policy'
import Cutover, { blankCutover, ready } from './Cutover'
import { Interval, Limits, validInterval } from './Subscription'
import s from '../../patterns/Fields.module.css'
import styles from './Subscription.module.css'

type Props = {
  draft: LicenseChange
  product?: Product
  checking: boolean
  setup?: () => void
  detail?: LicenseDetail
  edit: (value?: LicenseChange) => void
  check: () => void
  park: () => void
  latest: () => void
  busy: boolean
}

export default function Editor({ draft: c, product, checking, setup, detail, edit, check, park, latest, busy }: Props) {
  const { terms, limits } = c
  const current = detail?.license
  const choices = [...new Set(product?.features.filter(f => f.access === 'licensed').map(f => f.entitlement))]
  const selected = terms?.entitlements ?? c.entitlements
  const unavailable = product ? selected?.filter(key => !choices.includes(key)) ?? [] : []
  const sameSelection = c.entitlements && current && c.entitlements.length === current.terms.entitlements.length &&
    c.entitlements.every(key => current.terms.entitlements.includes(key))
  const guidance = checking ? '正在核对该产品的可用权益。' :
    !product ? '无法读取本产品的功能。请向产品管理员确认可用权益，输入标识并按回车添加。' :
    c.entitlements ? (!selected?.length ? '请至少保留一项权益。' : '只调整这份许可的权益，期限和绑定保持不变。') :
    !product.features.length ? '此产品尚未定义功能，签发前请先添加受限功能。' :
    !choices.length ? '此产品仅有免许可功能，签发前请先添加受限功能。' :
    !terms?.entitlements.length ? '请至少勾选一项权益，再预览签发。' : ''
  const patch = (value: Partial<LicenseChange>) => edit({ ...c, ...value })
  const select = (entitlements: string[]) => patch(terms ? { terms: { ...terms, entitlements } } : { entitlements })
  const sameLimits = limits && current && limits.bindingLimit === current.terms.bindingLimit && limits.seatLimit === current.terms.seatLimit
  const invalid = !!((limits && (sameLimits || limits.bindingLimit < 0 || limits.seatLimit < 0)) ||
    (selected && (checking || unavailable.length > 0 || !selected.length || sameSelection)) ||
    (terms && (terms.bindingLimit < 0 || terms.seatLimit < 0 ||
      (c.cutover ? !ready(c.cutover) : !validInterval(terms.durationSeconds, terms.durationMonths)) || !c.count || c.count > 1000)) ||
    (c.action === 'archive_batch' && (!c.before || c.before < 1 || c.before > Date.now())) ||
    (c.action === 'transfer' && !c.destination?.trim()) ||
    (['renew', 'shorten'].includes(c.action) && !validInterval(c.seconds ?? 0, c.months, current, c.action)))
  const stale = current && current.revision !== c.revision
  return <Panel title={titles[c.action] + ' · ' + (product?.name || c.productId)}>
    <div className={s.stack}>
      {c.action === 'archive_batch' && <>
        <div className={s.note}>只处理当前产品。按到期时间从早到晚选取截止时间之前的许可，每次最多 20 份。清单上的搜索和筛选不参与选取。</div>
        <label className={s.field}>截止时间（UTC）
          <Input aria-label="归档截止时间" type="datetime-local" step="0.001" max="9999-12-31T23:59:59.999"
            value={c.before ? new Date(c.before).toISOString().slice(0, -1) : ''}
            onChange={e => patch({ before: e.target.valueAsNumber || 0, archiveBatch: undefined })} />
        </label>
        {!!c.before && <div className={s.muted}>{at(c.before)}{c.before > Date.now() && ' · 请选择当前时间或更早'}</div>}
        <Checkbox checked={!!c.includeRevoked} onChange={e => patch({ includeRevoked: e.target.checked, archiveBatch: undefined })}>
          同时归档已吊销许可（按最后变更时间）
        </Checkbox>
      </>}
      {current && <>
        <div className={s.code}>许可 {current.id}</div>
        <div className={s.note}>修订 {current.revision} · 当前时长 {term(current.terms)} · 截止 {at(current.expiresAt)}</div>
        {stale && <Alert type="warning" showIcon title={'修订已从 ' + c.revision + ' 变为 ' + current.revision + '，请重新核对'}
          description={c.entitlements && '使用最新修订将重置选择，请按当前权益重新勾选。'}
          action={<Button disabled={busy} onClick={() => patch({ revision: current.revision, requestId: newRequestId(),
            ...(c.entitlements && { entitlements: current.terms.entitlements }) })}>使用最新修订</Button>} />}
      </>}
      {selected && <div className={s.field}>授予权益
          {product && <div className={s.muted}>产品修订 {product.revision}</div>}
          {guidance && <div role="status" className={s.note}>{guidance}</div>}
          {!checking && (!terms || !setup) && product && !choices.length && <div className={s.muted}>
            {c.cutover ? '请先在产品中配置功能，再转入旧许可。' : '请联系有该产品功能设置权限的管理员添加权益。'}
          </div>}
          {unavailable.length > 0 && <Alert type="warning" showIcon title={'原选权益已失效：' + unavailable.join('、')}
            description="请清除失效项并重新核对，系统不会自动选择新增权益。"
            action={<Button onClick={() => select(selected.filter(k => choices.includes(k)))}>清除失效权益</Button>} />}
          {product ? <div className={s.actions}>{choices.map(key =>
            <Checkbox key={key} checked={selected.includes(key)}
              onChange={e => select(e.target.checked ? [...selected, key] : selected.filter(k => k !== key))}>{key}</Checkbox>)}</div> :
            !checking && <Select mode="tags" aria-label="输入权益标识" value={selected} onChange={select} />}
          {terms && setup && <div className={s.actions}><Button disabled={busy} onClick={setup}>为本产品设置功能权益</Button></div>}
      </div>}
      {terms && <>
        <Checkbox checked={!!c.cutover} onChange={e => patch({ count: 1, cutover: e.target.checked ? blankCutover() : undefined,
          terms: { ...terms, durationSeconds: e.target.checked ? 0 : initialTerm, durationMonths: undefined } })}>旧许可转入</Checkbox>
        {c.cutover ? <Cutover value={c.cutover} edit={cutover => patch({ cutover })} /> :
          <Interval action={c.action} seconds={terms.durationSeconds} months={terms.durationMonths}
            update={(durationSeconds, durationMonths) => patch({ terms: { ...terms, durationSeconds, durationMonths } })}>
            <label className={s.field}>签发份数<InputNumber aria-label="签发份数" className={styles.amount}
              min={1} max={1000} precision={0} value={c.count || null} onChange={count => patch({ count: count ?? 0 })} /></label>
          </Interval>}
        <Limits value={terms} edit={values => patch({ terms: { ...terms, ...values } })} />
      </>}
      {limits && <Limits value={limits} detail={detail} edit={values => patch({ limits: { ...limits, ...values } })} />}
      {sameLimits && <div role="status" className={s.muted}>请修改绑定或并发上限后再预览。</div>}
      {(c.seconds !== undefined || c.months !== undefined) && <Interval action={c.action} current={current}
        seconds={c.seconds ?? 0} months={c.months} update={(seconds, months) => patch({ seconds: months === undefined ? seconds : undefined, months })} />}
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
