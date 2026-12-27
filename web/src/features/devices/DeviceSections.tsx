import type { Capabilities, DeviceOverviewItem } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'
import css from './DeviceOverview.module.css'

type Target = { item: DeviceOverviewItem } | { node: string; name: string; caps: Capabilities }
type Section = 'device-overview' | 'devices' | 'telemetry' | 'actions' | 'feed'

export default function DeviceSections(props: Target & { active: Section }) {
  const { links, navigate, returnPath } = useNavigation()
  const item = 'item' in props ? props.item : undefined
  const node = 'node' in props ? props.node : props.item.nodeId
  const name = 'name' in props ? props.name : props.item.name
  const rights = new Set('caps' in props ? props.caps.objects.filter(o => o.id === node).flatMap(o => o.actions) : [])
  const read = item ? !!item.freshness || item.events : rights.has('telemetry.read') || rights.has('telemetry.events')
  const identify = item ? !!item.state : rights.has('identity.read')
  const actions = item ? item.canReadActions : rights.has('actions.read')
  const alarms = item ? item.canReadAlarms : read && rights.has('events.read')
  const sections = [
    { id: 'device-overview', label: '设备概况', show: read || identify },
    { id: 'devices', label: '接入资料', show: identify },
    { id: 'telemetry', label: props.active === 'actions' ? '查看此设备的状态' : '观测与历史', show: read },
    { id: 'inbox', label: '查看此设备的状态', show: !read && props.active === 'actions' && rights.has('notices.read') },
    { id: 'nodes', label: '节点详情', show: props.active === 'actions' && rights.has('nodes.read') },
    { id: 'actions', label: '动作与回执', show: actions },
    { id: 'feed', label: '告警与订阅', show: alarms },
  ].filter(v => v.show)
  if (!node || !name || !sections.length) return null
  // Switching sections of the same device keeps the original list visit.
  // A direct link or an external source still receives its own Back entry.
  const replace = returnPath === '/console/device-overview'
  return <section aria-label="当前设备" className={item ? s.note : undefined}>
    {item && <div><strong>{name}</strong> <span className={s.code}>{node}</span></div>}
    <nav className={css.sections} aria-label="设备详情导航">
      {sections.map(v => {
        const to = v.id === 'feed' || v.id === 'inbox' ? 'telemetry' : v.id
        const page = links.find(p => p.id === to)
        if (!page) return null
        const query = new URLSearchParams({ node })
        if (v.id === 'feed' || v.id === 'inbox') query.set('panel', v.id)
        if (v.id === 'telemetry') query.set('panel', rights.has('telemetry.read') || item?.freshness ? 'actual' : 'raw')
        const href = page.href + '?' + query
        return v.id === props.active ? <span key={v.id} aria-current="page">{v.label}</span> :
          <a href={href} key={v.id} onClick={e => {
            if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return
            e.preventDefault()
            navigate(href, replace && v.id !== 'nodes')
          }}>{v.label}</a>
      })}
      {item && <PageLink to="effective" params={{ target: node, module: identify ? 'identity' : 'telemetry' }} label="核对设备角色" />}
    </nav>
  </section>
}
