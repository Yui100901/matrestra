import { useLayoutEffect, useRef, type MouseEvent } from 'react'
import { useNavigation } from '../../patterns/Navigation'

// The recent list can change height on every visit, and metric links only
// mount after their authorized data arrives. Restore relative to the exact
// control instead of a document offset or an index within a list.
const selector = 'button[data-home],a[href^="/console/"]'
const identity = (el: HTMLElement) => el.dataset.home ?? el.getAttribute('href')!

export function useHomeReturn() {
  const { memory } = useNavigation()
  const root = useRef<HTMLDivElement>(null)

  function remember(event: MouseEvent<HTMLDivElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return
    if (!(event.target instanceof Element)) return
    const item = event.target.closest<HTMLElement>(selector)
    if (item) memory.home = { key: identity(item), top: item.getBoundingClientRect().top }
  }

  useLayoutEffect(() => {
    // A quick Back during lazy loading can reveal the same suspended tree.
    // Read this visit's latest click on reveal, even if Home never remounted.
    const previous = memory.home
    const page = root.current
    if (!previous || !page) return
    queueMicrotask(() => {
      if (memory.home === previous) delete memory.home
    })
    const { key, top } = previous
    const controls = () => page.querySelectorAll<HTMLElement>(selector)
    const observer = new MutationObserver(restore)
    const events = new AbortController()
    const timeout = window.setTimeout(stop, 5000)
    function stop() {
      observer.disconnect()
      events.abort()
      window.clearTimeout(timeout)
    }
    function restore() {
      const item = Array.from(controls()).find(el => identity(el) === key)
      if (!item) return
      const disclosure = item.closest('details')
      if (disclosure) disclosure.open = true
      if (document.activeElement !== item) item.focus({ preventScroll: true })
      const rect = item.getBoundingClientRect()
      window.scrollBy(0, rect.top - Math.max(0, Math.min(top, innerHeight - rect.height)))
    }
    // Never take focus back from a user who has already moved on.
    const options = { capture: true, signal: events.signal, passive: true }
    for (const event of ['keydown', 'pointerdown', 'wheel', 'touchstart']) window.addEventListener(event, stop, options)
    window.addEventListener('focusin', e => {
      if (!(e.target instanceof HTMLElement) || !e.target.matches(selector) || identity(e.target) !== key) stop()
    }, options)
    observer.observe(page, { subtree: true, childList: true })
    restore()
    return stop
  }, [memory])
  return { ref: root, onClickCapture: remember }
}
