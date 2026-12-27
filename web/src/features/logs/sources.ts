import type { LogSummary } from '../../api/generated'

export const labels: Record<string, string> = { service: '服务观测', file: '主机文件', journal: '系统日志', task: '执行图任务', operation: '运维输出', build: '构建输出', container: '容器', device: '设备' }

const targets: Record<string, [string, string[]]> = {
  service: ['该服务的日志源', ['service']], run: ['该运行的日志源', ['task']],
  node: ['该主机的日志源', ['file', 'journal']], operation: ['该运维批次的日志源', ['operation']],
  build: ['该构建的日志源', ['build']],
}

// A malformed or inaccessible target must never fall back to another source.
export function scope(params: URLSearchParams, items: LogSummary[]) {
  const keys = ['source', ...Object.keys(targets)].filter(key => params.has(key))
  if (!keys.length) return { items }
  const key = keys[0]!
  const id = params.get(key)
  if (keys.length === 1 && params.getAll(key).length === 1 && id && id.trim() === id) {
    if (key === 'source') {
      const source = items.find(v => v.id === id)
      if (source) return { items: [source], source }
    } else {
      const [title, kinds] = targets[key]!
      const matches = items.filter(v => kinds.includes(v.kind) && v.target === id)
      if (matches.length) return { items: matches, title }
    }
  }
  return { items: [], missing: true }
}
