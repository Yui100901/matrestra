import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Button, Drawer, Input } from 'antd'
import { DownOutlined, MenuOutlined, SearchOutlined } from '@ant-design/icons'
import mark from '../design/mark.svg'
import { matchesSearch } from './search'
import s from './Shell.module.css'

type Link = {
  id: string; label: string; icon: ReactNode; href: string; section?: string
  keywords?: string[]; searchOnly?: boolean; searchSection?: string; pinned?: boolean; related?: Link[]
}
type Props = {
  context: ReactNode
  active: string
  links: Link[]
  order?: string[]
  children: ReactNode
  actions?: ReactNode
  footer?: ReactNode
  extraSearch?: (term: string, go: (href: string) => void) => ReactNode
  navigate?: (href: string) => void
}

function MenuRow({ link, active, go, expanded, toggle }: {
  link: Link; active: string; go?: (href: string) => void; expanded: boolean; toggle: () => void
}) {
  const controls = useId()
  const button = useRef<HTMLButtonElement>(null)
  const anchor = ({ id, href, icon, label }: Link) =>
    <a key={id} aria-label={label} href={href} aria-current={active === id ? 'page' : undefined} onClick={event => {
      if (!go || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
      event.preventDefault()
      go(href)
    }}>{icon}{label}</a>
  if (!link.related) return anchor(link)
  return <div onKeyDown={e => {
    if (expanded && e.key === 'Escape') {
      e.stopPropagation()
      toggle()
      button.current?.focus()
    }
  }}>
    <div className={s.row}>
      {anchor(link)}
      <button ref={button} className={s.more} type="button" aria-label={link.label + '的相关入口'}
        title={link.related.map(v => v.label).join('、')} aria-expanded={expanded}
        aria-controls={expanded ? controls : undefined} onClick={toggle}>
        <DownOutlined aria-hidden="true" />
      </button>
    </div>
    {expanded && <div className={s.related} id={controls}>{link.related.map(anchor)}</div>}
  </div>
}

export function Brand() {
  return <div className={s.brand}>
    <img width="32" height="32" src={mark} alt="" />
    Matrestra
  </div>
}

export function Shell({ context, active, links, actions, children, footer, navigate, extraSearch, order = [] }: Props) {
  const [open, setOpen] = useState(false)
  const [query, search] = useState('')
  const [collapsed, fold] = useState<string[]>([])
  const [related, reveal] = useState('')
  // A cancelled dirty-page navigation still needs the original link for focus.
  useEffect(() => reveal(''), [active])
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
  const rank = (section: string) => exact && exact.section === section ? -2 : !section ? -1 : order.includes(section) ? order.indexOf(section) : order.length
  const groups = Array.from(grouped).sort(([a], [b]) => rank(a) - rank(b))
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
  const row = (link: Link) => <MenuRow key={link.id} link={term ? { ...link, related: undefined } : link}
    active={active} go={navigate ? go : undefined} expanded={related === link.id}
    toggle={() => reveal(related === link.id ? '' : link.id)} />
  const nav = <nav aria-label="功能导航" className={s.nav}>
    {navigate && links.length > 1 && <div className={s.search}>
      <Input prefix={<SearchOutlined />} aria-label="查找菜单" placeholder={extraSearch ? '查找菜单或节点' : '查找菜单'} value={query} allowClear
        onChange={e => search(e.target.value)} onPressEnter={e => {
          const first = groups[0]?.[1][0]
          if (first && term && !e.nativeEvent.isComposing) go(first.href)
        }} onKeyDown={e => {
          if (e.key === 'Escape' && query) { e.stopPropagation(); search('') }
        }} />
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
      <main id="workspace" tabIndex={-1} className={s.body}>{children}</main>
    </div>
  </div>
}
