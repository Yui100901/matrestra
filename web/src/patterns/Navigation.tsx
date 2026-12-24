import { createContext, useContext } from 'react'
import { Button } from 'antd'

type Destination = { id: string; label: string; href: string; nodeTarget?: boolean }
type Navigation = {
  links: Destination[]
  navigate: (href: string) => void
  node: string
  selectNode: (id: string) => void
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
  const { links, navigate } = useNavigation()
  const page = links.find(v => v.id === to && v.nodeTarget)
  if (!page) return null
  const href = nodeHref(page.href, node)
  return <Button href={href} onClick={e => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    navigate(href)
  }}>{label ?? page.label}</Button>
}
