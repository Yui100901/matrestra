import { Button, Input, Select } from 'antd'
import type { License, LicensePage, LicenseQuery } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import CopyableID from '../../patterns/CopyableID'
import { LoadState, Panel, Status } from '../../ui'
import { at, limit, remaining, states, term } from './policy'
import s from '../../patterns/Fields.module.css'

type Props = {
  canIssue: boolean
  query: LicenseQuery
  data?: LicensePage
  busy: boolean
  failed: boolean
  update: (value: Partial<LicenseQuery>) => void
  labels: Map<string, string>
  open: (item: License) => void
}

export default function Listing({ canIssue, query, data, busy, failed, update, open, labels }: Props) {
  const totals = data?.overview
  return <Panel title={query.archived ? '已归档许可' : '许可清单'} extra={<Button disabled={busy}
    onClick={() => update({ archived: !query.archived, state: '', match: '', overview: false })}>{query.archived ? '返回当前许可' : '查看归档'}</Button>}>
    <div className={s.fields}>
      <Input aria-label="搜索许可" value={query.match} allowClear maxLength={64} placeholder="输入许可标识或提示末六位"
        onChange={e => update({ match: e.target.value })} />
      <Select aria-label="许可状态" value={query.state} options={[{ value: '', label: '全部状态' },
        ...Object.entries(states).filter(([key]) => key !== 'cleaned').map(([value, label]) => ({ value, label }))]}
        onChange={state => update({ state })} />
    </div>
    {!query.archived && <div className={s.actions}>
      <Button type="link" size="small" aria-expanded={!!query.overview} disabled={busy}
        onClick={() => update({ overview: !query.overview, offset: query.offset })}>
        {query.overview ? '收起席位汇总' : '查看席位汇总'}
      </Button>
      {totals && <div className={s.muted}>按当前条件汇总全部 {data?.total} 份许可，同一节点只计一次。</div>}
    </div>}
    {totals && <div className={s.actions} role="group" aria-label="席位汇总">
      <span>在线占位节点 {totals.nodes}</span>
      <span>使用中席位 {totals.occupied}</span>
      <span>当前绑定 {totals.bound}</span>
      <span>满额许可 {totals.full}</span>
    </div>}
    {!data ? !failed && <LoadState state="loading" /> : <>
      {!data.items.length && (query.match || query.state || query.offset ?
        <NextStep kind="filtered" clear={() => update({ match: '', state: '', offset: 0 })} /> :
        !query.productId ? <NextStep kind="empty" message={query.archived ? '获准产品中没有可见的归档许可。' : '获准产品中没有可见的当前许可。'} /> :
        query.archived ? <NextStep kind="empty" message="此产品没有可见的归档许可，可返回当前许可查看。" /> :
        canIssue ? <NextStep kind="empty" message="该产品暂无当前许可。签发前请设置有效期和设备数量。" /> :
        <NextStep kind="readonly" message="该产品暂无当前许可。需要签发时，请联系有许可签发权限的成员。" />)}
      {!!data.items.length && <div className={s.muted}>订阅与占用核对于 {at(data.asOf)}</div>}
      {data.items.map(v => <article className={s.row} key={v.id} data-list-row={v.id} aria-label={'许可 ' + v.id}>
        <div className={s.grow}>
          <strong>{labels.get(v.productId) ?? v.productId} · …{v.hint}</strong>
          <div><CopyableID value={v.id} label="复制许可编号" /></div>
          <div className={s.muted}>{v.activatedAt ? '截止 ' + at(v.expiresAt) :
            v.terms.durationMonths || v.terms.durationSeconds ? '首次激活后 ' + term(v.terms) : remaining(v, data.asOf)}
            {v.state === 'active' && !v.archivedAt && ' · 剩余 ' + remaining(v, data.asOf)}</div>
        </div>
        <div>
          <div>绑定 {v.bound ?? 0} / {limit(v.terms.bindingLimit)}</div>
          <div>席位 {v.occupied ?? 0} / {limit(v.terms.seatLimit)}</div>
        </div>
        <Status tone={v.state === 'active' ? 'success' : 'neutral'}>{states[v.state]}</Status>
        <Button disabled={busy} onClick={() => open(v)}>许可详情</Button>
      </article>)}
      <div className={s.row}>
        <span>共 {data.total} 份</span>
        {(!!query.offset || data.total > query.limit) && <>
          <Button disabled={busy || !query.offset} onClick={() => update({ offset: Math.max(0, query.offset - query.limit) })}>上一页</Button>
          <Button disabled={busy || query.offset + query.limit >= data.total} onClick={() => update({ offset: query.offset + query.limit })}>下一页</Button>
        </>}
      </div>
    </>}
  </Panel>
}
