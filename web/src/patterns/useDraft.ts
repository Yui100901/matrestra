import { useEffect } from 'react'

export function useDraft(dirty: boolean, prompt?: (proceed: () => void) => void) {
  useEffect(() => {
    if (!dirty) return
    const before = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = true
    }
    const leave = (event: Event) => {
      if (prompt && event instanceof CustomEvent && typeof event.detail === 'function') {
        event.preventDefault()
        prompt(event.detail)
        return
      }
      if (!window.confirm('有未保存的修改，确定放弃并离开吗？')) event.preventDefault()
    }
    window.addEventListener('beforeunload', before)
    window.addEventListener('matrestra-leave', leave)
    return () => {
      window.removeEventListener('beforeunload', before)
      window.removeEventListener('matrestra-leave', leave)
    }
  }, [dirty, prompt])
}
