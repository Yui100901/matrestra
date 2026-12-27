import { useState } from 'react'
import { Button, Input } from 'antd'
import type { Product } from '../../api/generated'
import { LoadState, Panel, Status } from '../../ui'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { states } from './policy'
import s from '../../patterns/Fields.module.css'

const size = 12

export default function ProductCollection({ data, failed }: { data?: Product[]; failed: boolean }) {
  const { memory, navigate } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [start, move] = useState(memory.filters?.offset ?? 0)
  const term = keyword.trim().toLowerCase()
  const items = data?.filter(p => !term || p.name.toLowerCase().includes(term) || p.id.toLowerCase().includes(term))
  const offset = items ? Math.min(start, Math.max(0, Math.ceil(items.length / size) - 1) * size) : start
  useListPosition(memory, !!items, { keyword, offset })
  return <Panel title="产品清单">
    <Input allowClear value={keyword} aria-label="搜索产品" placeholder="按名称或产品标识搜索"
      onChange={e => { search(e.target.value); move(0) }} />
    {!items ? !failed && <LoadState state="loading" /> : !items.length ? <LoadState state="empty" /> : <>
      {items.slice(offset, offset + size).map(p =>
        <article key={p.id} className={s.row} data-list-row={p.id} aria-label={p.name}>
          <div className={s.grow}>
            <a href={'/console/products?' + new URLSearchParams({ product: p.id })} onClick={e => {
              if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
              e.preventDefault()
              navigate(e.currentTarget.pathname + e.currentTarget.search)
            }}><strong>{p.name}</strong></a>
            <div><CopyableID value={p.id} label="复制产品编号" /></div>
          </div>
          <span>{p.latestPublished ? '最新发布 ' + p.latestPublished : '暂无已发布版本'}</span>
          <span>已安装 {p.activeInstallations ?? 0} · 功能 {p.features.length} 项</span>
          <Status tone={p.state === 'active' ? 'success' : 'warning'}>{states[p.state]}</Status>
        </article>)}
      {items.length > size && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - size)}>上一页</Button>
        <span>第 {offset / size + 1} / {Math.ceil(items.length / size)} 页 · 共 {items.length} 个产品</span>
        <Button disabled={offset + size >= items.length} onClick={() => move(offset + size)}>下一页</Button>
      </div>}
    </>}
  </Panel>
}
