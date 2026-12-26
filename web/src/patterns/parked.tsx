import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Alert, Button, Modal } from 'antd'
import type { Account } from '../api/generated'
import { Failure, reason, type Client } from '../api/client'
import { watchAccess } from './parkedAccess'
import { useDraft } from './useDraft'
import s from './Fields.module.css'

type Params<T> = {
  account: Account
  client: Client
  draft?: T
  locked: boolean
  // A form shared by several scopes may only resume in its original one.
  resumeHint?: (value: T) => string | undefined
  close: () => void
  // Resolve every permission and revision against a fresh server response.
  // Only return a continuation after all of those checks have passed.
  check: (me: Account, saved: T) => Promise<{ resume: () => void } | { changes: string[] } | undefined>
}

// One slot per opted-in form and active session. Never serialize this map or
// put its values in navigation state, storage, a URL or an API request.
type Saved<T> = { space: string; member: string; value: T }
type Access<T> = (me: Account, saved: T, client: Client) => boolean | Promise<boolean>
const removed = '账号、授权或对象已变化，暂存内容已清除。'

function sameAccount<T>(me: Account, saved: Saved<T>) {
  return me.member.enabled && !me.mustChange && me.member.id === saved.member && me.space.id === saved.space
}

function createSlot<T>(client: Client, allowed: Access<T>) {
  let current: Saved<T> | 'removed' | undefined
  let stop: (() => void) | undefined
  const listeners = new Set<() => void>()
  const notify = () => listeners.forEach(fn => fn())
  function discard(lost = false) {
    client.signal.removeEventListener('abort', abort)
    stop?.()
    stop = undefined
    current = lost ? 'removed' : undefined
    notify()
  }
  function abort() { discard() }
  function keep(me: Account, value: T) {
    client.signal.addEventListener('abort', abort, { once: true })
    const saved = { space: me.space.id, member: me.member.id, value }
    current = saved
    stop = watchAccess(client, async account => {
      try {
        const ok = sameAccount(account, saved) && await allowed(account, saved.value, client)
        if (!ok && current === saved) discard(true)
      } catch (err) {
        // A transport failure isn't proof of revocation. Restoring still
        // requires a fresh successful access and revision check.
        if (current === saved && err instanceof Failure && [403, 404].includes(err.status)) discard(true)
      }
    })
    notify()
  }
  return {
    read: () => current, keep, discard,
    subscribe(fn: () => void) { listeners.add(fn); return () => { listeners.delete(fn) } },
  }
}

export function parkedForm<T>(project: (draft: T) => T, description: string, allowed: Access<T>) {
  const slots = new WeakMap<Client, ReturnType<typeof createSlot<T>>>()
  return function useParked({ account, client, draft, locked, resumeHint, check, close }: Params<T>) {
    const store = slots.get(client) ?? createSlot(client, allowed)
    slots.set(client, store)
    const snapshot = useSyncExternalStore(store.subscribe, store.read)
    const slot = snapshot === 'removed' ? undefined : snapshot
    const available = !!slot
    const hint = slot && resumeHint?.(slot.value)
    const [checking, wait] = useState(false)
    const [restored, markRestored] = useState(false)
    const [error, fail] = useState('')
    const [changes, conflict] = useState<string[]>()
    const [next, ask] = useState<() => void>()
    const active = useRef(true)
    useEffect(() => {
      active.current = true
      return () => { active.current = false }
    }, [])
    function clear() {
      store.discard()
      conflict(undefined)
      fail('')
    }
    function stash() {
      if (!draft || locked || client.signal.aborted || available) return
      conflict(undefined)
      fail('')
      store.keep(account, project(draft))
      close()
    }
    async function restore() {
      if (!slot || checking || locked || hint) return
      wait(true)
      fail('')
      conflict(undefined)
      try {
        const me = await client.call('me', undefined)
        const result = sameAccount(me, slot) ? await check(me, slot.value) : undefined
        if (!active.current || client.signal.aborted || store.read() !== slot) return
        if (!result) {
          clear()
          fail(removed)
        } else if ('changes' in result) conflict(result.changes)
        else {
          clear()
          markRestored(true)
          result.resume()
        }
      } catch (err) {
        if (!active.current || client.signal.aborted || store.read() !== slot) return
        if (err instanceof Failure && [403, 404].includes(err.status)) clear()
        fail(reason(err))
      } finally { if (active.current) wait(false) }
    }
    useDraft(!!draft, locked || available ? undefined : proceed => ask(() => proceed))
    useEffect(() => {
      if (!draft) markRestored(false)
      if (snapshot === 'removed') { clear(); fail(removed) }
      else if (draft) fail('')
    }, [snapshot, !!draft])
    const note = '仅保留在本页签的当前工作区，刷新、退出、切换空间或失去编辑权限后清除。' + description
    return {
      restored, pending: available || checking,
      hint: <div className={s.muted}>{note}</div>,
      button: <Button disabled={locked || available} onClick={stash}>暂存并返回列表</Button>,
      prompt: next && <Modal open title="离开前处理未保存的修改" onCancel={() => ask(undefined)}
        footer={<div className={s.actions}>
          <Button onClick={() => ask(undefined)}>继续编辑</Button>
          <Button danger onClick={() => { close(); next() }}>放弃并离开</Button>
          <Button type="primary" disabled={locked} onClick={() => { stash(); next() }}>暂存后离开</Button>
        </div>}>{note}</Modal>,
      panel: !draft && <>
        {error && <Alert type="error" title={error} />}
        {available && <div className={s.note} role="region" aria-label="暂存草稿">
          <div className={s.stack}>
            <strong>有一份暂存草稿</strong>
            <span>{note}</span>
            {hint && <span>{hint}</span>}
            {changes && <Alert type="warning" title="服务器版本已更新，不能直接恢复" description={
              <ul>{changes.map(line => <li key={line}>{line}</li>)}</ul>} />}
            <div className={s.actions}>
              <Button type="primary" loading={checking} disabled={locked || !!hint} onClick={restore}>核对并继续编辑</Button>
              <Button danger disabled={checking} onClick={clear}>放弃暂存</Button>
            </div>
          </div>
        </div>}
      </>,
    }
  }
}
