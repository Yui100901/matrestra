import { useEffect, useState } from 'react'
import { Failure, reason, type Client } from '../../api/client'
import type { NodeType, SceneTemplate } from '../../api/generated'

// The index contains only the newest release. Keep the exact versions
// referenced by the original template available throughout an edit.
async function loadTypes(client: Client, template: SceneTemplate, current: () => boolean) {
  const list = await client.call('nodeTypes', undefined)
  const devices = list.filter(t => t.kind === 'device')
  for (const { typeId: id, capability: version } of template.roles ?? []) {
    if (!current()) return []
    if (!devices.some(t => t.id === id && t.version === version)) {
      devices.push(await client.call('nodeVersion', { id, version }))
    }
  }
  return devices
}

export function useRoleTypes(client: Client, original: SceneTemplate | null, allowed: boolean, required: boolean) {
  const [attempt, retry] = useState(0)
  const [result, set] = useState<{ client: Client; original: SceneTemplate; attempt: number; devices?: NodeType[]; error?: string }>()
  const enabled = allowed && required
  useEffect(() => {
    if (!enabled || !original) { set(undefined); return }
    let live = true
    const current = () => live && !client.signal.aborted
    const view = { client, original, attempt }
    void loadTypes(client, original, current).then(
      devices => { if (current()) set({ ...view, devices }) },
      err => {
        if (!current()) return
        const error = err instanceof Failure && err.status === 403 ?
          '已失去查看节点类型的权限，请联系管理员重新授权。' :
          err instanceof Failure && err.status === 404 ? '节点类型服务不可用，请核对节点模块和所用版本。' : reason(err)
        set({ ...view, error })
      },
    )
    return () => { live = false }
  }, [client, original, enabled, attempt])

  const loaded = enabled && result?.client === client && result.original === original && result.attempt === attempt ? result : undefined
  const devices = loaded?.devices ?? []
  const message = !required ? '' : !allowed ?
    '设备角色已保留。请联系管理员核对节点模块，并授予「查看节点类型」权限（nodes.types）。' :
    loaded?.error ?? (!loaded ? '正在读取设备类型…' : !devices.length ?
      '还没有已发布的设备类型。请先在节点管理中发布设备类型。' : '')
  return { allowed, devices, message, failed: !!loaded?.error, reload: loaded ? () => retry(n => n + 1) : undefined }
}
