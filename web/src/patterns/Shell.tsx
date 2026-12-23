import { useState, type ReactNode } from 'react'
import { Button, Drawer } from 'antd'
import { MenuOutlined } from '@ant-design/icons'
import s from './Shell.module.css'

type Link = { id: string; label: string; icon: ReactNode; href: string }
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
    <svg width="32" height="32" viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="9" fill="#075f57" />
      <path d="M6 24V8l10 8 10-8v6L16 22 11 18v6z" fill="#fff" />
      <path d="m16 16 10-8v16h-5v-6l-5 4z" fill="#75e5c6" />
    </svg>
    Matrestra
  </div>
}

export function Shell({ context, active, links, actions, children, footer, navigate }: Props) {
  const [open, setOpen] = useState(false)
  const nav = <nav aria-label="功能导航" className={s.nav}>
    {links.map(({ id, href, icon, label }) =>
      <a key={id} href={href} aria-current={active === id ? 'page' : undefined} onClick={event => {
        if (!navigate || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
        event.preventDefault()
        setOpen(false)
        navigate(href)
      }}>{icon}{label}</a>)}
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
