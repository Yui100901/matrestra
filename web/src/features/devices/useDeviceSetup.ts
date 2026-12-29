import { useState } from 'react'
import { useNavigation } from '../../patterns/Navigation'

// A diagnostic can open the same read-only starting view as its button.
// Never accept a target, credential, action or redirect from the URL.
export function useDeviceSetup(kind: 'listener' | 'mqtt' | 'gateway') {
  const { links, params, replaceQuery } = useNavigation()
  const linked = params.size === 1 && params.get('setup') === kind &&
    links.some(page => page.id === 'devices' && page.href === location.pathname)
  const [open, display] = useState(false)
  function toggle(value: boolean) {
    display(value)
    if (!value && linked) replaceQuery(query => query.delete('setup'))
  }
  return [open || linked, toggle] as const
}
