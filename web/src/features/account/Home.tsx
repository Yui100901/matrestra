import { Suspense, useSyncExternalStore } from 'react'
import { ClockCircleOutlined, SafetyOutlined, SolutionOutlined } from '@ant-design/icons'
import { Button } from 'antd'
import { features } from '@features'
import { useRead } from '../../patterns/useRead'
import Metric from './Metric'
import { useHomeReturn } from './useHomeReturn'
import { PageLink, useNavigation, type Destination } from '../../patterns/Navigation'
import { LoadState } from '../../ui'
import type { Context } from './Workspace'
import s from './Home.module.css'

const narrow = matchMedia('(max-width: 640px)')
function followWidth(update: () => void) {
  narrow.addEventListener('change', update)
  return () => narrow.removeEventListener('change', update)
}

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
      <span aria-hidden="true" className={s.icon}>{item.icon}</span>
      <strong>{item.label}</strong>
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
  const shortcutsFirst = useSyncExternalStore(followWidth, () => narrow.matches)
  const { links, recent, navigate } = useNavigation()
  const visible = new Map(links.filter(v => v.id !== 'home' && v.id !== 'delivery').map(v => [v.id, v]))
  const picks = (ids: string[]) => ids.flatMap(id => visible.get(id) ?? [])
  const previous = picks(recent)
  // The sidebar already pins the calendar and task centre. Favour independent
  // workflows here, then fill in from the user's other authorised destinations.
  const candidates = picks([...new Set(['servers', 'projects', 'services', 'licenses', 'catalog', 'containers',
    'nodes', 'telemetry', 'members', 'audit', 'grants', 'modules',
    ...[...visible.keys()].filter(id => section(id) !== '个人')])])
  const shortcuts = candidates.filter(item => !previous.includes(item)).slice(0, 6)
  const status = features.filter(v => v.Overview && visible.has(v.id) && (!v.showOverview || v.showOverview(props.account)))
  const Portal = links.some(v => v.id === 'delivery') && props.account.scoped.includes('delivery.artifacts')
    ? features.find(v => v.id === 'delivery')?.ServicePortal : undefined
  // Keep keyboard and reading order aligned when the navigation drawer is
  // closed. Stable keys preserve the loaded summaries across a rotation.
  const metrics = (!!status.length || visible.has('modules')) &&
    <section key="metrics" aria-label="运行概览" className={s.metrics}>
      {status.map(({ id, Overview }) => Overview &&
        <Suspense key={id} fallback={<LoadState state="loading" />}><Overview {...props} /></Suspense>)}
      {visible.has('modules') && <Modules {...props} />}
    </section>
  const launch = (shortcuts.length > 0 || previous.length > 0) &&
    <section key="launch" className={s.launch} aria-label="快捷访问">
      {previous.length > 0 && <section aria-label="最近访问" className={s.recent}>
        <h2><ClockCircleOutlined aria-hidden="true" /> 最近访问</h2>
        {previous.map(v => <Button key={v.id} data-home={'shortcut:' + v.id} type="text" onClick={() => navigate(v.href)}>{v.label}</Button>)}
      </section>}
      {shortcuts.length > 0 && <>
        <h2>常用入口</h2>
        <Shortcuts items={shortcuts} />
      </>}
    </section>
  return <div className={s.stack} {...restore}>
    <div className={s.title}>
      <h1>工作台</h1>
      <span>可访问 {visible.size} 个功能</span>
    </div>
    {shortcutsFirst ? [launch, metrics] : [metrics, launch]}
    {Portal && <Suspense fallback={null}><Portal {...props} /></Suspense>}
    <div className={s.tools}>
      <Button type="text" icon={<SolutionOutlined aria-hidden="true" />} data-home="permissions" onClick={() => navigate('/console/capabilities')}>核对我的权限</Button>
      <Button type="text" icon={<SafetyOutlined aria-hidden="true" />} data-home="sessions" onClick={() => navigate('/console/security')}>检查登录会话</Button>
    </div>
  </div>
}
