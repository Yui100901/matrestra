import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, Pagination, Select } from 'antd'
import { DownloadOutlined, SearchOutlined } from '@ant-design/icons'
import type { CatalogPage, CatalogQuery } from '../../api/generated'
import { reason } from '../../api/client'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { has, kinds, options } from './labels'
import s from '../../patterns/Fields.module.css'

const initial: CatalogQuery = { keyword: '', kind: '', includeRetired: false, offset: 0, limit: 20 }

export default function Catalog({ client, account }: Context) {
  const [keyword, edit] = useState('')
  const [q, search] = useState(initial)
  const [suggest, toggle] = useState(false)
  const [page, show] = useState<CatalogPage>()
  const [error, fail] = useState('')
  const [saving, save] = useState(false)
  useEffect(() => {
    let active = true
    show(undefined)
    fail('')
    void client.call(suggest ? 'catalogSuggest' : 'catalogSearch', q).then(v => {
      if (active) show(v)
    }).catch(err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, q, suggest])
  function submit(patch: Partial<CatalogQuery> = {}) {
    search({ ...q, keyword: keyword.trim(), offset: 0, ...patch })
  }
  async function download() {
    save(true)
    try {
      const result = await client.call('catalogExport', q)
      const href = URL.createObjectURL(new Blob([JSON.stringify(result.items, null, 2)], { type: 'application/json' }))
      const link = document.createElement('a')
      link.href = href
      link.download = 'catalog-' + (1 + q.offset / q.limit) + '.json'
      link.click()
      setTimeout(() => URL.revokeObjectURL(href), 1000)
    } catch (err) { fail(reason(err)) } finally { save(false) }
  }

  return <div className={s.stack}>
    <PageHeader title="资源目录" description="按名称或标识搜索。历史记录只保留摘要，不能作为新引用目标。"
      actions={has(account, 'catalog.export') && !suggest && <Button icon={<DownloadOutlined aria-hidden="true" />} disabled={!page?.items.length}
        loading={saving} onClick={() => void download()}>导出本页 JSON</Button>} />
    <Panel title="筛选资源">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>关键词<Input aria-label="关键词" allowClear maxLength={128} value={keyword}
            onChange={e => edit(e.target.value)} onPressEnter={() => submit()} /></label>
          <label className={s.field}>资源类别<Select aria-label="资源类别" value={q.kind} options={[{ value: '', label: '全部类别' }, ...options(kinds)]}
            onChange={kind => submit({ kind })} /></label>
        </div>
        <div className={s.actions}>
          <Checkbox checked={q.includeRetired} disabled={suggest} onChange={e => submit({ includeRetired: e.target.checked })}>包含已删除</Checkbox>
          <Checkbox checked={suggest} onChange={e => { toggle(e.target.checked); submit({ includeRetired: false }) }}>仅看引用建议</Checkbox>
          <Button type="primary" icon={<SearchOutlined aria-hidden="true" />} onClick={() => submit()}>搜索</Button>
        </div>
      </div>
    </Panel>
    {error && <Alert type="error" title={error} showIcon />}
    {!page ? !error && <LoadState state="loading" /> : <Panel title={'匹配 ' + page.total + ' 项'}>
      {!page.items.length && <LoadState state="empty" />}
      {page.items.map(item => <div className={s.row} key={item.id}>
        <div className={s.grow}><strong>{item.name}</strong><div className={s.code}>{item.id}</div></div>
        <span>{kinds[item.kind] ?? item.kind} · {item.owner} · 修订 {item.revision}</span>
        <Status>{item.retired ? '已删除' : item.historical ? '历史摘要' : '在册'}</Status>
        <Button onClick={() => {
          if (navigator.clipboard) void navigator.clipboard.writeText(item.id).catch(() => fail('复制失败，请手动选择标识'))
          else fail('当前连接不支持剪贴板，请手动选择标识')
        }}>复制标识</Button>
      </div>)}
      <Pagination simple hideOnSinglePage total={page.total} pageSize={q.limit} current={q.offset / q.limit + 1}
        onChange={n => search({ ...q, offset: (n - 1) * q.limit })} />
    </Panel>}
  </div>
}
