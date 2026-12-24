import { useState, type ReactNode } from 'react'
import { Button, Drawer, Input } from 'antd'
import { MenuOutlined, SearchOutlined } from '@ant-design/icons'
import mark from '../design/mark.svg'
import { matchesSearch } from './search'
import s from './Shell.module.css'

type Link = { id: string; label: string; icon: ReactNode; href: string; section?: string; keywords?: string[] }
type Props = {
  context: ReactNode
  active: string
  links: Link[]
  children: ReactNode
  actions?: ReactNode
  footer?: ReactNode
  navigate?: (href: string) => void
}

export function Brand() {
  return <div className={s.brand}>
    <img width="32" height="32" src={mark} alt="" />
    Matrestra
  </div>
}

export function Shell({ context, active, links, actions, children, footer, navigate }: Props) {
  const [open, setOpen] = useState(false)
  const [query, search] = useState('')
  const term = query.trim().toLowerCase()
  const grouped = new Map<string, Link[]>()
  for (const link of links) {
    const section = link.section ?? ''
    if (!matchesSearch(term, section, link.id, link.label, ...(link.keywords ?? []))) continue
    const group = grouped.get(section)
    if (group) group.push(link)
    else grouped.set(section, [link])
  }
  function go(href: string) {
    if (!navigate) return
    setOpen(false)
    search('')
    navigate(href)
  }
  const nav = <nav aria-label="功能导航" className={s.nav}>
    {navigate && links.length > 1 && <div className={s.search}>
      <Input prefix={<SearchOutlined />} aria-label="查找菜单" placeholder="查找菜单" value={query} allowClear
        onChange={e => search(e.target.value)} onPressEnter={e => {
          const first = grouped.values().next().value?.[0]
          if (first && term && !e.nativeEvent.isComposing) go(first.href)
        }} onKeyDown={e => {
          if (e.key === 'Escape' && query) { e.stopPropagation(); search('') }
        }} />
    </div>}
    {!grouped.size && <span role="status">没有匹配的功能</span>}
    {Array.from(grouped, ([section, entries]) => <div key={section} className={s.section}>
      {section && <strong>{section}</strong>}
      {entries.map(({ id, href, icon, label }) =>
        <a key={id} aria-label={label} href={href} aria-current={active === id ? 'page' : undefined} onClick={event => {
          if (!navigate || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
          event.preventDefault()
          go(href)
        }}>{icon}{label}</a>)}
    </div>)}
  </nav>

  return <div className={s.layout}>
    <a className={s.skip} href="#workspace">跳到工作区</a>
    <aside className={s.rail}><Brand />{nav}{footer && <div className={s.footer}>{footer}</div>}</aside>
    <Drawer title={<Brand />} open={open} onClose={() => setOpen(false)} placement="left"
      size={260} destroyOnHidden>
      {nav}
    </Drawer>
    <div className={s.right}>
      <header className={s.bar}>
        <div className={s.mobile}>
          <Button aria-label="打开导航" type="text" icon={<MenuOutlined />} onClick={() => setOpen(true)} />
        </div>
        <div className={s.context}>{context}</div>
        {actions && <div className={s.actions}>{actions}</div>}
      </header>
      <main id="workspace" tabIndex={-1} className={s.body}>{children}</main>
    </div>
  </div>
}
