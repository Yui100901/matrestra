import { useRef, useState } from 'react'
import { reason } from '../api/client'

// Serialize view commands. Sensitive has its own confirmation lifecycle.
export function useAction() {
  const active = useRef(false)
  const [busy, pending] = useState(false)
  const [error, fail] = useState('')
  async function run(work: () => Promise<void>) {
    if (active.current) return
    active.current = true
    pending(true)
    fail('')
    try { await work() } catch (err) { fail(reason(err)) } finally {
      active.current = false
      pending(false)
    }
  }
  return { run, busy, error, clear: () => fail('') }
}
