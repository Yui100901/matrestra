import type { LogSource, LogSummary } from '../../api/generated'

export const labels: Record<string, string> = { service: '服务观测', file: '主机文件', journal: '系统日志', task: '执行图任务', operation: '运维输出', build: '构建输出', container: '容器', device: '设备' }
const targets = {
  service: ['该服务的日志源', ['service']], run: ['该运行的日志源', ['task']],
  node: ['该主机的日志源', ['file', 'journal', 'operation']],
} as const
const validID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/
export const validUnit = /^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$/
export const validContainerName = /^[A-Za-z0-9][A-Za-z0-9_.-]{1,119}$/
export const named = (selector: string) => selector.startsWith('name:')
export const locationName = (selector: string) => selector.replace(/^name:/, '')

type Preset = Pick<LogSource, 'kind' | 'target' | 'selector'> & { project?: string }
type Scope = { items: LogSummary[]; title?: string; missing?: boolean; source?: LogSummary; preset?: Preset }

// Parse only identifiers, never a search string or command. Unmatched valid
// selectors can prefill an editor, but never initiate remote discovery.
export function scope(params: URLSearchParams, items: LogSummary[]): Scope {
  const keys = ['source', ...Object.keys(targets), 'project', 'target', 'server', 'container', 'unit'].filter(key => params.has(key))
  const bad = { items: [], missing: true }
  if (params.has('open') && (params.getAll('open').length !== 1 || params.get('open') !== '1' && !(params.get('open') === 'history' && keys.length === 1 && keys[0] === 'source'))) return bad
  if (!keys.length) return params.has('open') ? bad : { items }
  if (keys.some(k => params.getAll(k).length !== 1 || !params.get(k))) return bad
  const key = keys[0]!
  const id = params.get(key)!
  if (!validID.test(id)) return bad
  if (keys.length === 1 && key === 'source') {
    const source = items.find(v => v.id === id)
    return source ? { items: [source], source } : bad
  }
  let preset: Preset
  let title: string
  if (keys.join() === 'server,container') {
    const name = params.get('container')!
    if (!/^[A-Z2-7]{26}$/.test(id) || !validContainerName.test(name)) return bad
    preset = { kind:'container', target:'server.' + id, selector:'name:' + name }
    title = '容器日志 · ' + name
  } else if (keys.join() === 'project,target,container') {
    const name = params.get('container')!, target = params.get('target')!
    if (!validID.test(target) || !validContainerName.test(name)) return bad
    preset = { kind: 'container', target, selector: 'name:' + name, project: id }
    title = '容器日志 · ' + name
  } else if (keys.join() === 'node,unit') {
    const selector = params.get('unit')!
    if (!validUnit.test(selector)) return bad
    preset = { kind: 'journal', target: id, selector }
    title = '系统日志 · ' + selector
  } else if (keys.length === 1 && Object.hasOwn(targets, key)) {
    const [heading, kinds] = targets[key as keyof typeof targets]
    return { items: items.filter(v => kinds.some(k => k === v.kind) && v.target === id ||
      key === 'node' && v.kind === 'container' && v.target === 'server.' + id),
      title: heading, preset: { kind: kinds[0], target: id, selector: '' } }
  } else return bad
  const matches = items.filter(v => v.kind === preset.kind && v.target === preset.target && v.selector === preset.selector &&
    (!preset.project || !v.projectId || preset.project === v.projectId))
  return { items: matches, title, preset, source: matches[0] }
}
