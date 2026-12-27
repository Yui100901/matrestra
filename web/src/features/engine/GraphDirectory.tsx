import { useState } from 'react'
import { Alert, Button, Input, Pagination, Select } from 'antd'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { runStatus } from '../../patterns/runStatus'
import CopyableID from '../../patterns/CopyableID'
import { useRead } from '../../patterns/useRead'
import { PageHeader, Panel, LoadState } from '../../ui'
import type { GraphSummary } from '../../api/generated'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'
import c from './Directory.module.css'

function publication(g: GraphSummary) {
  return !g.latest ? 'draft' : g.revision !== g.publishedRevision ? 'changed' : 'published'
}
const labels = { draft: '未发布', changed: '有新草稿', published: '已发布' }
const categories = [
  { label: '全部状态', value: '' }, ...Object.entries(labels).map(([value, label]) => ({ value, label })),
  { label: '最近运行失败', value: 'failed' },
]
const size = 12

export default function GraphDirectory({ context, create }: { context: Context; create?: () => void }) {
  const { memory } = useNavigation()
  const { account, client } = context
  const canRead = account.scoped.includes('engine.read')
  const list = useRead(client, 'graphList', canRead)
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [filter, choose] = useState(memory.filters?.filter ?? '')
  const [page, jump] = useState(memory.filters?.offset ?? 1)
  const query = keyword.trim().toLowerCase()
  const items = (list.data ?? []).filter(g => (g.name + ' ' + g.id).toLowerCase().includes(query) &&
    (!filter || (filter === 'failed' ? g.recent?.status === 'failed' : publication(g) === filter)))
  const current = list.data ? Math.min(page, Math.max(1, Math.ceil(items.length / size))) : page
  useListPosition(memory, !!list.data || !!list.error || !canRead, { keyword, filter, offset: current })
  return <div className={s.stack}>
    <PageHeader title="执行图" description="选择流程查看版本、触发规则或运行记录。"
      actions={create && <Button type="primary" onClick={() => {
        memory.y = window.scrollY
        create()
      }}>新建执行图</Button>} />
    {canRead ? <Panel title="图目录" extra={<Button onClick={list.reload}>刷新</Button>}>
      <div className={s.stack}>
        <div className={s.actions}>
          <Input className={c.search} allowClear aria-label="搜索执行图" placeholder="名称或标识" value={keyword}
            onChange={e => { search(e.target.value); jump(1) }} />
          <Select className={c.filter} aria-label="筛选执行图" value={filter} options={categories}
            onChange={v => { choose(v); jump(1) }} />
          {list.data && <span className={s.muted}>共 {items.length} 个流程</span>}
          {(keyword || filter) && <Button onClick={() => { search(''); choose(''); jump(1) }}>重置筛选</Button>}
        </div>
        {list.error ? <Alert type="error" title={list.error} /> : !list.data ? <LoadState state="loading" /> :
          !items.length ? <LoadState state="empty" /> : <div>
            {items.slice((current - 1) * size, current * size).map(g => <article key={g.id} className={c.item}
              data-list-row={g.id} aria-label={g.name}>
              <div>
                <strong>{g.name}</strong>
                <div>修订 {g.revision} · {labels[publication(g)]}{g.latest > 0 && ' · v' + g.latest}</div>
                <CopyableID value={g.id} label="复制执行图标识" />
              </div>
              <div>{g.recent ? <>
                <div>最近运行 v{g.recent.version} · {runStatus(g.recent.status)}</div>
                <span className={s.muted}>{new Date(g.recent.startedAt).toLocaleString('zh-CN')}</span>
              </> : <span className={s.muted}>暂无运行记录</span>}</div>
              <div className={s.actions}>
                {g.projectId && <PageLink to="projects" params={{ project: g.projectId, tab: 'delivery', panel: 'chains', chain: g.id }} label="在项目中打开" />}
                <PageLink to="engine" params={{ graph: g.id, view: 'overview' }} label="打开执行图" />
                {g.recent && <PageLink to="engine" params={{ graph: g.id, run: g.recent.id }} label="最近运行" />}
              </div>
            </article>)}
          </div>}
        {items.length > size && <Pagination current={current} pageSize={size} total={items.length} showSizeChanger={false}
          onChange={jump} responsive showLessItems />}
      </div>
    </Panel> : <Alert type="info" title="可新建执行图。查看已有流程需要对应执行图的读取权限。" />}
  </div>
}
