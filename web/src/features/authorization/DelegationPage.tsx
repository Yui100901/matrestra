import { useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { Delegate, Limit, Scope } from '../../api/generated'
import { reason } from '../../api/client'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Details, Review } from '../../patterns/Review'
import { useDraft } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { canInspect, memberName } from '../account/member'
import { DirectoryCheck, ErrorPanel, pointName, useDirectory, whole } from './shared'
import { delegationBasis } from './reviewBasis'
import { GrantPeriod, type Period, covers, duration, times } from './GrantPeriod'
import ScopePicker, { emptyScope } from './ScopePicker'
import { ScopeDetails, useScopeExpansion } from './ScopeDetails'
import { dimensions, scopeKey } from './scopeLabels'
import { holds } from './delegation'
import LimitList, { LimitRow } from './LimitList'
import Prerequisites from './Prerequisites'
import { limitStatus } from './limitStatus'
import { useGrantClock } from './useGrantClock'
import { AssignmentButton, listOwner, parameter, scopeBasis, useAssignment } from './accessObjects'
import s from './access.module.css'

type Draft = Period & { memberId: string; permission: string; scope: Scope; all: boolean; manual: boolean; basis?: string }
type Pending = { basis: string; entry: Delegate; version: number; remove?: Limit }
const initial: Draft = { memberId: '', permission: '', scope: emptyScope, all: false, manual: false, start: '', end: '' }
const note = '委派上限不授予执行权。撤回上限会阻止依赖该上限的新委派，不影响已生效绑定。'

