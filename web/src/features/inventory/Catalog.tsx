import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Dropdown, Input, Pagination, Select } from 'antd'
import { DownOutlined, DownloadOutlined, SearchOutlined } from '@ant-design/icons'
import type { CatalogPage, CatalogQuery } from '../../api/generated'
import { reason } from '../../api/client'
import { nodeHref, NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import c from './Catalog.module.css'
import NextStep from '../../patterns/NextStep'
import { useRead } from '../../patterns/useRead'
import { type Filters, useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { describe } from '../account/moduleGuide'
import type { Context } from '../account/Workspace'
import { has, kinds, options } from './labels'
import { labeledValues, Labels, ProfileEditor } from './CatalogFields'
import { Conditions, SavedViews, useViews } from './CatalogViews'
import s from '../../patterns/Fields.module.css'

const initial: CatalogQuery = { keyword: '', kind: '', includeRetired: false, offset: 0, limit: 20 }

export default function Catalog(props: Context) {
  const { memory } = useNavigation()
  const [prior] = useState(memory.filters)
  const views = useViews(props.client)
  const ref = prior?.catalogView
  // Check the owner list before restoring criteria from a saved view. A
  // changed revision must not silently load, overwrite or query the old one.
  if (ref && !views.data && !views.error) return <LoadState state="loading" />
  const stale = ref && (ref.access !== props.account.revision ||
    !views.data?.some(v => v.id === ref.id && v.revision === ref.revision))
  return <Directory {...props} prior={stale ? undefined : prior} invalid={!!stale} views={views} />
}

function Directory({ client, account, prior, invalid, views }: Context & {
  prior?: Filters; invalid: boolean; views: ReturnType<typeof useViews>
}) {
  const { links, memory, navigate } = useNavigation()
  const destinations = links.filter(v => v.nodeTarget)
  const caps = useRead(client, 'capabilities', destinations.length > 0)
  const authorized = new Map<string, Set<string>>()
  for (const o of caps.data?.objects ?? []) {
    const rights = authorized.get(o.id) ?? new Set<string>()
    for (const point of o.actions) rights.add(point)
    authorized.set(o.id, rights)
  }
  function related(id: string) {
    if (caps.error) return <Button onClick={() => void caps.reload()}>重新检查可用入口</Button>
    if (destinations.length && !caps.data) return <span>检查可用入口…</span>
    const eligible = destinations.filter(v => v.nodeTarget?.some(p => authorized.get(id)?.has(p)))
    if (!eligible.length) return <span className={s.muted}>仅可查看摘要</span>
    const more = eligible.filter(v => v.id !== 'nodes')
    return <>
      {eligible.some(v => v.id === 'nodes') && <NodeLink node={id} to="nodes" label="节点详情" />}
      {!!more.length && <Dropdown trigger={['click']} placement="bottomRight"
        getPopupContainer={trigger => trigger.closest('article') ?? trigger.parentElement!}
        menu={{ items: more.map(v => {
          const href = nodeHref(v.href, id)
          return { key: v.id, label: <a href={href}>打开{v.label}</a>, onClick: ({ domEvent: e }) => {
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
            e.preventDefault()
            navigate(href)
          } }
        }) }}>
        <Button>更多<DownOutlined aria-hidden="true" /></Button>
      </Dropdown>}
    </>
  }
  const [expanded, expand] = useState(prior?.catalogExpanded ?? invalid)
  const [view, bind] = useState(prior?.catalogView)
  const [discarded, setDiscarded] = useState(invalid)
  const [keyword, edit] = useState(prior?.keyword ?? '')
  const [q, search] = useState<CatalogQuery>({ ...initial, keyword, kind: prior?.kind ?? '', conditions: prior?.conditions,
    offset: prior?.offset ?? 0, includeRetired: prior?.includeRetired ?? false })
  const [suggest, toggle] = useState(prior?.suggest ?? false)
  const [result, show] = useState<{ query: CatalogQuery; page: CatalogPage; suggest: boolean }>()
  // Each submission, even a retry with identical criteria, owns its result.
  const page = result?.query === q && result.suggest === suggest ? result.page : undefined
  const pending = keyword.trim() !== q.keyword
  const [error, fail] = useState('')
  const [saving, save] = useState(false)
  const exportRequest = useRef(0)
  const [selected, select] = useState<string[]>([])
  const [targets, change] = useState<string[]>([])
  const [notice, notify] = useState('')
  const count = [q.keyword, q.kind, suggest, q.includeRetired].filter(Boolean).length + (q.conditions?.length ?? 0)
  const filtered = count > 0
  const createLinks = links.filter(v => (v.id === 'nodes' && has(account, 'nodes.create')) ||
    (v.id === 'services' && account.permissions.includes('services.create')))
  const schema = page?.schema
  const profiles = new Map(page?.profiles?.map(p => [p.id, p]))
  const editable = page?.profiles?.filter(p => p.editable) ?? []
  function saved(message: string) {
    notify(message)
    search({ ...q })
  }
  useListPosition(memory, !!page, { keyword: q.keyword, kind: q.kind, conditions: q.conditions, includeRetired: q.includeRetired, offset: q.offset, suggest, catalogView: view, catalogExpanded: expanded })
  useLayoutEffect(() => {
    select([])
    change([])
    save(false)
    // Invalidate in-flight exports on edits, a new search and departure.
    return () => { exportRequest.current++ }
  }, [keyword, q, suggest, client])
  useEffect(() => {
    let active = true
    show(undefined)
    fail('')
    void client.call(suggest ? 'catalogSuggest' : 'catalogSearch', q).then(v => {
      if (!active) return
      if (!v.items.length && q.offset > 0 && q.offset >= v.total) {
        search({ ...q, offset: Math.max(0, Math.ceil(v.total / q.limit) - 1) * q.limit })
      } else show({ query: q, page: v, suggest })
    }).catch(err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, q, suggest])
  function submit(patch: Partial<CatalogQuery> = {}) {
    search({ ...q, keyword: keyword.trim(), offset: 0, ...patch })
  }
  function openView(criteria: CatalogQuery, ref?: { id: string; revision: number }) {
    bind(ref && { id: ref.id, revision: ref.revision, access: account.revision })
    setDiscarded(false)
    edit(criteria.keyword)
    toggle(false)
    search({ ...criteria, offset: 0, limit: initial.limit })
  }
  async function download() {
    if (saving || pending || suggest || !page?.items.length) return
    const request = ++exportRequest.current
    const current = () => request === exportRequest.current && !client.signal.aborted
    save(true)
    try {
      const result = await client.call('catalogExport', q)
      if (!current()) return
      // Export permission can be narrower than read access. Never substitute
      // an item from a different page if the authorized result has shifted.
      if (result.items.some(item => !page.items.some(v => v.id === item.id && v.revision === item.revision))) {
        fail('导出范围与当前页不一致，请重新搜索或缩小筛选范围。')
        return
      }
      const rows = result.items.map(v => {
        const profile = result.profiles?.find(p => p.id === v.id)
        return result.schema && profile ? { ...v, management: labeledValues(result.schema, profile.values) } : v
      })
      const href = URL.createObjectURL(new Blob([JSON.stringify(rows, null, 2)], { type: 'application/json' }))
      const link = document.createElement('a')
      link.href = href
      link.download = 'catalog-' + (1 + q.offset / q.limit) + '.json'
      link.click()
      setTimeout(() => URL.revokeObjectURL(href), 1000)
    } catch (err) { if (current()) fail(reason(err)) } finally { if (current()) save(false) }
  }

  return <div className={s.stack}>
    <PageHeader title="资源目录" description="按名称或标识搜索。历史记录只保留摘要，不能作为新引用目标。"
      actions={<>
        {!!createLinks.length && <Dropdown trigger={['click']} menu={{ items: createLinks.map(v => ({
          key: v.id, label: v.id === 'nodes' ? '登记节点' : '登记服务',
          onClick: () => navigate(v.href + '?register=1'),
        })) }}>
          <Button type="primary">登记资源<DownOutlined aria-hidden="true" /></Button>
        </Dropdown>}
        {schema && account.permissions.includes('catalog.define') &&
          <Button onClick={() => navigate('/console/catalog?section=fields')}>管理属性与标签</Button>}
        {has(account, 'catalog.export') && !suggest && <Button icon={<DownloadOutlined aria-hidden="true" />} disabled={pending || !page?.items.length}
          loading={saving} onClick={() => void download()}>导出本页 JSON</Button>}
      </>} />
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
    {discarded && <Alert type="warning" title="原视图或权限已变化，未恢复旧条件。请重新选择可用视图。"
      closable={{ onClose: () => setDiscarded(false) }} />}
    <div className={c.toggle}>
      <Button block aria-expanded={expanded} aria-controls="catalog-filter" onClick={() => expand(!expanded)}>
        筛选条件（已选 {count} 项）<DownOutlined aria-hidden="true" />
      </Button>
    </div>
    <section id="catalog-filter" className={c.filters} data-open={expanded} aria-label="筛选资源">
      <div className={c.search}>
        <label className={s.field}>关键词<Input aria-label="关键词" allowClear maxLength={128} value={keyword}
          onChange={e => edit(e.target.value)} onPressEnter={() => submit()} /></label>
        <label className={s.field}>资源类别<Select aria-label="资源类别" value={q.kind} options={[{ value: '', label: '全部类别' }, ...options({ ...kinds, service: '服务' })]}
          onChange={kind => submit({ kind })} /></label>
        <div className={s.actions}>
          <Checkbox checked={q.includeRetired} disabled={suggest} onChange={e => submit({ includeRetired: e.target.checked })}>包含已删除</Checkbox>
          <Checkbox checked={suggest} onChange={e => { bind(undefined); toggle(e.target.checked); submit({ includeRetired: false, conditions: [] }) }}>仅看引用建议</Checkbox>
          <Button type="primary" icon={<SearchOutlined aria-hidden="true" />} onClick={() => submit()}>搜索</Button>
          <Button onClick={() => { notify(''); openView(initial) }}>清除筛选</Button>
        </div>
      </div>
      <div className={c.views}>
        {schema && schema.fields.length > 0 &&
          <Conditions schema={schema} values={q.conditions ?? []} change={conditions => submit({ conditions })} />}
        {!suggest && <SavedViews key={view?.id ?? ''} client={client} views={views} applied={view}
          detach={() => bind(undefined)} schema={schema} query={q} pending={pending} open={openView} notify={notify} />}
      </div>
    </section>
    {error && (page ? <Alert type="error" title={error} showIcon /> :
      <NextStep kind="error" message={error} retry={() => search({ ...q })} />)}
    {!page ? !error && <LoadState state="loading" /> : <Panel title={'匹配 ' + page.total + ' 项'}
      extra={editable.length > 0 && <div className={s.actions}>
        <Checkbox disabled={pending} checked={selected.length === editable.length} indeterminate={!!selected.length && selected.length < editable.length}
          onChange={e => select(e.target.checked ? editable.map(p => p.id) : [])}>选择本页可编辑项</Checkbox>
        <Button disabled={pending || !selected.length} onClick={() => change(selected)}>批量设置属性（{selected.length}）</Button>
      </div>}>
      {schema && !schema.fields.length && account.permissions.includes('catalog.define') &&
        <div className={s.muted}>可在「管理属性与标签」定义楼层、团队等共用属性。</div>}
      {pending && <Alert type="warning" showIcon title="关键词尚未生效，仍显示上次查询结果"
        description="按回车或点击“搜索”后，再选择、导出、设置属性或保存视图。" />}
      {!page.items.length && (filtered ?
        <Alert type="info" showIcon title="当前条件没有匹配结果" description="调整关键词或类别，或用上方的“清除筛选”查看全部可见资源。" /> :
        createLinks.length ?
          <NextStep kind="empty" message="可在对应模块登记资源。目录只展示你有权查看的摘要。"
            action={createLinks.map(v => <PageLink key={v.id} to={v.id} label={'前往' + v.label} />)} /> :
          <NextStep kind="readonly" message="目录只展示你有权查看的摘要。可核对资源范围和登记权限。"
            action={<PageLink to="capabilities" label="查看我的权限" />} />)}
      {page.items.map(item => <article className={c.row} key={item.id} data-list-row={item.id} aria-label={item.name}>
        {profiles.get(item.id)?.editable && <Checkbox disabled={pending} aria-label={'选择' + item.name} checked={selected.includes(item.id)}
          onChange={e => select(e.target.checked ? [...selected, item.id] : selected.filter(id => id !== item.id))} />}
        <div className={c.identity}>
          <a className={c.title} href={'/console/catalog?' + new URLSearchParams({ resource: item.id })} onClick={e => {
            if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
            e.preventDefault()
            navigate(e.currentTarget.pathname + e.currentTarget.search)
          }}>{item.name}</a>
          <CopyableID value={item.id} />
          {schema && <Labels schema={schema} values={profiles.get(item.id)?.values ?? []} />}
        </div>
        <span className={s.muted} title={describe(item.owner).title}>
          {item.kind === 'service' ? '服务' : kinds[item.kind] ?? item.kind}
          <span className={c.origin}> · {describe(item.owner).title}</span> · 修订 {item.revision}
          <span className={c.updated}>{item.updatedAt ? '更新于 ' + new Date(item.updatedAt).toLocaleString() : '更新时间未知'}</span>
        </span>
        <Status>{item.retired ? '已删除' : item.historical ? '历史摘要' : '在册'}</Status>
        <div className={c.actions} role="group" aria-label="资源操作">
          {profiles.get(item.id)?.editable && <Button disabled={pending} onClick={() => change([item.id])}>设置属性</Button>}
          {page.documentTargets?.includes(item.id) && <Button onClick={() => navigate('/console/catalog?' +
            new URLSearchParams({ resource: item.id, section: 'documents' }))}>文档与附件</Button>}
          {item.historical || item.retired ? <span className={s.muted}>历史记录不能打开当前详情</span> :
            item.owner === 'nodes' && related(item.id)}
        </div>
      </article>)}
      <Pagination simple hideOnSinglePage disabled={pending} total={page.total} pageSize={q.limit} current={q.offset / q.limit + 1}
        onChange={n => search({ ...q, offset: (n - 1) * q.limit })} />
    </Panel>}
    {schema && page && targets.length > 0 && <ProfileEditor client={client} page={page} schema={schema}
      items={page.items.filter(v => targets.includes(v.id))} close={() => change([])} saved={saved} />}
  </div>
}
