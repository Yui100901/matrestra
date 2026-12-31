import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { projectRoute } from './projectRoute'
import { requestLeave } from './useDraft'

// Store only list controls in this mounted workspace. Browser history gets
// a random key, never the user's search text, API responses or form values.
export type Filters = {
  keyword: string
  serviceHistory?: { from: string; to: string; events: boolean; history: boolean }
  filter?: string
  order?: string
  kind?: string
  includeRetired?: boolean
  offset?: number
  recordSize?: number
  suggest?: boolean
  devices?: { group: string; connection: string; expanded: boolean }
  serverSelection?: string[]
  nodeSelection?: { id: string; revision: number }[]
  clientCursors?: string[]
  catalogExpanded?: boolean
  catalogView?: { id: string; revision: number; access: number }
  licenseList?: { productId: string; overview?: boolean; archived: boolean; state: string; offset: number }
  conditions?: { field: string; value: string }[]
  reviews?: { source: string; cursors: { before: number; id: string }[] }
  cursors?: { before: number; id: string }[]
  inbox?: { before: number; unread: boolean; feedBefore: number; alertsOnly: boolean }
  audit?: { field: string; subject: string; target: string; category: string; start: string; end: string; outcome: string; pages: string[]; expanded: boolean; limit: number }
  grants?: { member: string; role: string; group: string; module: string; target: string }
  effective?: { member: string; module: string; target: string }
  delegation?: { member: string; permission: string; source: string; status: string }
  calendar?: { day: string; zone: string; inactive: boolean; conflicts: boolean; page: number }
}
export type ListMemory = {
  filters?: Filters
  lastBatch?: string
  y?: number
  row?: string
  home?: { key: string; top: number }
}
type Visit = { id: string; position: number; path: string; projectList?: boolean; from?: string; memory: ListMemory; searchY?: number }

function visit(href: string, position: number, from?: string): Visit {
  const [path, query] = href.split('?')
  const projectList = path === '/console/projects' && !new URLSearchParams(query).has('project')
  return { position, id: crypto.getRandomValues(new Uint32Array(4)).join('-'), path: path!, projectList, from, memory: {} }
}

export function useVisits() {
  const replay = useRef<{ id?: string; href: string } | undefined>(undefined)
  const [historyMap] = useState(() => new Map<string, Visit>())
  const [current, set] = useState(() => {
    const route = projectRoute(location.pathname + location.search)
    return { route, entry: visit(route, 0) }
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
    const current = location.pathname + location.search
    history.replaceState({ visit: entry.id }, '', projectRoute(current) + location.hash)
    historyMap.set(entry.id, entry)
    if (historyMap.size > 60) historyMap.delete(historyMap.keys().next().value!)
    function back(e: PopStateEvent) {
      const id = e.state?.visit
      if (id === entry.id) return // Restoring the current visit while the dialog is open.
      const href = projectRoute(location.pathname + location.search)
      const found = historyMap.get(id)
      const delta = found ? found.position - entry.position : -1
      function enter() {
        capture(entry.memory)
        // Reset before commit so the destination can restore its own row.
        window.scrollTo(0, 0)
        flushSync(() => set({ route: href, entry: found ?? visit(href, entry.position + delta) }))
      }
      const approved = replay.current
      replay.current = undefined
      if (approved && approved.id === id && approved.href === href) { enter(); return }

      // popstate fires *after* traversal. Undo it while the user decides,
      // then replay just that traversal on approval. Do not push a duplicate
      // entry or discard the Forward chain for known visits.
      let deferred = false
      if (requestLeave(() => {
        if (!deferred) { enter(); return }
        replay.current = { id, href }
        history.go(delta)
      })) return
      deferred = true
      if (found) history.go(-delta)
      else history.pushState({ visit: entry.id }, '', route)
    }
    window.addEventListener('popstate', back)
    return () => {
      window.removeEventListener('popstate', back)
      history.scrollRestoration = mode
    }
  }, [historyMap, entry, route])

  // Lists already restore their own filters and focus. A long detail page
  // needs its previous height to come back after lazy code and data load.
  useLayoutEffect(() => {
    const y = entry.searchY
    if (!y) return
    delete entry.searchY
    const observer = new ResizeObserver(restore)
    const events = ['pointerdown', 'wheel', 'keydown', 'touchstart']
    const timeout = window.setTimeout(stop, 5000)
    function stop() {
      window.clearTimeout(timeout)
      observer.disconnect()
      for (const event of events) window.removeEventListener(event, stop, true)
    }
    function restore() {
      window.scrollTo(0, y!)
      if (window.scrollY >= y! - 1) stop()
    }
    for (const event of events) window.addEventListener(event, stop, { capture: true, passive: true })
    observer.observe(document.body)
    restore()
    return stop
  }, [entry])
  function openSearchResult(href: string, originY: number) {
    if (href === route) return
    requestLeave(() => go(href, false, false, originY))
  }
  function navigate(href: string, replace = false) {
    if (href !== route) requestLeave(() => go(href, replace))
  }
  // A top-level menu selection starts a new context. Browser Back still
  // restores the previous visit and its own source, filters and focus.
  function openSection(href: string) {
    if (href === route) {
      if (entry.from) set({ route, entry: { ...entry, from: undefined } })
      return
    }
    requestLeave(() => go(href, false, true))
  }
  function go(href: string, replace: boolean, primary = false, searchY?: number) {
    href = projectRoute(href)
    if (replace) {
      history.replaceState({ visit: entry.id }, '', href)
      set({ route: href, entry: { ...entry, path: href.split('?')[0]! } })
      return
    }
    if (searchY !== undefined && !entry.memory.filters) entry.searchY = searchY
    capture(entry.memory, searchY)
    const next = visit(href, entry.position + 1, primary ? undefined : entry.id)
    history.pushState({ visit: next.id }, '', href)
    window.scrollTo(0, 0)
    // Install the new visit's popstate listener before the browser can go
    // Back. The previous listener would mistake it for a cancelled traversal.
    flushSync(() => set({ route: href, entry: next }))
  }
  return { route, entry, navigate, openSection, openSearchResult, replaceQuery, returnPath: previous?.path, returnFromProjectList: previous?.projectList }
}

function capture(memory: ListMemory, y = window.scrollY) {
  if (!memory.filters) return
  memory.y = y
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
      // Keep inputs and links in the natural tab order after returning.
      if (row.tabIndex < 0) row.tabIndex = -1
      row.focus({ preventScroll: true })
      row.scrollIntoView({ block: 'nearest' })
    }
  }, [memory, ready])
}
