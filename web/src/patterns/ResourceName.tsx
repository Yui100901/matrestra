import { useNavigation } from './Navigation'
import css from './ResourceName.module.css'

// Keep link semantics (including copy and open in a new tab). Ordinary
// clicks also retain this visit's list filters and focus in the workspace.
export default function ResourceName({ to, params, name }: {
  to: string; params: Record<string, string>; name: string
}) {
  const { links, navigate } = useNavigation()
  const page = links.find(v => v.id === to)
  if (!page) return <strong>{name}</strong>
  const href = page.href + '?' + new URLSearchParams(params)
  return <a className={css.name} href={href} onClick={e => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    navigate(href)
  }}>{name}</a>
}
