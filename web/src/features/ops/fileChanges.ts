import type { OpsChange, OpsPreview } from '../../api/generated'

const fileDigest = (value?: string) => value === 'missing' || !!value && /^[0-9a-f]{64}$/.test(value)

export function matchesFilePreview(request: OpsChange, plan: OpsPreview) {
  const source = request.fileSource, confirmed = plan.fileSource
  const d = request.definition, next = plan.definition
  return !!source && !!confirmed && plan.requiresConfirmation && plan.action === 'run' &&
    confirmed.mode === source.mode && confirmed.run?.id === source.run.id && confirmed.run.revision === source.run.revision &&
    confirmed.path === source.path && confirmed.reference === source.reference &&
    !!next && !next.restoreRun && !next.id && !next.snapshotId && !next.cron && next.kind === d.kind &&
    next.content === d.content && next.path === d.path && next.baseline === d.baseline && next.validation === d.validation &&
    next.command === d.command && next.preset === d.preset && plan.targets?.length === d.nodes.length &&
    plan.targets.every((v, i) => v.node === d.nodes[i] && fileDigest(v.before) && fileDigest(v.sourceDigest) &&
      (source.mode === 'retry' || v.before === v.sourceDigest))
}

export function iniError(value: string) {
  let section = ''
  const keys = new Map<string, number>()
  for (const [i, text] of value.split(/\r?\n/).entries()) {
    const line = text.trim()
    if (!line || /^[;#]/.test(line)) continue
    const where = '第 ' + (i + 1) + ' 行'
    if (line.startsWith('[')) {
      const match = line.match(/^\[([^\[\]]+)\]\s*(?:[;#].*)?$/)
      if (!match?.[1]?.trim()) return where + '的节名不完整，请使用 [节名]。'
      section = match[1].trim()
      continue
    }
    const key = line.match(/^([^=:\[\]]+?)\s*[:=]/)?.[1]?.trim()
    if (!key) return where + '缺少键名或分隔符，请使用 key=value。'
    const id = JSON.stringify([section, key])
    if (keys.has(id)) return where + '与第 ' + keys.get(id) + ' 行在同一节中重复定义了键。'
    keys.set(id, i + 1)
  }
  return keys.size ? '' : '未找到有效键值。'
}

export function fileProblem(value: string, format = '') {
  if (format === 'INI') return iniError(value)
  if (format === 'JSON') {
    try { JSON.parse(value) } catch { return '请先修正参考文件的 JSON 语法。' }
  } else if (format) return '暂不支持此校验方式。'
  return ''
}

export const fileExclusions: Record<string, string> = {
  unknown: '未确认实际结果，请先核对服务器',
  pending: '尚未派发',
  reconciled: '已人工登记，无可复用的执行回执',
  receipt: '缺少可验证的文件摘要',
  inactive: '原任务仍在执行或已经结束未派发项',
  unchanged: '内容未变，无需重载',
  restore: '恢复未成功，请重新核对原备份',
  permission: '缺少所需的文件、命令或 SSH 权限',
  identity: '服务器身份、接入或凭据已变化',
  protected: '当前服务器受保护',
  policy: '运维策略已变化，请重新读取文件',
  command_disabled: '没有可用的授权命令',
}

export function validRelativePath(path: string) {
  return path.length <= 200 && path.split('/').every(part => /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$/.test(part))
}

// Trim the common prefix and suffix before computing matching lines. Large
// unmatched regions are shown as one replacement to bound browser work.
export function lineChanges(previous: string, next: string) {
  const a = previous ? previous.split('\n') : [], b = next ? next.split('\n') : []
  let first = 0, endA = a.length, endB = b.length
  while (first < endA && first < endB && a[first] === b[first]) first++
  while (endA > first && endB > first && a[endA - 1] === b[endB - 1]) { endA--; endB-- }
  const width = endB - first + 1
  const cells = (endA - first + 1) * width
  const scores = cells <= 250000 ? new Uint16Array(cells) : undefined
  if (scores) for (let i = endA - 1; i >= first; i--) {
    for (let j = endB - 1; j >= first; j--) {
      const k = (i - first) * width + j - first
      scores[k] = a[i] === b[j] ? 1 + scores[k + width + 1]! : Math.max(scores[k + width]!, scores[k + 1]!)
    }
  }
  let removed = 0, added = 0
  const lines: string[] = []
  // When a large replacement exceeds the display budget, reserve room
  // for both sides instead of filling the entire preview with deletions.
  const maxRemoved = Math.max(30, 60 - (endB - first))
  const show = (verb: string, index: number, value: string) => {
    if (lines.length >= 60 || !scores && verb === '−' && lines.length >= maxRemoved) return
    const line = value.replace(/\r$/, '␍')
    lines.push(verb + ' ' + (index + 1) + ' │ ' + (line.length > 400 ? line.slice(0, 400) + '…〔本行已截断〕' : line))
  }
  for (let i = first, j = first; i < endA || j < endB;) {
    const k = (i - first) * width + j - first
    if (i < endA && j < endB && a[i] === b[j]) { i++; j++ }
    else if (i < endA && (j === endB || !scores || scores[k + width]! >= scores[k + 1]!)) {
      show('−', i, a[i]!)
      i++
      removed++
    } else {
      show('+', j, b[j]!)
      j++
      added++
    }
  }
  return { removed, added, lines, grouped: !scores }
}
