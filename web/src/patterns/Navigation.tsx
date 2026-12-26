import { createContext, useContext, type ReactNode } from 'react'
import { Button } from 'antd'
import type { Filters, ListMemory } from './visits'
import type { Entry } from '../features/packages/core'

export type Destination = { id: string; label: string; href: string; icon: ReactNode; section?: string; nodeTarget?: string[]; alias?: Entry['alias'] }
export type WorkspaceSelection = {
  project?: string | null
  calendar?: Filters['calendar']
  comparison?: { ids: string[]; keys: Record<string, string>; minutes: number; open: boolean }
}

type Navigation = {
  workspace: WorkspaceSelection
  memory: ListMemory
  links: Destination[]
  recent: string[]
  params: URLSearchParams
  navigate: (href: string, replace?: boolean) => void
  replaceQuery: (edit: (params: URLSearchParams) => void) => void
  node: string
  selectNode: (id: string) => void
  hasReturn: boolean
  localReturn: (visible: boolean) => void
}

export const NavigationContext = createContext<Navigation | null>(null)

export function useNavigation() {
  const nav = useContext(NavigationContext)
  if (!nav) throw new Error('Missing console navigation')
  return nav
}

// Carry only an object identifier. Each receiving page must resolve it in its
// own authorized list before rendering data or accepting any input.
export function nodeHref(href: string, node: string) {
  return node ? href + '?' + new URLSearchParams({ node }) : href
}

export function NodeLink({ to, node, label }: { to: string; node: string; label?: string }) {
  const { links } = useNavigation()
  const page = links.find(v => v.id === to && v.nodeTarget)
  return page ? <PageLink to={to} params={{ node }} label={label} /> : null
}

export function PageLink({ to, params, label, onVisit, via }: {
  to: string; params?: Record<string, string>; label?: string; onVisit?: () => void; via?: string
}) {
  const { links, navigate } = useNavigation()
  const page = links.find(v => v.id === to)
  if (!page) return null
  const path = via && page.alias?.module === via ? page.alias.href : page.href
  const href = path + (params ? '?' + new URLSearchParams(params) : '')
  return <Button href={href} onClick={e => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    onVisit?.()
    navigate(href)
  }}>{label ?? page.label}</Button>
}
