import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { Modal, Spin } from 'antd'
import { Client, Failure } from '../api/client'
import type { Account, SetupStatus } from '../api/generated'
import { LoadState } from '../ui'
import { recheckParked } from '../patterns/parkedAccess'
import { connectionMessage, PageBoundary, Recovery } from '../patterns/Recovery'

const Access = lazy(() => import('./account/Access'))
const Workspace = lazy(() => import('./account/Workspace'))
const Readiness = lazy(() => import('./Readiness'))

type View =
  | { state: 'loading' }
  | { state: 'error'; message: string }
  | { state: 'login'; client: Client; setup: SetupStatus }
  | { state: 'active'; client: Client; account: Account; generation: number
      accessCheck: number; refreshAccess: () => void; checkingModules?: boolean
      interruption?: { title: string; retry: () => void; busy?: boolean } }

function Session() {
  const [view, setView] = useState<View>({ state: 'loading' })
  const [reconnect, resumed] = useState(0)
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
          let retrying = false
          const refreshAccess = () => recheck('modules')
          setView({ state: 'active', account, client: session, generation, accessCheck: 0, refreshAccess })
          events = new EventSource('/api/v1/me/events')
          events.addEventListener('revoked', expire)
          session.signal.addEventListener('abort', () => events?.close(), { once: true })
          // Keep the mounted page (and any in-memory form) during a transient
          // outage. Access stays blocked until the same identity is verified.
          function pause(err?: unknown) {
            ticket++
            retrying = false
            const interruption = { title: connectionMessage(err), retry: () => recheck('retry') }
            setView(old => old.state === 'active' && old.client === session ? { ...old, checkingModules: false, interruption } : old)
          }
          const recheck = (kind: 'changed' | 'modules' | 'spaces' | 'connection' | 'retry') => {
            if (session?.signal.aborted || (kind === 'retry' && retrying)) return
            if (kind === 'retry') {
              retrying = true
              setView(old => old.state === 'active' && old.client === session && old.interruption
                ? { ...old, interruption: { ...old.interruption, busy: true } } : old)
            }
            const request = ++ticket
            if (kind === 'modules' || kind === 'spaces') {
              // Invalidate an open directory before waiting for /me. A
              // target-space change must not discard unrelated drafts.
              setView(old => old.state === 'active' && old.client === session ? {
                ...old, checkingModules: true, accessCheck: kind === 'spaces' ? request : old.accessCheck,
              } : old)
            }
            // Module changes refresh capability-dependent reads, without
            // remounting every authorized page and discarding its draft.
            if (kind === 'changed') generation++
            // A connection may expire between reading /me and opening SSE.
            // Retry transport failures via EventSource, and recheck identity.
            void session?.call('me', undefined).then(current => {
              if (request !== ticket || !session || session.signal.aborted) return
              if (account.member.id !== current.member.id || account.space.id !== current.space.id || account.viewKey !== current.viewKey) {
                refresh()
                return
              }
              // Update access immediately. An editor still entitled to its page
              // keeps its own draft and compares the freshly observed revision.
              recheckParked(session, current)
              // A simultaneous SSE ready event may supersede a manual retry.
              // Whichever check wins must finish that retry exactly once.
              const restore = retrying
              retrying = false
              if (restore) resumed(n => n + 1)
              const active = { state: 'active' as const, account: current, client: session, generation,
                accessCheck: request, refreshAccess }
              setView(old => old.state === 'active' && old.client === session
                ? { ...active, interruption: restore ? undefined : old.interruption } : old)
            }).catch(err => {
              if (request === ticket && !session?.signal.aborted && !(err instanceof Failure && err.status === 401)) pause(err)
            })
          }
          window.addEventListener('offline', pause, { signal: session.signal })
          events.addEventListener('changed', () => recheck('changed'))
          events.addEventListener('modules', refreshAccess)
          events.addEventListener('spaces', () => recheck('spaces'))
          events.addEventListener('ready', () => recheck('connection'))
          events.onerror = () => recheck('connection')
          return
        } catch (err) {
          if (!(err instanceof Failure && err.status === 401)) throw err
        }
      }
      if (!start.signal.aborted) setView({ state: 'login', client: start, setup })
    }
    void check().catch(err => { if (!start.signal.aborted) setView({ state: 'error', message: connectionMessage(err) }) })
    return () => {
      events?.close()
      start.dispose()
      session?.dispose()
    }
  }, [attempt, refresh])

  if (view.state === 'active') return <>
    <div hidden={!!view.interruption} inert={view.checkingModules}>
      <Workspace generation={view.generation} reconnect={reconnect} interrupted={!!view.interruption} checking={!!view.checkingModules}
        account={view.account} client={view.client} refresh={refresh}
        accessCheck={view.accessCheck} refreshAccess={view.refreshAccess} />
    </div>
    {view.checkingModules && !view.interruption && <Spin fullscreen delay={250} tip="正在核对可用入口" />}
    {view.interruption && <Modal open closable={false} keyboard={false} footer={null} zIndex={2000} title="连接已中断">
      <Recovery {...view.interruption} label="重试连接" />
    </Modal>}
  </>
  if (view.state === 'login') return <Access client={view.client} setup={view.setup} refresh={refresh} notice={attempt.notice} />
  if (view.state === 'error') return <Recovery title={view.message} retry={() => refresh()} label="重试连接" />
  return <LoadState state="loading" />
}

export function Console() {
  return <PageBoundary><Suspense fallback={<LoadState state="loading" />}>
    {location.pathname === '/console/status' ? <Readiness /> : <Session />}
  </Suspense></PageBoundary>
}
