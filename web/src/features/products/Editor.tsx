import type { ReactNode } from 'react'
import CopyableID from '../../patterns/CopyableID'
import NameEditor from '../../patterns/NameEditor'
import { Alert, Button, Input, Select } from 'antd'
import type { Device, ProductChange, ProductDetail } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { Panel } from '../../ui'
import Features from './Features'
import { actions, available, date, directSave, feature, label, problem } from './policy'
import s from '../../patterns/Fields.module.css'

type Props = {
  data?: ProductDetail
  devices?: Device[]
  draft: ProductChange
  error: string
  edit: (draft?: ProductChange) => void
  submit: () => void
  latest: () => void
  busy: boolean
}

export function summary(d: ProductDetail | undefined, c: ProductChange, deviceName?: string): [string, ReactNode][] {
  const rows: [string, ReactNode][] = [['产品', d?.product.name ?? c.name ?? '']]
  if (c.id) rows.push(['固定标识', c.action === 'install' ? <CopyableID value={c.id} label="复制产品编号" /> : c.id])
  if (c.action === 'rename') rows.push(['新名称', c.name ?? ''])
  if (c.action === 'draft') rows.push(['版本名称', c.label ?? ''])
  if (c.action === 'minimum') rows.push(['原最低版本', label(d, d?.product.minimum)], ['新最低版本', label(d, c.releaseId)])
  else if (c.releaseId) rows.push(['目标版本', c.action === 'install' ?
    <>{label(d, c.releaseId)} <CopyableID value={c.releaseId} label="复制版本编号" /></> : label(d, c.releaseId)])
  if (c.scheduledAt) rows.push(['计划发布', date(c.scheduledAt)])
  if (c.deviceId) rows.push(['固定设备', <>{deviceName} <CopyableID value={c.deviceId} label="复制设备编号" /></>])
  if (c.installationId) {
    const before = d?.installations.find(i => i.id === c.installationId)
    rows.push(['安装实例', c.installationId])
    if (before) rows.push(['原安装版本', label(d, before.releaseId)])
  }
  if (c.action === 'policy') {
    rows.push(['原功能', d?.product.features.map(feature).join('、') || '全部拒绝'],
      ['新功能', c.features.map(feature).join('、') || '全部拒绝'],
      ['宽限开关', (d?.product.grace ? '开' : '关') + ' → ' + (c.grace ? '开' : '关')])
  }
  return rows
}

export default function Editor({ draft: c, data, devices, edit, submit, busy, latest, error }: Props) {
  const patch = (fields: Partial<ProductChange>) => edit({ ...c, ...fields })
  const eligible = data?.releases.filter(v => c.action === 'minimum' ? v.state === 'published' : available(data, v))
    .map(v => ({ label: v.label, value: v.id })) ?? []
  const options = devices?.filter(v => ['active', 'invited', 'pending'].includes(v.state) &&
    !data?.installations.some(i => i.deviceId === v.id)).map(v => ({ label: v.node.name + ' · ' + v.id, value: v.id }))
  const stale = data && data.product.revision !== c.revision
  const validation = problem(c, data)
  const action = '预览变更'
  const updateRevision = data && <div className={s.actions}>
    <Button disabled={busy} onClick={latest}>核对最新修订</Button>
  </div>
  const revision = stale && data && <Alert type="warning" showIcon title={'修订已从 ' + c.revision + ' 变为 ' + data.product.revision}
    description={<><Details values={summary(data, c)} /><Button disabled={busy}
      onClick={() => patch({ revision: data.product.revision })}>核对后使用新修订</Button></>} />
  if (directSave(c.action)) {
    const release = c.action === 'draft'
    const value = (release ? c.label : c.name) ?? ''
    return <NameEditor title={actions[c.action]!} label={release ? '版本名称' : '产品名称'}
      value={value} limit={80} busy={busy} error={error} disabled={!!validation || !!stale}
      change={v => patch(release ? { label: v } : { name: v })} submit={submit} close={() => edit()}>
      {release && <div className={s.muted}>保存后为草稿，发布后才可安装。</div>}
      {!!value.trim() && validation && <div role="status" className={s.muted}>{validation}</div>}
      {revision}
      {updateRevision}
    </NameEditor>
  }
  return <Panel title={actions[c.action] + (data ? ' · ' + data.product.name : '')}>
    <div className={s.stack}>
      {revision}
      {c.action === 'policy' && <Features change={c} update={patch} />}
      {c.action === 'schedule' && <>
        <label className={s.field}>发布时间（本地时间）
          <Input aria-label="发布时间" type="datetime-local" onChange={e => patch({ scheduledAt: Date.parse(e.target.value) || 0 })} /></label>
        <div className={s.muted}>目标版本 {label(data, c.releaseId)}，提交后在服务端排队。</div>
      </>}
      {c.action === 'install' && <label className={s.field}>接入设备
        <Select aria-label="接入设备" placeholder="选择已签发或准入的设备" showSearch={{ optionFilterProp: 'label' }} value={c.deviceId}
          options={options} onChange={deviceId => patch({ deviceId })} /></label>}
      {['minimum', 'install', 'upgrade'].includes(c.action) && <label className={s.field}>目标版本
        <Select aria-label="目标版本" placeholder="选择已发布版本" value={c.releaseId}
          options={c.action === 'minimum' ? [{ label: '不限制', value: '' }, ...eligible] : eligible}
          onChange={releaseId => patch({ releaseId })} /></label>}
      {validation && <div role="status" className={s.muted}>{validation}</div>}
      <div className={s.actions}>
        <Button type="primary" aria-label={action} disabled={busy || !!validation || !!stale} loading={busy} onClick={submit}>{action}</Button>
        {data && <Button disabled={busy} onClick={latest}>核对最新修订</Button>}
        <Button disabled={busy} onClick={() => edit()}>取消</Button>
      </div>
    </div>
  </Panel>
}
