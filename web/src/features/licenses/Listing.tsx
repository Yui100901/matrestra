import { Button, Input, Select } from 'antd'
import type { LicensePage, LicenseQuery } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import CopyableID from '../../patterns/CopyableID'
import { LoadState, Panel, Status } from '../../ui'
import { at, duration, states } from './policy'
import s from '../../patterns/Fields.module.css'

type Props = {
  canIssue: boolean
  query: LicenseQuery
  data?: LicensePage
  busy: boolean
  failed: boolean
  update: (value: Partial<LicenseQuery>) => void
  open: (id: string) => void
}

export default function Listing({ canIssue, query, data, busy, failed, update, open }: Props) {
  return <Panel title={query.archived ? '已归档许可' : '许可清单'} extra={<Button disabled={busy}
    onClick={() => update({ archived: !query.archived, state: '', match: '' })}>{query.archived ? '返回当前许可' : '查看归档'}</Button>}>
    <div className={s.fields}>
      <Input aria-label="搜索许可" value={query.match} allowClear maxLength={64} placeholder="输入许可标识或提示末六位"
        onChange={e => update({ match: e.target.value })} />
      <Select aria-label="许可状态" value={query.state} options={[{ value: '', label: '全部状态' },
        ...Object.entries(states).filter(([key]) => key !== 'cleaned').map(([value, label]) => ({ value, label }))]}
        onChange={state => update({ state })} />
    </div>
    {!data ? !failed && <LoadState state="loading" /> : <>
      {!data.items.length && (query.match || query.state || query.offset ?
        <NextStep kind="filtered" clear={() => update({ match: '', state: '', offset: 0 })} /> :
        query.archived ? <NextStep kind="empty" message="此产品没有可见的归档许可，可返回当前许可查看。" /> :
        canIssue ? <NextStep kind="empty" message="该产品暂无当前许可。点击「签发许可」设置有效期和设备数量。" /> :
        <NextStep kind="readonly" message="该产品暂无当前许可。需要签发时，请联系有许可签发权限的成员。" />)}
      {data.items.map(v => <div className={s.row} key={v.id}>
        <div className={s.grow}><strong>…{v.hint}</strong><div><CopyableID value={v.id} label="复制许可编号" /></div>
          <div className={s.muted}>{v.activatedAt ? '截止 ' + at(v.expiresAt) : '激活后 ' + duration(v.terms.durationSeconds)}</div>
        </div>
        <Status tone={v.state === 'active' ? 'success' : 'neutral'}>{states[v.state]}</Status>
        <Button disabled={busy} onClick={() => open(v.id)}>许可详情</Button>
      </div>)}
      <div className={s.row}>
        <span>共 {data.total} 份</span>
        <Button disabled={busy || !query.offset} onClick={() => update({ offset: Math.max(0, query.offset - query.limit) })}>上一页</Button>
        <Button disabled={busy || query.offset + query.limit >= data.total} onClick={() => update({ offset: query.offset + query.limit })}>下一页</Button>
      </div>
    </>}
  </Panel>
}
