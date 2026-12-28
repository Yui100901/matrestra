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
