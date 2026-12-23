import { useEffect } from 'react'
import { Failure, reason, type Client } from '../../api/client'
import type { LicenseDetail } from '../../api/generated'

// Use server time to schedule a fresh read. Never grant a seat or make a
// license active locally. Stop polling while a revision is being edited.
export function useSeats(client: Client, data: LicenseDetail | undefined,
  display: (next?: LicenseDetail) => void, fail: (message: string) => void) {
  useEffect(() => {
    if (!data) return
    const { id, productId, expiresAt } = data.license
    const { asOf } = data
    let wait = 10000
    function deadline(ms: number) {
      if (ms > asOf) wait = Math.min(wait, ms - asOf + 50)
    }
    deadline(expiresAt)
    for (const b of data.bindings) {
      deadline(b.seatUntil)
      deadline(b.graceUntil)
    }
    let live = true
    let pending = false
    let timer = window.setTimeout(refresh, Math.max(wait, 300))
    function refresh() {
      if (document.hidden || pending || !live) return
      window.clearTimeout(timer)
      pending = true
      void client.call('licenseDetail', { id, productId }).then(next => {
        if (!live) return
        fail('')
        display(next)
      }).catch(err => {
        if (!live || client.signal.aborted) return
        pending = false
        if (err instanceof Failure && err.status < 500) {
          display(undefined)
          fail(reason(err))
        } else {
          fail('席位状态更新失败，当前显示上次核对结果。' + reason(err))
          timer = window.setTimeout(refresh, 10000)
        }
      })
    }
    document.addEventListener('visibilitychange', refresh)
    return () => {
      live = false
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [client, data, display, fail])
}
