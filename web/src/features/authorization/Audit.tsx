import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { ok: '成功', denied: '拒绝', failed: '失败', error: '错误' }

export default function Audit({ client }: Context) {
  const { data, error, reload } = useRead(client, 'audit')
  const [query, search] = useState('')
  const [outcome, select] = useState('')
  const word = query.trim().toLowerCase()
  const results = data?.filter(r => (!outcome || r.outcome === outcome) &&
    [r.subject, r.target, r.action].some(v => v.toLowerCase().includes(word)))
  const choices = [...new Set(data?.map(r => r.outcome))]
  return <div className={s.stack}>
    <PageHeader title="空间审计" description="按写入顺序查看本空间最近 100 条记录。筛选仅作用于本次读取的记录。"
      actions={<Button onClick={() => void reload()}>刷新记录</Button>} />
    <div className={s.fields}>
      <label className={s.field}>查找记录<Input aria-label="查找记录" value={query} allowClear maxLength={160}
        placeholder="操作、主体或目标标识" onChange={e => search(e.target.value)} /></label>
      <label className={s.field}>执行结果<Select aria-label="执行结果" value={outcome} onChange={select}
        options={['', ...choices].map(v => ({ value: v, label: !v ? '全部结果' : labels[v] || v }))} /></label>
    </div>
    {error ? <Alert type="error" showIcon title={error} action={<Button onClick={() => void reload()}>重试</Button>} /> :
      !results ? <LoadState state="loading" /> :
        <Panel title={'匹配记录 · ' + results.length}>
          {!results.length && <LoadState state="empty" />}
          {results.map((row, i) => <article key={i} className={s.row} aria-label={row.action}>
            <div className={s.grow}>
              <strong>{row.action}</strong>
              <div className={s.code}>主体 {row.subject}</div>
              <div className={s.code}>目标 {row.target}</div>
              <time className={s.muted} dateTime={new Date(row.at).toISOString()}>
                {new Date(row.at).toLocaleString('zh-CN', { hour12: false })}
              </time>
            </div>
            <Status tone={row.outcome === 'ok' ? 'success' : row.outcome === 'denied' ? 'warning' : 'neutral'}>
              {labels[row.outcome] || row.outcome}
            </Status>
          </article>)}
        </Panel>}
  </div>
}
