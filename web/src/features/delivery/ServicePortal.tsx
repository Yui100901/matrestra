import { useEffect, useState } from 'react'
import { Alert, Button, Input, Pagination, Select, Tag } from 'antd'
import { ReloadOutlined, StarFilled, StarOutlined } from '@ant-design/icons'
import type { PortalQuery, PortalService } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { Panel } from '../../ui'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { PageLink } from '../../patterns/Navigation'
import AddressShortcut, { useReadings, type Readings } from './AddressShortcut'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

const empty: PortalQuery = { projectId:'', tag:'', search:'', favorites:false, offset:0 }

function Shortcut({ item, toggle, busy, readings }: { item:PortalService; toggle:()=>void; busy:boolean; readings?: Readings }) {
  const title = (item.favorite ? '取消收藏' : '收藏') + '「' + item.name + '」'
  return <article className={css.service} aria-label={item.projectName + ' · ' + item.name}>
    <div className={s.actions}>
      <strong className={s.grow}>{item.name}</strong>
      <Button type="text" icon={item.favorite ? <StarFilled style={{color:'var(--warning)'}} /> : <StarOutlined />}
        aria-label={title} aria-pressed={item.favorite} title={title} disabled={busy} onClick={toggle} />
    </div>
    <div className={s.actions}>
      <PageLink to="projects" params={{ project:item.projectId, tab:'delivery', panel:'services', focusService:item.service }} label={item.projectName} />
      {item.tags.map(tag => <Tag key={tag}>{tag}</Tag>)}
    </div>
    <div className={css.shortcuts}>{item.addresses.map(a =>
      <AddressShortcut key={a.url} item={a} readings={readings} />)}</div>
  </article>
}

export default function ServicePortal({ client, accessCheck }: Context) {
  const [refresh, tick] = useState(0)
  const [query, set] = useState(empty)
  const [term, type] = useState('')
  const [starsOnly, starFilter] = useState(false)
  const size = starsOnly ? 6 : 12
  const list = useQuery(client,'deliveryPortal',{ ...query, favorites:starsOnly },true,String(accessCheck)+'/'+refresh)
  const { data, error, reload } = list
  const readings = useReadings(client, String(accessCheck), data?.items)
  const { run, busy, error:changeError, clear } = useAction()
  const filter = (patch:Partial<PortalQuery>) => { clear(); set(q => ({...q, ...patch, offset:0})) }
  const toggle = (v:PortalService) => run(async () => {
    try {
      await client.call('deliveryFavorite',{ projectId:v.projectId, service:v.service, revision:v.revision, favorite:!v.favorite })
    } finally { reload() }
  })
  useEffect(() => {
    if (data && query.offset > 0 && query.offset >= data.total)
      set(q => ({ ...q, offset:Math.max(0, Math.ceil(data.total / size) - 1) * size }))
  }, [data, query.offset, size])
  useEffect(() => {
    // Recheck membership and saved addresses when returning from a service.
    const back = () => { if (!document.hidden) tick(x => x+1) }
    document.addEventListener('visibilitychange', back)
    return () => document.removeEventListener('visibilitychange', back)
  }, [])
  if (list.denied || data && !data.projects.length && !query.projectId && !query.tag && !query.search && !starsOnly) return null
  return <Panel title="服务入口" extra={<div className={s.actions}>
    <Button aria-label={starsOnly ? '全部服务' : '常用服务'} aria-pressed={starsOnly} icon={starsOnly ? <StarFilled /> : <StarOutlined />} size="small"
      onClick={() => { starFilter(!starsOnly); filter({}) }}>{starsOnly ? '全部服务' : '常用服务'}</Button>
    <Button aria-label="刷新服务入口" title="刷新服务入口" size="small" icon={<ReloadOutlined />} onClick={reload} />
  </div>}>
    <div className={s.stack}>
      <div className={s.fields}>
        <Input.Search placeholder="搜索服务、地址或标签" aria-label="搜索服务入口" allowClear value={term} maxLength={200}
          onChange={e => type(e.target.value)} onSearch={value => filter({ search:value.trim() })} />
        <Select allowClear showSearch={{ optionFilterProp:'label' }} aria-label="服务所属项目" placeholder="全部项目"
          options={data?.projects.map(v => ({ value:v.id,label:v.name }))} value={query.projectId || undefined}
          onChange={v => filter({ projectId:v || '' })} />
        <Select allowClear showSearch={{ optionFilterProp:'label' }} aria-label="服务标签筛选" placeholder="全部标签"
          options={data?.tags.map(tag => ({ value:tag,label:tag }))} value={query.tag || undefined}
          onChange={v => filter({ tag:v || '' })} />
      </div>
      {changeError && <Alert type="warning" title={changeError} />}
      {error && <Alert type="warning" title={error} action={<Button size="small" onClick={reload}>重试</Button>} />}
      {data && !data.total && <span className={s.muted}>{starsOnly ? '暂无匹配的收藏，在服务卡片上点击星标即可收藏。' : '没有匹配的服务。'}</span>}
      {data && <div className={css.cards}>
        {data.items.map(v => <Shortcut item={v} readings={readings.matches} busy={busy} toggle={() => void toggle(v)} key={v.projectId + '/' + v.service} />)}
      </div>}
      {data && data.total > size && <Pagination size="small" simple total={data.total} pageSize={size} current={1+query.offset/size}
        onChange={page => set(q => ({ ...q, offset:(page-1)*size }))} showSizeChanger={false} />}
    </div>
  </Panel>
}
