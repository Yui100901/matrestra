import { Suspense } from 'react'
import { ArrowRightOutlined, ClockCircleOutlined } from '@ant-design/icons'
import { Button } from 'antd'
import { features } from '@features'
import { useNavigation, type Destination } from '../../patterns/Navigation'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from './Workspace'
import s from './Home.module.css'

const sections = [
  ['工作台', ['tasks', 'calendar']],
  ['资源与接入', ['catalog', 'nodes', 'node-types', 'node-groups', 'devices', 'ssh', 'vault']],
  ['设备与控制', ['telemetry', 'inbox', 'actions', 'batches', 'scenes']],
  ['项目与运维', ['projects', 'settings', 'engine', 'services', 'containers', 'delivery', 'ops', 'logs', 'ai']],
  ['应用与许可', ['clients', 'references', 'products', 'licenses']],
  ['空间与权限', ['members', 'roles', 'grants', 'grant-groups', 'delegation', 'effective', 'audit', 'spaces', 'modules']],
  ['个人', ['security', 'notifications', 'capabilities']],
] as const

export function section(id: string) {
  if (id === 'home') return ''
  return sections.find(([, entries]) => entries.some(v => v === id))?.[0] ?? '其他'
}

function Shortcuts({ items }: { items: Destination[] }) {
  const { navigate } = useNavigation()
  return <div className={s.grid}>
    {items.map(item => <button type="button" className={s.item} key={item.id}
      onClick={() => navigate(item.href)}>
      <span className={s.icon}>{item.icon}</span>
      <span><strong>{item.label}</strong><small>{item.section}</small></span>
      <ArrowRightOutlined aria-hidden="true" />
    </button>)}
  </div>
}

export default function Home(props: Context) {
  const { links, recent, navigate } = useNavigation()
  const visible = new Map(links.filter(v => v.id !== 'home').map(v => [v.id, v]))
  const picks = (ids: string[]) => ids.flatMap(id => visible.get(id) ?? [])
  const shortcuts = picks([...new Set(['tasks', 'calendar', 'catalog', 'projects', 'telemetry', 'nodes', 'actions', 'batches',
    'devices', 'scenes', 'members', 'audit', 'modules', 'grants',
    ...[...visible.keys()].filter(id => section(id) !== '个人'), 'capabilities', 'security'])]).slice(0, 6)
  const previous = picks(recent)
  const { space, member } = props.account
  return <div className={s.stack}>
    <PageHeader title="工作台" description={space.name + ' · ' + member.displayName + ' · ' + member.handle} />
    {!!previous.length && <section aria-label="最近访问" className={s.recent}>
      <span><ClockCircleOutlined /> 最近访问</span>
      {previous.map(v => <Button key={v.id} size="small" onClick={() => navigate(v.href)}>{v.label}</Button>)}
    </section>}
    <Panel title="常用入口"><Shortcuts items={shortcuts} /></Panel>
    {features.map(({ id, Overview }) => Overview && visible.has(id) &&
      <Suspense key={id} fallback={<LoadState state="loading" />}><Overview {...props} /></Suspense>)}
    <Panel title="当前空间">
      <div className={s.hint}>可访问 {visible.size} 个功能。通过导航里的搜索框查找其他功能，按 Enter 打开第一项。</div>
      <div className={s.tools}>
        <Button onClick={() => navigate('/console/capabilities')}>核对我的权限</Button>
        <Button onClick={() => navigate('/console/security')}>检查登录会话</Button>
      </div>
    </Panel>
  </div>
}
