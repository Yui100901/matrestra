import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Pagination, Select } from 'antd'
import type { Delegate, Limit, Scope } from '../../api/generated'
import { reason } from '../../api/client'
import { PageLink } from '../../patterns/Navigation'
import { Details, Review } from '../../patterns/Review'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { memberName } from '../account/member'
import { ErrorPanel, pointName, useDirectory, whole } from './shared'
import { GrantPeriod, type Period, covers, duration, times } from './GrantPeriod'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails, useScopeExpansion } from './ScopeDetails'
import { dimensions, scopeKey } from './scopeLabels'
import { holds } from './delegation'
import s from './access.module.css'

type Draft = Period & { memberId: string; permission: string; scope: Scope; all: boolean; manual: boolean }
type Pending = { revision: number; entry: Delegate; version: number; remove?: Limit }
const initial: Draft = { memberId: '', permission: '', scope: emptyScope, all: false, manual: false, start: '', end: '' }
const note = '委派上限不授予执行权。撤回上限会阻止依赖该上限的新委派，不影响已生效绑定。'
const size = 20

export default function Delegation(props: Context) {
  const { data, reload, error } = useDirectory(props)
  const expansion = useScopeExpansion()
  const [query, search] = useState('')
  const [page, flip] = useState(1)
  const [draft, edit] = useState<Draft>()
  const [review, prepare] = useState<Pending>()
  const [busy, pending] = useState(false)
  const [message, notify] = useState('')
  const [failure, fail] = useState('')
  useDraft(!!draft)
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const self = props.account.member.id
  const directory = props.account.permissions.includes('iam.members')
  const people = data.members.filter(m => m.enabled && m.kind === 'person' && m.id !== self && !m.installationRoot)
  const byId = new Map(data.members.map(m => [m.id, m]))
  const display = (id: string) => {
    const m = byId.get(id)
    return m ? memberName(m) : id
  }
  const available = data.permissions.filter(p => p.enabled && holds(p) && !p.id.startsWith('iam.') &&
    p.id !== 'platform.spaces' && p.id !== 'platform.modules')
  const point = available.find(p => p.id === draft?.permission)
  const targets = data.targets.filter(t => point?.id.startsWith(t.module + '.'))
  const { startsAt, endsAt, invalid } = times(draft)
  const scope = draft?.all ? whole : draft?.scope ?? emptyScope
  const complete = Object.values(scope).every(v => /^(?:[A-Za-z0-9_.:-]{1,128}|\*)$/.test(v))
  const missing = complete && !draft?.all && !draft?.manual && !targets.some(t => scopeKey(t.scope) === scopeKey(scope))
  const covered = point && complete && covers(data, self, point.id, scope, endsAt) && covers(data, self, 'iam.delegation', whole, endsAt)
  const valid = !!draft && (directory ? people.some(m => m.id === draft.memberId) : !!draft.memberId && draft.memberId !== self)
  const stale = !!review && review.revision !== data.revision
  const filtered = data.limits.filter(l => [display(l.memberId), l.memberId, pointName(data, l.permission), l.permission,
    ...data.scopeLabels.terms(l.scope, [l.permission]), l.automatic ? '自动' : '手工'].join(' ').toLowerCase().includes(query.trim().toLowerCase()))
    .sort((a, b) => Number(a.automatic) - Number(b.automatic) || b.startsAt - a.startsAt)
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / size)))
  async function submit() {
    if (!review || stale || busy) return
    pending(true)
    fail('')
    try {
      const l = review.remove
      if (l) await props.client.call('withdrawLimit', { id: l.id, revision: l.revision })
      else await props.client.call('delegate', review.entry)
      notify(l ? '委派上限已撤回，已记录审计。' : '委派上限已分配，已记录审计。')
      prepare(undefined)
      edit(undefined)
      search('')
      flip(1)
      await reload()
    } catch (e) {
      fail(reason(e))
      void reload()
    } finally { pending(false) }
  }

  return <div className={s.stack}>
    <PageHeader title="委派上限" description={note}
      actions={<Button type="primary" disabled={!!draft || !available.length || !holds(data.permissions.find(p => p.id === 'iam.delegation'))}
        onClick={() => { notify(''); edit(initial) }}>分配委派上限</Button>} />
    <ErrorPanel error={error} reload={reload} />
    {message && <Alert title={message} type="success" showIcon closable />}
    {draft && <Panel title="分配委派上限">
      <div className={s.stack}>
        <div className={s.fields}>
          {directory ? <label className={s.label}>目标成员<Select aria-label="目标成员" placeholder="其他已启用人员"
            showSearch={{ optionFilterProp: 'label' }} options={people.map(m => ({ value: m.id, label: memberName(m) }))}
            value={draft.memberId || undefined} onChange={memberId => edit({ ...draft, memberId })} /></label>
            : <label className={s.label}>目标成员编号<Input aria-label="目标成员编号" value={draft.memberId} placeholder="本空间其他人员编号"
              onChange={e => edit({ ...draft, memberId: e.target.value.trim() })} /></label>}
          <label className={s.label}>业务权限点<Select aria-label="业务权限点" placeholder="选择已有委派资格的权限点"
            showSearch={{ optionFilterProp: 'label' }} options={available.map(p => ({ value: p.id, label: p.label + ' · ' + p.id + ' v' + p.version }))}
            value={draft.permission || undefined} onChange={permission => edit({ ...draft, permission, all: false, manual: false, scope: emptyScope })} /></label>
        </div>
        {point && <>
          {!!point.requires.length && <span className={s.muted}>若要继续授权，请分别核对前置权限的上限 · {point.requires.join('、')}</span>}
          <Checkbox checked={draft.all} onChange={e => edit({ ...draft, all: e.target.checked, scope: emptyScope })}>全空间范围（包括未来资源）</Checkbox>
          {!draft.all && (point.scope === 'space' ? <Alert type="info" title="空间级权限须确认全空间范围。" /> : <>
            <Checkbox checked={draft.manual} onChange={e => edit({ ...draft, manual: e.target.checked, scope: emptyScope })}>
              手工填写四维范围（* 包括该维度的未来资源）
            </Checkbox>
            {draft.manual ? <div className={s.fields}>{dimensions.map(([key, name]) =>
              <label className={s.label} key={key}>{name}<Input aria-label={name} maxLength={128} value={draft.scope[key]}
                onChange={e => edit({ ...draft, scope: { ...draft.scope, [key]: e.target.value.trim() } })} /></label>)}</div> :
              targets.length ? <ScopePicker targets={targets} value={scope} change={scope => edit({ ...draft, scope })} /> :
                <span>暂无可选资源，请核对权限或手工输入范围。</span>}
          </>)}
        </>}
        {complete && (draft.all || draft.manual) && <ScopeDetails scope={scope} label={data.scopeLabels.text(scope, [draft.permission])} />}
        {missing && <Alert type="warning" title="原选择已不可用，请重新选择资源。" />}
        <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />
        {complete && !covered && <Alert type="warning" title="需有一条有效委派上限完整覆盖该范围及期限，请缩小范围或调整结束时间。" />}
        {!!draft.memberId && !valid && <Alert type="warning" title="请选择当前空间的其他在职人员。" />}
        <div className={s.controls}>
          <Button type="primary" disabled={!covered || missing || invalid || !valid || !!error} onClick={() => point && prepare({
            revision: data.revision, version: point.version, entry: { memberId: draft.memberId, permission: point.id, scope, startsAt, endsAt },
          })}>核对委派</Button>
          <Button onClick={() => edit(undefined)}>取消分配</Button>
        </div>
      </div>
    </Panel>}
    <Panel title={'委派记录 · ' + filtered.length} extra={<Input aria-label="搜索上限" placeholder="成员、权限、范围或来源" allowClear
      style={{ width: 260, maxWidth: '100%' }} value={query} onChange={e => { search(e.target.value); flip(1) }} />}>
      {!filtered.length && <LoadState state="empty" />}
      {filtered.slice((current - 1) * size, current * size).map(l => {
        const p = data.permissions.find(v => v.id === l.permission)
        const status = l.revoked ? '已撤回' : l.endsAt && l.endsAt <= Date.now() ? '已过期' : l.startsAt > Date.now() ? '待生效' :
          l.version !== p?.version ? '版本不符' : !p.enabled ? '模块停用' : byId.get(l.memberId)?.enabled === false ? '成员禁用' : '有效'
        return <div key={l.id} className={s.line}>
          <div className={s.grow}><strong>{display(l.memberId)} · {p?.label ?? l.permission}</strong>
            <div className={s.id}>{l.permission} v{l.version} · {l.automatic ? '自动 · 随管理授权变更' : '手工'}</div>
            <ScopeDetails scope={l.scope} memory={expansion(l.id)} label={data.scopeLabels.text(l.scope, [l.permission])} />
            <span className={s.muted}>{duration(l.startsAt, l.endsAt)}</span>
          </div>
          <Status tone={status === '有效' ? 'success' : 'neutral'}>{status}</Status>
          {!l.revoked && !l.automatic && <Button danger disabled={!!draft || !!error}
            onClick={() => prepare({ revision: data.revision, entry: l, version: l.version, remove: l })}>撤回上限</Button>}
        </div>
      })}
      <Pagination simple hideOnSinglePage current={current} pageSize={size} showSizeChanger={false} total={filtered.length} onChange={flip} />
    </Panel>
    <div className={s.controls}><PageLink to="roles" label="查看角色" /><PageLink to="grants" label="核对已有授权" /></div>
    {review && <Review open title={review.remove ? '撤回委派上限' : '分配委派上限'} action={review.remove ? '确认撤回' : '确认分配'}
      danger={note} error={stale ? '授权记录已更新，请取消后重新核对。' : failure} disabled={busy || stale || !!failure || !!error}
      close={() => { if (!busy) { prepare(undefined); fail('') } }} confirm={() => void submit()}>
      <Details values={[['目标成员', display(review.entry.memberId)], ['权限点', pointName(data, review.entry.permission) + ' · ' + review.entry.permission + ' v' + review.version],
        ['委派范围', <ScopeDetails scope={review.entry.scope} label={data.scopeLabels.text(review.entry.scope, [review.entry.permission])} />],
        ['有效期', duration(review.entry.startsAt, review.entry.endsAt)]]} />
    </Review>}
  </div>
}
