import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { Client, Failure } from '../api/client'
import type { Account, SetupStatus } from '../api/generated'
import { LoadState } from '../ui'
import { recheckParked } from '../patterns/parkedAccess'

const Access = lazy(() => import('./account/Access'))
const Workspace = lazy(() => import('./account/Workspace'))
const Readiness = lazy(() => import('./Readiness'))

type View =
  | { state: 'loading' | 'error' }
  | { state: 'login'; client: Client; setup: SetupStatus }
  | { state: 'active'; client: Client; account: Account; generation: number }

function Session() {
  const [view, setView] = useState<View>({ state: 'loading' })
  const [attempt, setAttempt] = useState({ notice: '' })
  const refresh = useCallback((notice = '') => {
    setView({ state: 'loading' })
    setAttempt({ notice })
  }, [])

  useEffect(() => {
    const start = new Client()
    let session: Client | undefined
    let events: EventSource | undefined
    const check = async () => {
      const setup = await start.call('setup', undefined)
      if (setup.initialized) {
        try {
          const account = await start.call('me', undefined)
          if (start.signal.aborted) return
          const expire = () => { if (!session?.signal.aborted) refresh('会话已失效，请重新登录') }
          session = new Client(account.space.id, expire)
          let generation = 0
          let ticket = 0
          setView({ state: 'active', account, client: session, generation })
          events = new EventSource('/api/v1/me/events')
          events.addEventListener('revoked', expire)
          session.signal.addEventListener('abort', () => events?.close(), { once: true })
          const recheck = (event: Event) => {
            const request = ++ticket
            if (event.type === 'changed') generation++
            if (session?.signal.aborted) return
            // A connection may expire between reading /me and opening SSE.
            // Retry transport failures via EventSource, and recheck identity.
            void session?.call('me', undefined).then(current => {
              if (request !== ticket || !session || session.signal.aborted) return
              if (account.member.id !== current.member.id || account.space.id !== current.space.id) {
                refresh()
                return
              }
              // Update access immediately. An editor still entitled to its page
              // keeps its own draft and compares the freshly observed revision.
              recheckParked(session, current)
              setView({ state: 'active', account: current, client: session, generation })
            }).catch(() => { if (request === ticket && !session?.signal.aborted) refresh() })
          }
          events.addEventListener('changed', recheck)
          events.addEventListener('ready', recheck)
          events.onerror = recheck
          return
        } catch (err) {
          if (!(err instanceof Failure && err.status === 401)) throw err
        }
      }
      if (!start.signal.aborted) setView({ state: 'login', client: start, setup })
    }
    void check().catch(() => { if (!start.signal.aborted) setView({ state: 'error' }) })
    return () => {
      events?.close()
      start.dispose()
      session?.dispose()
    }
  }, [attempt, refresh])

  if (view.state === 'active') return <Workspace generation={view.generation} account={view.account} client={view.client} refresh={refresh} />
  if (view.state === 'login') return <Access client={view.client} setup={view.setup} refresh={refresh} notice={attempt.notice} />
  return <LoadState state={view.state} retry={() => refresh()} />
}

export function Console() {
  return <Suspense fallback={<LoadState state="loading" />}>
    {location.pathname === '/console/status' ? <Readiness /> : <Session />}
  </Suspense>
}
