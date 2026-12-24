import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import type { Account } from '../api/generated'
import { Failure, reason, type Client } from '../api/client'
import { useDraft } from './useDraft'
import s from './Fields.module.css'

type Params<T> = {
  account: Account
  client: Client
  draft?: T
  locked: boolean
  close: () => void
  // Resolve every permission and revision against a fresh server response.
  // Only return a continuation after all of those checks have passed.
  check: (me: Account, saved: T) => Promise<{ resume: () => void } | { changes: string[] } | undefined>
}

// One slot per opted-in form and active session. Never serialize this map or
// put its values in navigation state, storage, a URL or an API request.
export function parkedForm<T>(project: (draft: T) => T, description: string) {
  const slots = new WeakMap<Client, { space: string; member: string; value: T; discard: () => void }>()
  function keep(client: Client, space: string, member: string, value: T) {
    const discard = () => {
      slots.delete(client)
      client.signal.removeEventListener('abort', discard)
    }
    slots.set(client, { space, member, value, discard })
    client.signal.addEventListener('abort', discard, { once: true })
  }
  return function useParked({ account, client, draft, locked, check, close }: Params<T>) {
    const slot = slots.get(client)
    const [available, setAvailable] = useState(!!slot)
    const [checking, wait] = useState(false)
    const [error, fail] = useState('')
    const [changes, conflict] = useState<string[]>()
    const [next, ask] = useState<() => void>()
    const active = useRef(true)
    useEffect(() => {
      active.current = true
      return () => { active.current = false }
    }, [])
    function clear() {
      slots.get(client)?.discard()
      setAvailable(false)
      conflict(undefined)
      fail('')
    }
    function stash() {
      if (!draft || locked || client.signal.aborted || slots.has(client)) return
      const { member, space } = account
      keep(client, space.id, member.id, project(draft))
      setAvailable(true)
      close()
    }
    async function restore() {
      if (!slot || checking || locked) return
      wait(true)
      fail('')
      conflict(undefined)
      try {
        const me = await client.call('me', undefined)
        const same = me.member.enabled && !me.mustChange && me.member.id === slot.member && me.space.id === slot.space
        const result = same ? await check(me, slot.value) : undefined
        if (!active.current || client.signal.aborted || slots.get(client) !== slot) return
        if (!result) {
          clear()
          fail('账号、授权或对象已变化，暂存内容已清除。')
        } else if ('changes' in result) conflict(result.changes)
        else {
          clear()
          result.resume()
        }
      } catch (err) {
        if (!active.current || client.signal.aborted) return
        if (err instanceof Failure && [403, 404].includes(err.status)) clear()
        fail(reason(err))
      } finally { if (active.current) wait(false) }
    }
    useDraft(!!draft, locked || available ? undefined : proceed => ask(() => proceed))
    const note = '仅保留在本页签的当前工作区，刷新、退出或切换空间后清除。' + description
    return {
      pending: available || checking,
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
            {changes && <Alert type="warning" title="服务器版本已更新，不能直接恢复" description={
              <ul>{changes.map(line => <li key={line}>{line}</li>)}</ul>} />}
            <div className={s.actions}>
              <Button type="primary" loading={checking} disabled={locked} onClick={restore}>核对并继续编辑</Button>
              <Button danger disabled={checking} onClick={clear}>放弃暂存</Button>
            </div>
          </div>
        </div>}
      </>,
    }
  }
}
