import { useCallback, useLayoutEffect, useState } from 'react'

// Store only list controls in this mounted workspace. Browser history gets
// a random key, never the user's search text, API responses or form values.
export type Filters = {
  keyword: string
  filter?: string
  kind?: string
  includeRetired?: boolean
  offset?: number
  suggest?: boolean
  catalogExpanded?: boolean
  catalogView?: { id: string; revision: number; access: number }
  conditions?: { field: string; value: string }[]
  cursors?: { before: number; id: string }[]
  audit?: { field: string; category: string; start: string; end: string; outcome: string; pages: string[]; expanded: boolean }
  calendar?: { day: string; zone: string; inactive: boolean; conflicts: boolean; page: number }
}
export type ListMemory = { filters?: Filters; lastBatch?: string; y?: number; row?: string }
type Visit = { id: string; path: string; from?: string; memory: ListMemory }

function visit(href: string, from?: string): Visit {
  return { id: crypto.getRandomValues(new Uint32Array(4)).join('-'), path: href.split('?')[0]!, from, memory: {} }
}

export function useVisits(mayLeave: (proceed?: () => void) => boolean) {
  const [historyMap] = useState(() => new Map<string, Visit>())
  const [current, set] = useState(() => {
    const route = location.pathname + location.search
    return { route, entry: visit(route) }
  })
  const { route, entry } = current
  const previous = entry.from ? historyMap.get(entry.from) : undefined
  // Update the current visit in place. A subsequent cancelled Back must
  // restore the address now on screen, including any resolved target.
  const replaceQuery = useCallback((edit: (params: URLSearchParams) => void) => {
    const url = new URL(location.href)
    edit(url.searchParams)
    if (url.href === location.href) return
    history.replaceState(history.state, '', url)
    set(current => ({ ...current, route: url.pathname + url.search }))
  }, [])
  useLayoutEffect(() => {
    const mode = history.scrollRestoration
    history.scrollRestoration = 'manual'
    history.replaceState({ visit: entry.id }, '')
    historyMap.set(entry.id, entry)
    if (historyMap.size > 60) historyMap.delete(historyMap.keys().next().value!)
    function back(e: PopStateEvent) {
      if (!mayLeave()) {
        history.pushState({ visit: entry.id }, '', route)
        return
      }
      capture(entry.memory)
      const href = location.pathname + location.search
      const found = historyMap.get(e.state?.visit)
      set({ route: href, entry: found ?? visit(href) })
      window.scrollTo(0, 0)
    }
    window.addEventListener('popstate', back)
    return () => {
      window.removeEventListener('popstate', back)
      history.scrollRestoration = mode
    }
  }, [historyMap, entry, route, mayLeave])

  function navigate(href: string, replace = false) {
    if (href === route || !mayLeave(() => go(href, replace))) return
    go(href, replace)
  }
  // A top-level menu selection starts a new context. Browser Back still
  // restores the previous visit and its own source, filters and focus.
  function openSection(href: string) {
    if (href === route) {
      if (entry.from) set({ route, entry: { ...entry, from: undefined } })
      return
    }
    if (mayLeave(() => go(href, false, true))) go(href, false, true)
  }
  function go(href: string, replace: boolean, primary = false) {
    if (replace) {
      history.replaceState({ visit: entry.id }, '', href)
      set({ route: href, entry: { ...entry, path: href.split('?')[0]! } })
      return
    }
    capture(entry.memory)
    const next = visit(href, primary ? undefined : entry.id)
    history.pushState({ visit: next.id }, '', href)
    set({ route: href, entry: next })
    window.scrollTo(0, 0)
  }
  return { route, entry, navigate, openSection, replaceQuery, returnPath: previous?.path }
}

function capture(memory: ListMemory) {
  if (!memory.filters) return
  memory.y = window.scrollY
  memory.row = document.activeElement?.closest<HTMLElement>('[data-list-row]')?.dataset.listRow
}

export function useListPosition(memory: ListMemory, ready: boolean, filters?: Filters) {
  useLayoutEffect(() => {
    memory.filters = filters
  }, [memory, filters])
  useLayoutEffect(() => {
    if (memory.y == null) return
    function stop() {
      memory.y = undefined
      memory.row = undefined
    }
    // Filters are usable while the authorized list is still loading. A new
    // interaction always takes precedence over the previous visit's focus.
    if (!ready) {
      const events = ['focusin', 'pointerdown', 'keydown', 'wheel']
      for (const event of events) window.addEventListener(event, stop, { capture: true, passive: true })
      return () => { for (const event of events) window.removeEventListener(event, stop, true) }
    }
    // Restore in the same layout pass that mounts the rows, never in a later
    // frame that could interrupt an already open menu.
    window.scrollTo(0, memory.y)
    const row = memory.row && Array.from(document.querySelectorAll<HTMLElement>('[data-list-row]'))
      .find(v => v.dataset.listRow === memory.row)
    stop()
    if (row) {
      row.tabIndex = -1
      row.focus({ preventScroll: true })
      row.scrollIntoView({ block: 'nearest' })
    }
  }, [memory, ready])
}
