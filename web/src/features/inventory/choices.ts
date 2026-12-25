// catalog validates by Unicode code point and Go's simple lowercase mapping.
// Lowercase each character independently (not context-sensitive final sigma).
const lower = (value: string) => Array.from(value, ch => ch === 'İ' ? 'i' : ch.toLowerCase()).join('')

export function checkChoices(existing: string[], input: string) {
  const options = existing.slice()
  const prior = new Map(existing.map(value => [lower(value), value]))
  const seen = new Map<string, number>()
  const problems: string[] = []
  for (const [index, row] of input.split(/\r\n?|\n/).entries()) {
    const value = row.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '')
    if (!value) continue
    const line = index + 1
    const key = lower(value)
    const original = seen.get(key)
    const saved = prior.get(key)
    if (Array.from(value).length > 48) problems.push('第 ' + line + ' 行超过 48 个字符')
    if (/\p{Cc}/u.test(value)) problems.push('第 ' + line + ' 行包含控制字符')
    if (saved) problems.push('第 ' + line + ' 行与已有选项「' + saved + '」重复')
    if (original) problems.push('第 ' + original + ' 行与第 ' + line + ' 行重复')
    else seen.set(key, line)
    options.push(value)
  }
  if (options.length > 32) problems.unshift('合计 ' + options.length + ' 项，最多允许 32 项')
  return { options, problems }
}
