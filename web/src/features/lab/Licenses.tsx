import { useState } from 'react'
import { Button, Form, Input, Pagination, Select } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import type { SampleLicense } from '../../api/generated'
import { PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import { type LabProps, sameDayOrEarlier, today } from './data'
import s from './Licenses.module.css'

function state(row: SampleLicense) {
  if (row.expires <= today) return { text: '已过期', tone: 'danger' } as const
  if (Date.parse(row.expires) - Date.parse(today) <= 30 * 86400000) return { text: '即将到期', tone: 'warning' } as const
  return { text: '有效', tone: 'success' } as const
}

const size = 10
export default function Licenses({ data, editable, save, dirty }: LabProps) {
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('全部状态')
  const [page, setPage] = useState(1)
  const [target, setTarget] = useState<SampleLicense>()
  const [until, setUntil] = useState('')
  const [failure, setFailure] = useState('')
  const rows = data.licenses.filter(row =>
    (filter === '全部状态' || filter === state(row).text)
    && (row.owner + row.product + row.id).toLowerCase().includes(search.trim().toLowerCase()))
  const error = target && sameDayOrEarlier(until, target.expires > today ? target.expires : today)
    ? '新截止日须晚于当前截止日和样板日期' : ''

  function open(row: SampleLicense) {
    const date = new Date(row.expires > today ? row.expires : today)
    date.setUTCDate(date.getUTCDate() + 90)
    setUntil(date.toISOString().slice(0, 10))
    setFailure('')
    setTarget(row)
  }
  function close() {
    dirty(false)
    setTarget(undefined)
  }
  async function renew() {
    if (!target || error || !editable) return
    const idx = data.licenses.findIndex(item => item.id === target.id && item.revision === target.revision)
    const next = { ...target, expires: until, revision: target.revision + 1 }
    if (idx < 0 || !await save({ ...data, licenses: data.licenses.with(idx, next) })) {
      setFailure('修订已变化，本次未续期，请核对后重试')
      return
    }
    setFilter('全部状态')
    setSearch(target.id)
    setPage(1)
    close()
  }

  return <>
    <PageHeader title="软件许可" description={`样板日期 ${today} · 截止日当天起失效`}
      actions={!editable && <Status>只读访问</Status>} />
    <Panel>
      <div className={s.filters}>
        <Input aria-label="搜索许可" placeholder="搜索客户、产品或许可编号" value={search} allowClear
          prefix={<SearchOutlined />} onChange={e => { setPage(1); setSearch(e.target.value) }} />
        <Select aria-label="许可状态" value={filter} onChange={value => { setFilter(value); setPage(1) }}
          options={['全部状态', '有效', '即将到期', '已过期'].map(value => ({ value, label: value }))} />
        <span role="status">共 {rows.length} 项</span>
      </div>
      <table className={s.table} aria-label="许可列表">
        <thead><tr>{['客户与编号', '产品', '席位', '截止日', '状态', '操作'].map(h =>
          <th scope="col" key={h}>{h}</th>)}</tr></thead>
        <tbody>{rows.slice((page - 1) * size, page * size).map((row, i) =>
          <tr key={row.id}>
            <th scope="row">{row.owner}<span className={s.ref}>{row.id}</span></th>
            <td data-field="产品">{row.product}</td>
            <td data-field="席位">{row.seats}</td>
            <td data-field="截止日">{row.expires}</td>
            <td data-field="状态"><Status tone={state(row).tone}>{state(row).text}</Status></td>
            <td data-field="操作">
              <Button type="primary" data-probe={i === 0 ? 'action' : undefined} disabled={!editable}
                onClick={() => open(row)}>续期</Button>
            </td>
          </tr>)}</tbody>
      </table>
      {!rows.length && <p role="status">没有匹配的许可</p>}
      <div className={s.pages}>
        <Pagination simple={{ readOnly: true }} current={page} total={rows.length} pageSize={size}
          showSizeChanger={false} hideOnSinglePage onChange={setPage} />
      </div>
    </Panel>
    <Review open={Boolean(target)} title="确认续期" action="确认续期" confirm={renew} close={close}
      disabled={Boolean(error) || !editable} error={failure}>
      {target && <>
        <Details values={[['客户', target.owner], ['许可编号', target.id], ['产品', target.product],
          ['席位', String(target.seats)], ['原截止日', target.expires], ['修订', String(target.revision)]]} />
        <Form layout="vertical" component="div">
          <Form.Item label="新截止日" htmlFor="until" validateStatus={error ? 'error' : undefined}
            help={error || '格式为 YYYY-MM-DD，按 UTC 零点截止'}>
            <Input id="until" value={until} onChange={e => { setUntil(e.target.value); dirty(true) }}
              placeholder="YYYY-MM-DD" aria-invalid={Boolean(error)} />
          </Form.Item>
        </Form>
      </>}
    </Review>
  </>
}
