import { useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import { nodeHref } from '../../patterns/Navigation'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { shortID } from '../../patterns/identifier'
import { useRead } from '../../patterns/useRead'
import { kinds } from './labels'
import css from './NodeSearch.module.css'

// Searching the menu alone must not read any inventory. Resolve the scoped
// list once on request and discard it when the search is cleared.
export default function NodeSearch({ client, term, go }: {
  client: Client; term: string; go: (href: string) => void
}) {
  const [open, show] = useState(false)
  const { data, error, reload } = useRead(client, 'nodeList', open)
  if (!open) return <Button block onClick={() => show(true)}>在节点中搜索</Button>
  if (error) return <Button block onClick={reload}>重试节点搜索</Button>
  if (!data) return <span role="status">正在读取可见节点…</span>
  const hits = data.filter(n => matchesSearch(term, n.id, ...nameTerms(n.name), kinds[n.kind] ?? n.kind))
  return <div className={css.hits} role="group" aria-label="节点搜索结果">
    <small role="status">匹配节点 · {hits.length}{hits.length > 8 && '，显示前 8 台，请缩小范围'}</small>
    {hits.slice(0, 8).map(n => {
      const href = n.kind === 'server' ? '/console/servers?' + new URLSearchParams({ server:n.id }) : nodeHref('/console/nodes', n.id)
      return <a key={n.id} href={href} aria-label={'节点详情 · ' + n.name + ' · ' + n.id} onClick={e => {
        if (e.ctrlKey || e.shiftKey || e.metaKey || e.altKey) return
        e.preventDefault()
        go(href)
      }}>
        <span>{n.name}</span>
        <small>{kinds[n.kind]} · {shortID(n.id)}</small>
      </a>
    })}
  </div>
}
