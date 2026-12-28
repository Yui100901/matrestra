import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { ArrowLeftOutlined, DatabaseOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerImage, ContainerInventory, ContainerItem, ContainerPage } from '../../api/generated'
import Resources, { Retention } from './Resources'
import ImageHistory from './ImageHistory'
import { heldBy } from './assetReferences'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import { Code, ContainerLogLink, HostFacts, reference, stamp, status, Summary, target } from './Common'
import type { ImagePlan } from './ImageAction'
import { ImageTools } from './ImageTools'
import s from '../../patterns/Fields.module.css'
import css from './Images.module.css'

const size = (n: number) => {
  if (n <= 0) return '—'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let at = 0
  while (n >= 1024 && at < units.length - 1) { at++; n /= 1024 }
  return n.toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' ' + units[at]
}
const short = (id: string) => id.replace(/^sha256:/, '').slice(0, 12)
const created = (v: ContainerImage) => v.createdAt > 0 ? stamp(v.createdAt) : '—'
const usage = (containers: ContainerItem[]) => containers.length ? containers.length + ' 个容器' : '未使用'

type Props = {
  client: Client; host: ContainerHost; page: ContainerPage; current: string
  open: (id: string) => void; changed: () => void; select: (id: string) => void
  prepare: (plan: ImagePlan) => void; registry: (settings?: boolean) => void
}

function Detail({ client, host, page, open, prepare, registry, item, containers }: Pick<Props, 'client' | 'host' | 'page' | 'open' | 'prepare' | 'registry'> & {
  item: ContainerImage; containers: ContainerItem[]
}) {
  const blocked = heldBy(item) || (item.protected ? '该镜像已启用保留保护。' : containers.length > 0 ? '请先处理引用该镜像的容器，包括已停止的容器。'
    : item.tags.length > 1 ? '多个标签指向该镜像，无法直接删除。' : '')
  const records = page.items.filter(v => v.image === item.id && v.host.engine === host.engine)
  return <div className={s.stack}>
    <div className={css.detail}>
      <div className={s.actions}><strong className={s.grow}>{item.tags[0] || '无标签镜像'}</strong>
        <Tag color={containers.length ? 'success' : undefined}>{usage(containers)}</Tag>
        {heldBy(item) && <Tag color="warning">{heldBy(item)}</Tag>}
        <ImageHistory client={client} host={host} image={item} canImage={page.canImage} />
      </div>
      <div className={s.muted}>{item.platform} · {size(item.size)} · 创建时间 {created(item)}</div>
      <Code label="镜像 ID" value={item.id} />
      {item.tags.map(t => <Code key={t} label="镜像标签" value={t} />)}
      {item.digests.map(d => <Code key={d} label="仓库摘要" value={d} />)}
    </div>
    {page.canImage && !host.disabledImages && <>
      <div className={s.actions}>
        {host.stage === 'test' && <Button type="primary" onClick={() => prepare({host, image:item, kind:'create', canControl:page.canControl && !host.disabledControl})}>创建容器</Button>}
        <Button onClick={() => prepare({ host, image: item, kind: 'tag' })}>添加标签</Button>
        {item.tags.length > 1 && <Button onClick={() => prepare({ host, image: item, kind: 'untag' })}>移除标签</Button>}
        {host.stage === 'test' && <Button onClick={() => prepare({ host, image: item, kind: 'deploy' })}>创建测试容器</Button>}
        <Button onClick={() => prepare({ host, image: item, kind: 'export' })}>导出镜像</Button>
        {host.stage === 'test' && (host.registryVersion > 0
          ? <Button onClick={() => prepare({ host, image: item, kind: 'push' })}>推送到仓库</Button>
          : <Button onClick={() => registry(true)}>配置推送仓库</Button>)}
        <Retention client={client} host={host} item={item} open={open}/>
        <Button danger disabled={!!blocked} onClick={() => prepare({ host, image: item, kind: 'remove' })}>删除镜像</Button>
      </div>
      {blocked && <span className={s.muted}>{blocked}</span>}
    </>}
    <div>
      <strong>关联容器 · {containers.length}</strong>
      {!containers.length && <div className={s.muted}>本机没有容器引用该镜像。</div>}
      {containers.map(v => <div key={v.id} className={s.row}>
        <span className={s.grow}>{v.name}</span>
        <Tag color={v.state === 'running' ? 'success' : undefined}>{status[v.state] ?? v.state}</Tag>
        <PageLink to="containers" params={{ project: host.projectId, target: host.targetId, container: v.id }} label="查看容器" />
        <ContainerLogLink host={host} name={v.name} />
      </div>)}
    </div>
    {!!records.length && <div>
      <strong>近期关联记录</strong>
      {records.map(v => <div key={v.id} className={s.row}>
        <Summary item={v} />
        {v.kind==='build' && v.artifactId && page.canImage && !host.disabledImages &&
          <PageLink to="projects" label="从原产物重建" params={{project:host.projectId,tab:'delivery',panel:'chains',recipe:'BUILD_IMAGE',docker:host.targetId,artifact:v.artifactId}}/>}
        <Button onClick={() => open(v.id)}>查看详情</Button>
      </div>)}
    </div>}
  </div>
}

const filters = [
  ['all', '全部镜像'], ['used', '已使用'], ['unused', '未使用'], ['untagged', '无标签'],
] as const

