import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Button, Drawer, Input } from 'antd'
import { DownOutlined, ExpandAltOutlined, MenuOutlined, SearchOutlined, ShrinkOutlined } from '@ant-design/icons'
import mark from '../design/mark.svg'
import { matchesSearch } from './search'
import s from './Shell.module.css'

type Link = {
  id: string; label: string; icon: ReactNode; href: string; section?: string
  keywords?: string[]; searchOnly?: boolean; searchSection?: string; pinned?: boolean; currentTab?: boolean
  domain?: { label: string; pages: Link[]; current: boolean }
}
type Props = {
  context: ReactNode
  active: string
  links: Link[]
  children: ReactNode
  actions?: ReactNode
  footer?: ReactNode
  extraSearch?: (term: string, go: (href: string) => void) => ReactNode
  navigate?: (href: string) => void
}

function MenuLink({ link, active, go, root }: {
  link: Link; active: string; go?: (href: string) => void; root?: boolean
}) {
  const domain = root ? link.domain : undefined
  // Only explicit page links carry an object across tools. A domain starts
  // from its first accessible list, including when opened in a new tab.
  const href = domain ? link.href.split('?')[0]! : link.href
  const label = domain?.label ?? link.label
  const current = domain ? domain.current : link.currentTab ?? active === link.id
  return <a aria-label={label} href={href} aria-current={current ? 'page' : undefined} onClick={event => {
    if (!go || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    go(href)
  }}>{link.icon}{label}</a>
}

export function Brand() {
  return <div className={s.brand}>
    <img width="32" height="32" src={mark} alt="" />
    Matrestra
  </div>
}

export function Shell({ context, active, links, actions, children, footer, navigate, extraSearch }: Props) {
  const [open, setOpen] = useState(false)
  const [query, search] = useState('')
  const [collapsed, fold] = useState<string[]>([])
  const domain = links.find(link => link.domain?.current)?.domain
  const currentSection = links.find(link => link.domain?.current || link.id === active)?.section
  const rail = useRef<HTMLElement>(null)
  const focusAfterClose = useRef<HTMLElement | null>(null)
  useEffect(() => {
    const sidebar = rail.current
    if (!open || !sidebar) return
    // Follow the CSS breakpoint. Both copies render the same filtered controls.
    const desktop = matchMedia('(min-width: 1001px)')
    let closing = false
    function handoff() {
      if (closing || !sidebar?.clientWidth) return
      closing = true
      const active = document.activeElement
      const menu = active?.closest('nav')
      const controls = 'input, button[aria-expanded], a[href]'
      const index = active && menu ? [...menu.querySelectorAll(controls)].indexOf(active) : -1
      const targets = sidebar.querySelectorAll<HTMLElement>(`nav :is(${controls})`)
      focusAfterClose.current = targets[index] ?? targets[0] ?? null
      setOpen(false)
    }
    const observer = new ResizeObserver(handoff)
    observer.observe(sidebar)
    desktop.addEventListener('change', handoff)
    handoff()
    return () => {
      observer.disconnect()
      desktop.removeEventListener('change', handoff)
    }
  }, [open])

  const term = query.trim().toLowerCase()
  // Follow a deep link in the rail without moving the page or taking focus
  // from an editor. A manual collapse remains in effect until navigation.
  useEffect(() => {
    if (currentSection) fold(list => list.includes(currentSection) ? list.filter(v => v !== currentSection) : list)
  }, [active, currentSection])
  useEffect(() => {
    if (term || !currentSection) return
    function reveal() {
      const entry = rail.current?.querySelector<HTMLElement>('a[aria-current="page"]')
      if (!entry?.offsetWidth) return
      const pane = entry.closest<HTMLElement>(matchMedia('(max-height: 460px)').matches ? '.' + s.entries : '.' + s.groups)
      if (!pane) return
      const box = entry.getBoundingClientRect()
      const bounds = pane.getBoundingClientRect()
      if (box.top < bounds.top) pane.scrollTop += box.top - bounds.top - 32
      else if (box.bottom > bounds.bottom) pane.scrollTop += box.bottom - bounds.bottom + 12
    }
    const frame = requestAnimationFrame(reveal)
    window.addEventListener('resize', reveal)
    return () => { cancelAnimationFrame(frame); window.removeEventListener('resize', reveal) }
  }, [term, active, currentSection])
  // Exact page names and IDs take precedence over keywords and group names.
  const exact = term && links.find(link => link.label.toLowerCase() === term || link.id === term)
  const fixed = term ? [] : links.filter(link => link.pinned && !link.searchOnly)
  const grouped = new Map<string, Link[]>()
  for (const link of links) {
    if (!term && (link.searchOnly || link.pinned)) continue
    const section = link.section ?? ''
    if (!matchesSearch(term, link.searchSection ?? section, link.id, link.label, ...(link.keywords ?? []))) continue
    const group = grouped.get(section)
    if (!group) grouped.set(section, [link])
    else if (link === exact) group.unshift(link)
    else group.push(link)
  }
  // Keep the supplied order after the exact match and ungrouped links.
  const rank = (section: string) => exact && exact.section === section ? -2 : !section ? -1 : 0
  const groups = Array.from(grouped).sort(([a], [b]) => rank(a) - rank(b))
  const sections = groups.map(([name]) => name).filter(Boolean)
  const expanding = sections.some(name => collapsed.includes(name))
  const label = expanding ? '展开所有分组' : '收起所有分组'
  function go(href: string) {
    if (!navigate) return
    const section = links.find(item => item.href === href)?.section
    if (term && section) fold(list => list.filter(name => name !== section))
    // A late drawer animation must not focus the opener over a new
    // page, a discard dialog or a list being restored by Back.
    focusAfterClose.current = null
    setOpen(false)
    search('')
    navigate(href)
  }
  const row = (link: Link) => <MenuLink key={link.id} link={link} root={!term} active={active} go={navigate ? go : undefined} />
  const nav = <nav aria-label="功能导航" className={s.nav}>
    {navigate && links.length > 1 && <div className={s.search}>
      <Input prefix={<SearchOutlined />} aria-label="查找菜单" placeholder={extraSearch ? '菜单或节点' : '查找菜单'} value={query} allowClear
        onChange={e => search(e.target.value)} onPressEnter={e => {
          const first = groups[0]?.[1][0]
          if (first && term && !e.nativeEvent.isComposing) go(first.href)
        }} onKeyDown={e => {
          if (e.key === 'Escape' && query) { e.stopPropagation(); search('') }
        }} />
      {!term && sections.length > 1 && <Button type="text" aria-label={label} title={label}
        icon={expanding ? <ExpandAltOutlined /> : <ShrinkOutlined />}
        onClick={() => fold(expanding ? [] : sections)} />}
    </div>}
    <div className={s.entries}>
      {fixed.length > 0 && <div className={s.pinned}>{fixed.map(row)}</div>}
      <div className={s.groups}>
        {!fixed.length && !groups.length && <span role="status">没有匹配的功能</span>}
        {groups.map(([section, entries]) => {
          const expanded = !!term || !collapsed.includes(section)
          return <div key={section} className={s.section}>
            {section && <button className={s.toggle} type="button" aria-expanded={expanded} disabled={!!term}
              onClick={() => fold(list => expanded ? [...list, section] : list.filter(v => v !== section))}>
              {section}<DownOutlined aria-hidden="true" />
            </button>}
            {expanded && entries.map(row)}
          </div>
        })}
        {term && extraSearch?.(term, go)}
      </div>
    </div>
  </nav>

  return <div className={s.layout}>
    <a className={s.skip} href="#workspace">跳到工作区</a>
    <aside ref={rail} className={s.rail}><Brand />{nav}{footer && <div className={s.footer}>{footer}</div>}</aside>
    <Drawer title={<Brand />} open={open} onClose={() => setOpen(false)} placement="left"
      focusable={{ focusTriggerAfterClose: false }}
      afterOpenChange={shown => {
        if (shown) return
        focusAfterClose.current?.focus()
        focusAfterClose.current = null
      }}
      styles={{ body: { display: 'flex', flexDirection: 'column', overflow: 'hidden', paddingBlock: 8 } }}
      size={268} destroyOnHidden>
      {nav}
    </Drawer>
    <div className={s.right}>
      <header className={s.bar}>
        <div className={s.mobile}>
          <Button aria-label="打开导航" type="text" icon={<MenuOutlined />} onClick={event => {
            focusAfterClose.current = event.currentTarget
            setOpen(true)
          }} />
        </div>
        <div className={s.context}>{context}</div>
        {actions && <div className={s.actions}>{actions}</div>}
      </header>
      <main id="workspace" tabIndex={-1} className={s.body}>
        {domain && domain.pages.length > 1 && <nav aria-label={domain.label + '页内导航'} className={s.pages}>
          {domain.pages.map(link => <MenuLink key={link.href} link={link} active={active} go={navigate} />)}
        </nav>}
        {children}
      </main>
    </div>
  </div>
}
