import { useCallback, useLayoutEffect, useRef } from 'react'
import { App } from 'antd'

type Decision = { proceed: () => void; park: boolean }

// A guarded action must be resumable. The browser has already changed its
// address on popstate, so the caller also needs to know if it was deferred.
export function requestLeave(proceed: () => void, park = true) {
  const event = new CustomEvent<Decision>('matrestra-leave', { cancelable: true, detail: { proceed, park } })
  if (!window.dispatchEvent(event)) return false
  proceed()
  return true
}

export function useDraft(dirty: boolean, prompt?: (proceed: () => void) => void) {
  const { modal } = App.useApp()
  const active = useRef<{ destroy: () => void; accepted: boolean } | undefined>(undefined)
  useLayoutEffect(() => () => {
    const dialog = active.current
    active.current = undefined
    dialog?.destroy()
  }, [])
  const discard = useCallback((proceed: () => void, content = '离开后将丢失未保存的修改。', action = '放弃并离开') => {
    if (active.current) return
    const trigger = document.activeElement
    const pending = { accepted: false, destroy: () => dialog.destroy() }
    const dialog = modal.confirm({
      title: '离开前处理未保存的修改', content, centered: true,
      okText: action, cancelText: '继续编辑', okButtonProps: { danger: true },
      mask: { closable: false }, focusable: { autoFocusButton: 'cancel', focusTriggerAfterClose: false },
      onOk: () => { pending.accepted = true },
      afterClose: () => {
        if (active.current !== pending) return
        if (pending.accepted) {
          // Ant may finish closing in a React effect. Resume outside that
          // commit so navigation can synchronously install the next visit.
          queueMicrotask(() => {
            if (active.current !== pending) return
            active.current = undefined
            proceed()
          })
          return
        }
        active.current = undefined
        const target = trigger instanceof HTMLElement && trigger.isConnected && trigger !== document.body ?
          trigger : document.getElementById('workspace')
        target?.focus({ preventScroll: true })
      },
    })
    active.current = pending
  }, [modal])

  useLayoutEffect(() => {
    if (!dirty) return
    const before = (event: BeforeUnloadEvent) => {
      // The user already discarded this draft. The exit animation may
      // still be running when the browser starts the next navigation.
      if (active.current?.accepted) return
      event.preventDefault()
      event.returnValue = true
    }
    const leave = (event: Event) => {
      // Multiple editors (e.g. a form with a preview) share one decision.
      if (event.defaultPrevented || !(event instanceof CustomEvent)) return
      event.preventDefault()
      if (typeof event.detail?.proceed !== 'function') return
      const { proceed, park } = event.detail as Decision
      if (prompt && park) prompt(proceed)
      else discard(proceed)
    }
    window.addEventListener('beforeunload', before)
    window.addEventListener('matrestra-leave', leave)
    return () => {
      window.removeEventListener('beforeunload', before)
      window.removeEventListener('matrestra-leave', leave)
    }
  }, [dirty, prompt, discard])
  return discard
}