function Inventory({ data, ...props }: Props & { data: ContainerInventory }) {
  const [query, search] = useState('')
  const [scope, filter] = useState('all')
  const [order, sort] = useState('created')
  const { current, select } = props
  const consumers = new Map<string, ContainerItem[]>()
  for (const c of data.containers) {
    if (!consumers.has(c.image)) consumers.set(c.image, [])
    consumers.get(c.image)!.push(c)
  }
  if (current) {
    const item = data.images.find(v => v.id === current)
    return item ? <Detail {...props} item={item} containers={consumers.get(current) ?? []} /> :
      <Alert type="warning" title="当前主机未找到指定镜像，请返回清单重新选择。" />
  }
  const rows = data.images.map(item => ({ item, containers: consumers.get(item.id) ?? [] }))
  const match = query.trim().toLowerCase()
  const counts: Record<string, number> = {
    all: rows.length,
    used: rows.filter(x => x.containers.length).length,
    unused: rows.filter(x => !x.containers.length).length,
    untagged: rows.filter(x => !x.item.tags.length).length,
  }
  const visible = rows.filter(({ item, containers }) =>
    (scope === 'all' || scope === 'untagged' && !item.tags.length || scope === 'used' && !!containers.length || scope === 'unused' && !containers.length) &&
    (!match || [item.id, ...item.tags, ...item.digests, ...containers.map(v => v.name)].some(x => x.toLowerCase().includes(match))))
  visible.sort(({ item: a }, { item: b }) => order === 'size' ? b.size - a.size :
    order === 'name' ? (a.tags[0] || a.id).localeCompare(b.tags[0] || b.id) : b.createdAt - a.createdAt)
  const total = rows.reduce((n, x) => n + x.item.size, 0)
  return <div className={s.stack}>
    <div className={css.counts}>
      {filters.map(([k, label]) => <button key={k} type="button" aria-pressed={scope === k} onClick={() => filter(k)}>
        {label}<strong>{counts[k]}</strong>
      </button>)}
      <div title="包含镜像间的共享层，实际磁盘占用可能更小">合计大小<strong>{size(total)}</strong></div>
    </div>
    {!!rows.length && <div className={s.actions}>
      <Input aria-label="筛选服务器镜像" prefix={<SearchOutlined />} value={query} className={s.grow} allowClear
        onChange={e => search(e.target.value)} placeholder="镜像名、标签、摘要或容器名" />
      <Select className={css.order} aria-label="镜像排序" options={[
        { value: 'created', label: '最近创建' }, { value: 'size', label: '大小从高到低' }, { value: 'name', label: '名称排序' },
      ]} value={order} onChange={sort} />
    </div>}
    {!rows.length ? <span className={s.muted}>这台服务器上还没有镜像。</span> :
      !visible.length ? <div className={s.actions}>没有匹配的镜像<Button onClick={() => { search(''); filter('all') }}>清空筛选</Button></div> :
      <div role="group" aria-label="服务器镜像清单">
        <div className={css.headers}><span>镜像名与 ID</span><span>大小</span><span>创建时间</span><span>容器引用</span></div>
        {visible.map(({ item, containers }) => <button key={item.id} type="button" className={css.row} onClick={() => select(item.id)}>
          <span className={css.name}>
            <DatabaseOutlined aria-hidden />
            <span><strong>{item.tags[0] || '无标签镜像'}</strong>
              {item.tags.length > 1 && <span> +{item.tags.length - 1}</span>}
              <span className={css.id}>{short(item.id)} · {item.platform}</span>
            </span>
          </span>
          <span>{size(item.size)}</span><span>{created(item)}</span>
          <span><Tag color={containers.length ? 'success' : undefined}>{usage(containers)}</Tag></span>
        </button>)}
      </div>}
  </div>
}

export default function ImageInventory(props: Props) {
  const { client, host, page, current, select, registry, open, changed } = props
  const info = useQuery(client, 'containerInventory', target(host))
  const v = info.data
  const stale = v && (v.host.engine !== host.engine || reference(v.host) !== reference(host) ||
    v.host.policyRevision !== host.policyRevision || v.host.credentialVersion !== host.credentialVersion ||
    v.host.platform !== host.platform || v.host.stage !== host.stage || v.host.projectId !== host.projectId)
  return <Panel title={current ? '镜像详情' : '镜像清单'} extra={<div className={s.actions}>
    {current && <Button icon={<ArrowLeftOutlined />} onClick={() => select('')}>返回镜像清单</Button>}
    <Button icon={<ReloadOutlined />} aria-label="刷新镜像清单" loading={!v && !info.error} onClick={info.reload}>刷新</Button>
  </div>}>
    <div className={s.stack}>
      <details><summary className={css.host}>{host.name} · {host.platform} · 连接详情</summary><HostFacts host={host} /></details>
      {!current && <div className={s.actions}><Resources client={client} host={host} open={open} images={page.canImage && !host.disabledImages} control={page.canControl && !host.disabledControl}/></div>}
      {!current && page.canImage && !host.disabledImages && !stale && <div className={s.actions}>
        {host.stage === 'test' && <PageLink to="projects" label="构建镜像"
          params={{project:host.projectId,tab:'delivery',panel:'chains',recipe:'BUILD_IMAGE',docker:host.targetId}} />}
        {host.stage === 'test' && <Button type="primary" onClick={() => registry()}>{host.registry ? '拉取镜像' : '配置镜像仓库'}</Button>}
        <ImageTools client={client} host={host} hosts={page.targets} inventory={v} open={open} changed={changed} />
      </div>}
      {!v && !info.error && <LoadState state="loading" />}
      {info.error && <Alert type="error" title="无法读取镜像清单" description={info.error} action={<Button onClick={info.reload}>重试</Button>} />}
      {stale && <Alert type="warning" title="服务器配置有变化，请重新载入。" action={<Button onClick={changed}>重新载入</Button>} />}
      {v && !stale && <Inventory {...props} data={v} />}
    </div>
  </Panel>
}
