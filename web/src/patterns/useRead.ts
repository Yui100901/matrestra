import { useCallback, useEffect, useRef, useState } from 'react'
import type { Requests, Responses } from '../api/generated'
import { Client, reason } from '../api/client'

type Query = { [K in keyof Requests]: Requests[K] extends undefined ? K : never }[keyof Requests]

export function useRead<K extends Query>(client: Client, key: K) {
  const [data, set] = useState<Responses[K]>()
  const [error, fail] = useState('')
  const version = useRef(0)
  const reload = useCallback(async () => {
    const request = ++version.current
    try {
      const result = await client.call(key, undefined)
      if (request !== version.current || client.signal.aborted) return
      set(result)
      fail('')
    } catch (err) {
      if (request === version.current && !client.signal.aborted) {
        fail(reason(err))
        set(undefined)
      }
    }
  }, [client, key])
  useEffect(() => {
    void reload()
    return () => { version.current++ }
  }, [reload])
  return { data, error, reload }
}
