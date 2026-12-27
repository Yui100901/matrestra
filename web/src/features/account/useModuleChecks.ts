import { useCallback, useEffect, useRef, useState } from 'react'
import { type Client, Failure } from '../../api/client'
import type { ModuleCheck, ModuleStatus } from '../../api/generated'

type Comparison = { module: string; code: string; changed: boolean }
type Snapshot = {
  client: Client
  access: number
  list?: ModuleStatus[]
  time?: number
  compared?: Comparison
  stale?: boolean
  failed?: boolean
  denied?: boolean
}
export type CheckRead = {
  time: number
  pending?: string
  compared?: Comparison
  stale?: boolean
  recheck: (id: string, check: ModuleCheck) => void
}

// The endpoint returns a complete inventory. Share one ordered stream between
// the initial load and every row, but never retain it across access checks.
export function useModuleChecks(client: Client, access: number) {
  const [result, setResult] = useState<Snapshot>()
  const [pending, setPending] = useState<string>()
  const running = useRef<AbortController | undefined>(undefined)
  const visible = result?.client === client && result.access === access ? result : undefined
  const read = useCallback(async (module?: string, check?: ModuleCheck) => {
    running.current?.abort()
    const request = new AbortController()
    running.current = request
    const current = () => !request.signal.aborted && !client.signal.aborted
    setPending(check?.code)
    try {
      const list = await client.call('modules', undefined, undefined, request.signal)
      if (!current()) return
      const item = list.find(m => m.id === module)
      const next = item?.checks?.find(c => c.code === check?.code)
      const compared = module && check && next ? { module, code: check.code,
        changed: check.ready !== next.ready || (check.count ?? null) !== (next.count ?? null) } : undefined
      setResult({ client, access, list, time: Date.now(), compared })
    } catch (err) {
      if (!current()) return
      const temporary = !(err instanceof Failure) || err.status >= 500 || err.status === 408 || err.status === 429
      setResult(old => temporary && check && old?.client === client && old.access === access && old.list ?
        { ...old, compared: undefined, stale: true } :
        { client, access, failed: true, denied: err instanceof Failure && err.status === 403 })
    } finally {
      if (current()) setPending(undefined)
    }
  }, [client, access])
  useEffect(() => {
    void read()
    return () => running.current?.abort()
  }, [read])
  const checks: CheckRead = { time: visible?.time ?? 0, pending, compared: visible?.compared, stale: visible?.stale, recheck: read }
  function leaveCheck() {
    if (!pending) return
    running.current?.abort()
    setPending(undefined)
  }
  return { list: visible?.list, failed: visible?.failed, denied: visible?.denied, checks, leaveCheck }
}
