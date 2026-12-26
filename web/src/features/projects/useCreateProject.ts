import { useState } from 'react'
import { Failure, type Client } from '../../api/client'
import type { Project } from '../../api/generated'

// The first attempt checks names in the current read scope, atomically with
// creation. A second attempt may keep a namesake only after the user sees it.
export function useCreateProject(client: Client, canRead: boolean) {
  const [conflict, set] = useState('')
  function clear() { set('') }
  async function create(name: string, saved: (project: Project) => void, description = '') {
    const distinctName = canRead && conflict !== name
    try {
      const result = await client.call('projectApply', { change: {
        action: 'create', projectId: '', revision: 0, name, description, distinctName,
      }, token: '' })
      clear()
      saved(result)
    } catch (err) {
      if (distinctName && err instanceof Failure && err.code === 'conflict') set(name)
      else throw err
    }
  }
  return { create, clear, duplicate: !!conflict }
}
