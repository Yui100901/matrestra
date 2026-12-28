import { type Client, reason } from '../../api/client'
import type { ContainerInventory, DockerReport, Server } from '../../api/generated'
import { assetReferences, heldBy } from './assetReferences'

export type Host = Pick<Server, 'id' | 'name' | 'revision'>
export type Report = ContainerInventory & { report: DockerReport }
export type Scan = {
  server: Host
  error?: string
  data?: Report
  canImage?: boolean
  canControl?: boolean
}
export type Resource = {
  key: string
  server: Host
  name: string
  id: string
  type: 'image' | 'volume'
  labels: string[]
  refs: string[]
  bytes?: number
  shared?: number
  created?: number
  identity?: string
  protected: boolean
  blocked: string
}

export async function diagnose(client: Client, server: Host, signal: AbortSignal, keep?: Report): Promise<Scan> {
  try {
    const v = await client.call('serverDocker', { id: server.id }, undefined, signal)
    signal.throwIfAborted()
    if (v.preset) return { server, error: '该引擎由安装配置接管，请在所属项目中查看。' }
    if (!v.config.enabled) return { server, error: '尚未启用 Docker 接入。' }
    if (!v.ready) return { server, error: 'Docker 接入不可用，请核对 SSH、凭据和操作授权。' }
    if (v.config.serverId !== server.id || v.target.targetId !== 'server.' + server.id || v.target.projectId ||
      v.target.revision !== v.config.revision) return { server, error: '服务器设置已变化，请重新选择。' }
    // On selective retry, recheck grants for the retained reports without
    // contacting those engines again. Replaced connections invalidate data.
    const data = keep ?? await client.call('containerReport', v.target, undefined, signal)
    const h = data.host
    if (!data.report || h.engine !== v.engine || h.fingerprint !== v.fingerprint || h.projectId ||
      h.targetId !== v.target.targetId || h.revision !== v.target.revision) {
      return { server, error: '引擎或连接信息已变化，请重新读取。' }
    }
    return { server, data: { ...data, report: data.report }, canImage: v.canImage, canControl: v.canControl }
  } catch (e) {
    return { server, error: reason(e) }
  }
}

export function resources(v: Scan): Resource[] {
  const { server, data } = v
  if (!data) return []
  const images = new Map(data.report.images.map(u => [u.id, u]))
  const volumes = new Map(data.report.volumes.map(u => [u.id, u]))
  const references = new Map<string, string[]>()
  function add(key: string, ref: string) {
    const refs = references.get(key) ?? []
    refs.push(ref)
    references.set(key, refs)
  }
  for (const c of data.containers) {
    add('image:' + c.image, c.name)
    for (const m of c.mounts) if (m.type === 'volume') add('volume:' + m.name, c.name + ' → ' + m.destination)
  }
  function blocked(locked: boolean, refs: string[], count?: number) {
    if (locked) return '保留保护'
    if (refs.length || (count ?? 0) > 0) return '仍有引用'
    if (count !== 0 || data?.report.unavailable.includes('usage')) return '缺少引用信息'
    if (!v.canImage || data?.host.disabledImages) return '无镜像管理权限'
    return ''
  }
  const items: Resource[] = []
  for (const img of data.images) {
    const u = images.get(img.id)
    const refs = [...(references.get('image:' + img.id) ?? []), ...assetReferences(img)]
    items.push({
      key: JSON.stringify([server.id, 'image', img.id]), server, id: img.id, type: 'image',
      name: img.tags[0] ?? '无标签', labels: [...img.tags, ...img.digests, img.platform],
      bytes: u?.bytes ?? img.size, shared: u?.shared, created: img.createdAt, refs, protected: !!img.protected,
      blocked: heldBy(img) || blocked(!!img.protected, refs, u?.references) || (img.tags.length > 1 ? '有多个标签' : ''),
    })
  }
  for (const vol of data.volumes) {
    const u = volumes.get(vol.name)
    const refs = [...(references.get('volume:' + vol.name) ?? []), ...assetReferences(vol)]
    items.push({
      key: JSON.stringify([server.id, 'volume', vol.name]), server, id: vol.name, type: 'volume',
      name: vol.name, labels: [vol.driver], bytes: u?.bytes, refs, protected: !!vol.protected, identity: vol.identity,
      blocked: heldBy(vol) || blocked(!!vol.protected, refs, u?.references) ||
        (!vol.local || vol.managed || vol.driver !== 'local' || vol.name.startsWith('matrestra-') ? '系统管理或非本地卷' :
          !vol.identity ? '缺少卷身份' :
          !v.canControl || data.host.disabledControl ? '无容器控制权限' : ''),
    })
  }
  return items
}

export function size(bytes?: number) {
  if (bytes === undefined || bytes < 0) return '未知'
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1048576) return (bytes / 1024).toFixed(1) + ' KiB'
  if (bytes < 1073741824) return (bytes / 1048576).toFixed(1) + ' MiB'
  return (bytes / 1073741824).toFixed(2) + ' GiB'
}
