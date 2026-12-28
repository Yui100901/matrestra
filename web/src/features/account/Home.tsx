import { Suspense } from 'react'
import { ArrowRightOutlined, ClockCircleOutlined } from '@ant-design/icons'
import { Button } from 'antd'
import { features } from '@features'
import { useRead } from '../../patterns/useRead'
import Metric from './Metric'
import { useHomeReturn } from './useHomeReturn'
import { PageLink, useNavigation, type Destination } from '../../patterns/Navigation'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from './Workspace'
import s from './Home.module.css'

// Keep the original section names as search aliases for authorized pages.
const sections = [
  ['日程与任务', ['tasks', 'calendar']],
  ['资源与接入', ['catalog', 'nodes', 'node-types', 'node-groups', 'devices', 'servers', 'vault']],
  ['设备与控制', ['device-overview', 'telemetry', 'inbox', 'actions', 'batches', 'scenes']],
  ['项目与运维', ['projects', 'engine', 'services', 'containers', 'images', 'delivery', 'ops', 'logs', 'ai']],
  ['应用与许可', ['clients', 'references', 'products', 'licenses']],
  ['空间与权限', ['settings', 'members', 'roles', 'grants', 'grant-groups', 'delegation', 'effective', 'audit', 'spaces', 'modules']],
  ['个人', ['security', 'notifications', 'capabilities']],
] as const

export function section(id: string) {
  if (id === 'home') return ''
  return sections.find(([, entries]) => entries.some(v => v === id))?.[0] ?? '其他'
}

function Shortcuts({ items }: { items: Destination[] }) {
  const { navigate } = useNavigation()
  return <div className={s.grid} data-count={items.length}>
    {items.map(item => <button type="button" className={s.item} key={item.id} data-home={'shortcut:' + item.id}
      onClick={() => navigate(item.href)}>
      <span className={s.icon}>{item.icon}</span>
      <strong>{item.label}</strong>
      <ArrowRightOutlined aria-hidden="true" />
    </button>)}
  </div>
}

function Modules({ client, accessCheck, refreshAccess }: Context) {
  const { data, error } = useRead(client, 'modules', true, String(accessCheck))
  const count = (state: string) => data?.filter(m => m.state === state).length
  const draining = count('draining')
  return <Metric title="已启用模块" refresh="刷新模块状态" reload={refreshAccess} error={error}
    value={count('enabled')} unit="个"
    hint={'已停用 ' + count('disabled') + ' 个' + (draining ? ' · 排空中 ' + draining + ' 个' : '')}>
    <PageLink to="modules" label="查看模块状态" />
  </Metric>
}

export default function Home(props: Context) {
  const restore = useHomeReturn()
  const { links, recent, navigate } = useNavigation()
  const visible = new Map(links.filter(v => v.id !== 'home' && v.id !== 'delivery').map(v => [v.id, v]))
  const picks = (ids: string[]) => ids.flatMap(id => visible.get(id) ?? [])
  const candidates = picks([...new Set(['tasks', 'calendar', 'catalog', 'projects', 'telemetry', 'nodes', 'actions', 'batches',
    'devices', 'scenes', 'members', 'audit', 'modules', 'grants',
    ...[...visible.keys()].filter(id => section(id) !== '个人'), 'capabilities', 'security'])])
  const limit = candidates.length >= 8 ? 8 : candidates.length >= 6 ? 6 : 4
  const shortcuts = candidates.slice(0, limit)
  const status = features.filter(v => v.Overview && visible.has(v.id) && (!v.showOverview || v.showOverview(props.account)))
  const previous = picks(recent)
  const { space, member } = props.account
  const Portal = links.some(v => v.id === 'delivery') && props.account.scoped.includes('delivery.artifacts')
    ? features.find(v => v.id === 'delivery')?.ServicePortal : undefined
  return <div className={s.stack} {...restore}>
    <PageHeader title="工作台" description={space.name + ' · ' + member.displayName + ' · ' + member.handle} />
    {!!previous.length && <section aria-label="最近访问" className={s.recent}>
      <span><ClockCircleOutlined /> 最近访问</span>
      {previous.map(v => <Button key={v.id} data-home={'recent:' + v.id} size="small" onClick={() => navigate(v.href)}>{v.label}</Button>)}
    </section>}
    <Panel title="常用入口"><Shortcuts items={shortcuts} /></Panel>
    {(!!status.length || visible.has('modules')) && <section aria-label="运行概览" className={s.metrics}>
      {status.map(({ id, Overview }) => Overview &&
        <Suspense key={id} fallback={<LoadState state="loading" />}><Overview {...props} /></Suspense>)}
      {visible.has('modules') && <Modules {...props} />}
    </section>}
    {Portal && <Suspense fallback={null}><Portal {...props} /></Suspense>}
    <Panel title="当前空间">
      <div className={s.help}>可访问 {visible.size} 个功能。按 Ctrl / ⌘ K 打开全局搜索，用方向键选择资源或功能，按 Enter 打开。</div>
      <div className={s.tools}>
        <Button data-home="permissions" onClick={() => navigate('/console/capabilities')}>核对我的权限</Button>
        <Button data-home="sessions" onClick={() => navigate('/console/security')}>检查登录会话</Button>
      </div>
    </Panel>
  </div>
}
