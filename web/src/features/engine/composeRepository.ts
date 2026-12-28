import type { RepoBrowse, RepoBrowser, RepoLock, RepoPage } from '../../api/generated'
import { composeLimit } from './composePlan.ts'

export function composeSources(projectId: string, page: RepoPage | undefined, locks: RepoLock[]) {
  if (!page?.canCheckout || page.set.projectId !== projectId) return []
  return locks.flatMap(lock => {
    if (lock.projectId !== projectId || lock.revision !== page.set.revision) return []
    return lock.pins.flatMap(pin => {
      const item = page.set.items.find(v => v.alias === pin.alias && v.origin === pin.origin && v.directory === pin.directory)
      if (!item || !/^[a-f0-9]{40}(?:[a-f0-9]{24})?$/.test(pin.commit) || /^0+$/.test(pin.commit)) return []
      const { alias, origin, ref, commit } = pin
      const query: RepoBrowse = { projectId, revision: lock.revision, alias, action: 'tree', commit,
        ...(page.canManage ? { kind: 'sha', ref: commit } : {}) }
      return [{ id: lock.id, value: lock.id + '/' + alias, query,
        label: alias + ' · ' + ref + ' · ' + commit.slice(0, 10) + ' · ' + new Date(lock.createdAt).toLocaleString(),
        description: [alias, origin, ref, commit, '锁定记录 ' + lock.id, '仓库修订 ' + lock.revision].join(' · ') }]
    })
  })
}

export function browseProblem(data: RepoBrowser, request: RepoBrowse) {
  if (data.failure === 'changed' || !data.failure && data.commit !== request.commit)
    return '提交已变化，请重新锁定仓库。不会改用当前分支最新版本。'
  if (data.failure) return '无法读取该提交，请检查仓库连接、文件路径及读取权限。'
  if (request.action !== 'file') return ''
  if (data.binary || data.truncated || !data.content.trim() || new TextEncoder().encode(data.content).length > composeLimit)
    return '请选择非空且未截断的 UTF-8 清单，最大 32 KiB。'
  if (data.content.includes('[已脱敏]')) return '仓库预览包含脱敏行，请在仓库用 ${IMAGE} 引用镜像或直接粘贴完整的安全清单。'
  return ''
}