export default function Delegation(props: Context) {
  const { data, reload, error, canWrite } = useDirectory(props, 'delegation')
  const { params } = useNavigation()
  const assignment = useAssignment(canWrite ? data?.state : undefined)
  const member = parameter(params, 'member')
  const detail = parameter(params, 'limit')
  const [draft, edit] = useState<Draft>(() => ({ ...initial, memberId: member }))
  const [inspecting, inspect] = useState(false)
  const [review, prepare] = useState<Pending>()
  const expansion = useScopeExpansion(review)
  const [busy, pending] = useState(false)
  const writing = useRef(false)
  const [message, notify] = useState('')
  const [failure, fail] = useState('')
  const changed = !!(draft.memberId !== member || draft.permission || draft.start || draft.end)
  const discard = useDraft(assignment.editing && changed && canWrite)
  const now = useGrantClock(data, '', draft.end ? Date.parse(draft.end) : 0, reload)
  if (!data) return error ? <ErrorPanel error={error} reload={reload} /> : <LoadState state="loading" />
  const self = props.account.member.id
  const directory = props.account.permissions.includes('iam.members')
  const owner = listOwner(props.account, canWrite)
  const people = data.members.filter(m => m.enabled && m.kind === 'person' && m.id !== self && !m.installationRoot)
  const byId = new Map(data.members.map(m => [m.id, m]))
  const display = (id: string) => {
    const m = byId.get(id)
    return m ? memberName(m) : directory ? '成员不可用' : id
  }
  const selected = data.limits.find(l => l.id === detail && (!member || member === l.memberId))
  const known = !member || byId.has(member) || !directory && data.limits.some(l => l.memberId === member)
  const available = data.permissions.filter(p => p.enabled && holds(p) && !p.id.startsWith('iam.') &&
    p.id !== 'platform.spaces' && p.id !== 'platform.modules')
  const point = available.find(p => p.id === draft.permission)
  const targets = data.targets.filter(t => point?.id.startsWith(t.module + '.'))
  const { startsAt, endsAt, invalid } = times(draft)
  const scope = draft.all ? whole : draft.scope
  const complete = Object.values(scope).every(v => /^(?:[A-Za-z0-9_.:-]{1,128}|\*)$/.test(v))
  const missing = complete && !draft.all && !draft.manual &&
    (!targets.some(t => scopeKey(t.scope) === scopeKey(scope)) || draft.basis !== scopeBasis(targets, scope))
  const covered = point && complete && covers(data, self, point.id, scope, endsAt) && covers(data, self, 'iam.delegation', whole, endsAt)
  const valid = directory ? people.some(m => m.id === draft.memberId) :
    !!draft.memberId && draft.memberId !== self && (!member || member !== draft.memberId || known)
  const checking = data.state !== 'ready'
  const eligible = canWrite && !checking && !!covered && !missing && !invalid && valid
  const stale = !checking && !!review && (review.basis !== delegationBasis(data, review.entry) ||
    (review.remove ? !data.limits.some(l => l.id === review.remove?.id && l.revision === review.remove.revision && !l.revoked && !l.automatic) :
      !eligible || point?.version !== review.version))
  const blocked = !canWrite || busy || stale || !!failure || checking
  function leave() {
    inspect(false)
    edit(initial)
    assignment.close()
  }
  function withdraw(l: Limit) {
    if (!data || checking || !canWrite || busy || l.revoked || l.automatic) return
    prepare({ basis: delegationBasis(data, l), entry: l, version: l.version, remove: l })
  }
  async function submit() {
    if (!review || blocked || writing.current || props.client.signal.aborted) return
    writing.current = true
    pending(true)
    fail('')
    try {
      const l = review.remove
      if (l) await props.client.call('withdrawLimit', { id: l.id, revision: l.revision })
      else await props.client.call('delegate', review.entry)
      notify(l ? '委派上限已撤回，已记录审计。' : '委派上限已分配，已记录审计。')
      prepare(undefined)
      if (!l) leave()
      await reload()
    } catch (e) {
      fail(reason(e))
      void reload()
    } finally { writing.current = false; pending(false) }
  }

  const invalidRoute = !checking && params.has('create') && (!assignment.editing || !!detail || !canWrite || !known)
  return <div className={s.stack}>
    <PageHeader title="委派上限" description={note}
      actions={canWrite && !params.has('create') && !detail && <AssignmentButton state={data.state} blank={!member}
        disabled={busy || !known || !available.length || !holds(data.permissions.find(p => p.id === 'iam.delegation')) ||
          !!member && directory && !people.some(m => m.id === member)}
        onClick={() => { notify(''); edit({ ...initial, memberId: member }); assignment.open() }}>分配委派上限</AssignmentButton>} />
    <ErrorPanel error={error} reload={reload} />
    {message && <Alert title={message} type="success" showIcon closable />}
    {invalidRoute ? <Alert type="warning" title="当前不可分配委派上限，请重新选择"
      action={<PageLink to="delegation" label="查看委派记录" />} /> :
      assignment.editing ? <section aria-label="分配委派上限">
        <Panel title="分配委派上限">
          <div className={s.stack}>
            <div className={s.fields}>
              {directory ? <label className={s.label}>目标成员<Select aria-label="目标成员" disabled={checking} placeholder="其他已启用人员"
                showSearch={{ optionFilterProp: 'label' }} options={people.map(m => ({ value: m.id, label: memberName(m) }))}
                value={valid ? draft.memberId : undefined} onChange={memberId => { inspect(false); edit({ ...draft, memberId }) }} /></label>
                : <label className={s.label}>目标成员编号<Input aria-label="目标成员编号" value={draft.memberId} placeholder="本空间其他人员编号"
                  disabled={checking} onChange={e => { inspect(false); edit({ ...draft, memberId: e.target.value.trim() }) }} /></label>}
              <label className={s.label}>业务权限点<Select aria-label="业务权限点" disabled={checking} placeholder="选择已有委派资格的权限点"
                showSearch={{ optionFilterProp: 'label' }} options={available.map(p => ({ value: p.id, label: p.label + ' · ' + p.id + ' v' + p.version }))}
                value={point?.id} onChange={permission => {
                  inspect(false)
                  edit({ ...draft, permission, all: false, manual: false, scope: emptyScope })
                }} /></label>
            </div>
            {!checking && draft.permission && !point && <Alert type="warning" title="所选权限已停用或当前不可委派，请重新选择。" />}
            {point && <>
              {!!point.requires.length && <Prerequisites open={inspecting} expand={inspect}
                point={point} data={data} memberId={valid ? draft.memberId : ''} label={display(draft.memberId)} now={now}
                scope={complete && !missing && !invalid ? scope : undefined} start={startsAt} end={endsAt} />}
              <Checkbox checked={draft.all} onChange={e => edit({ ...draft, all: e.target.checked, scope: emptyScope })}>全空间范围（包括未来资源）</Checkbox>
              {!draft.all && (point.scope === 'space' ? <Alert type="info" title="空间级权限须确认全空间范围。" /> : <>
                <Checkbox checked={draft.manual} onChange={e => edit({ ...draft, manual: e.target.checked, scope: emptyScope })}>
                  手工填写四维范围（* 包括该维度的未来资源）
                </Checkbox>
                {draft.manual ? <div className={s.fields}>{dimensions.map(([key, name]) =>
                  <label className={s.label} key={key}>{name}<Input aria-label={name} maxLength={128} value={draft.scope[key]}
                    onChange={e => edit({ ...draft, scope: { ...draft.scope, [key]: e.target.value.trim() } })} /></label>)}</div> :
                  targets.length ? <ScopePicker targets={targets} value={scope} change={scope => edit({ ...draft, scope, basis: scopeBasis(targets, scope) })} /> :
                    <span>暂无可选资源，请核对权限或手工输入范围。</span>}
              </>)}
              {complete && (draft.all || draft.manual) && <ScopeDetails scope={scope} label={data.scopeLabels.text(scope, [draft.permission])} />}
              {missing && <Alert type="warning" title="原选择已不可用，请重新选择资源。" />}
              {complete && !covered && <Alert type="warning" title="需有一条有效委派上限完整覆盖该范围及期限，请缩小范围或调整结束时间。" />}
            </>}
            <GrantPeriod value={draft} change={v => edit({ ...draft, ...v })} />
            <DirectoryCheck data={data} reload={reload} />
            {!checking && !!draft.memberId && !valid && <Alert type="warning" title="请选择当前空间的其他在职人员。" />}
            <div className={s.controls}>
              <Button type="primary" disabled={!eligible || busy} onClick={() => {
                if (!point || !eligible || busy) return
                const entry = { memberId: draft.memberId, permission: point.id, scope, startsAt, endsAt }
                prepare({ basis: delegationBasis(data, entry), version: point.version, entry })
              }}>核对委派</Button>
              <Button disabled={busy} onClick={() => changed ? discard(leave, '关闭后将丢失本次填写的委派内容。', '放弃分配') : leave()}>取消分配</Button>
            </div>
          </div>
        </Panel>
      </section> :
        detail ? !checking && (selected ? <Panel title="委派详情" extra={<PageLink to="delegation" label="查看全部上限" />}>
          <LimitRow data={data} entry={selected}
            status={limitStatus(selected, data.permissions.find(p => p.id === selected.permission), byId.get(selected.memberId)?.enabled, now)}
            action={canWrite && !selected.revoked && !selected.automatic &&
              <Button danger disabled={busy} onClick={() => withdraw(selected)}>撤回上限</Button>}>
            {display(selected.memberId)} · {pointName(data, selected.permission)}
          </LimitRow>
          <div className={s.controls}>
            <PageLink to="delegation" params={{ member: selected.memberId }} label="该成员的委派上限" />
            <PageLink to="grants" params={{ member: selected.memberId }} label="核对已有授权" />
            {canInspect(byId.get(selected.memberId)) && <PageLink to="effective" params={{ member: selected.memberId }} label="试算此成员" />}
          </div>
        </Panel> : <Alert type="warning" title="该委派记录不可用，请重新选择" action={<PageLink to="delegation" label="查看全部上限" />} />) :
          <>
            <LimitList key={owner} data={data} now={now} owner={owner} disabled={busy || checking}
              reload={reload} withdraw={canWrite ? withdraw : undefined} />
            <div className={s.controls}>
              <PageLink to="roles" label="查看角色" />
              {known && <PageLink to="grants" params={member ? { member } : undefined} label="核对已有授权" />}
            </div>
          </>}
    {review && canWrite && <Review open title={review.remove ? '撤回委派上限' : '分配委派上限'} action={review.remove ? '确认撤回' : '确认分配'}
      danger={note} error={stale ? '授权记录、范围或有效期已变化，请取消后重新核对。' : failure} disabled={blocked}
      close={() => { if (!busy) { prepare(undefined); fail('') } }} confirm={() => void submit()}>
      <DirectoryCheck data={data} reload={reload} />
      {!checking && <Details values={[['目标成员', display(review.entry.memberId)], ['权限点', pointName(data, review.entry.permission) + ' · ' + review.entry.permission + ' v' + review.version],
        ['委派范围', <ScopeDetails scope={review.entry.scope} memory={stale ? undefined : expansion('limit')}
          label={data.scopeLabels.text(review.entry.scope, [review.entry.permission])}
          unnamed={!data.scopeLabels.subject(review.entry.scope, [review.entry.permission])} />],
        ['有效期', duration(review.entry.startsAt, review.entry.endsAt)]]} />}
    </Review>}
  </div>
}
