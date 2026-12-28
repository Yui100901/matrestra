import type { BuildProduct, BuildProfile } from './generated'

export const productPort = (name: string) => 'product_' + name + '_id'
export const portName = (port?: string) => port?.match(/^product_([a-z][a-z0-9_]{0,39})_id$/)?.[1]
export const productLabel = (item: BuildProduct) => item.name + ' · ' + (item.kind === 'file' ? '文件' : '目录') + ' · ' + item.path
export const productOptions = (products: BuildProduct[] = []) => products.map(p => ({ value: productPort(p.name), label: productLabel(p) }))

export function copyProfile(profile: BuildProfile): BuildProfile {
  return { ...profile, id: '', revision: 0, aliases: undefined, excludePaths: profile.excludePaths?.slice(), name: [...profile.name].slice(0, 95).join('') + '（副本）', products: profile.products?.map(item => ({ ...item })) }
}

export function wholeWorkspace(products: BuildProduct[] = []) {
  return products.length === 1 && products[0]?.kind === 'directory' && products[0].path === '.'
}

export const workspaceDefaults = '自动排除各层目录中的 .git、.lfsconfig、.env、.env.*、.matrestra 和 .veyops。'

export function workspaceExclusions(text: string) {
  const seen = new Set<string>()
  for (const [line, value] of text.split(/\r?\n/).entries()) {
    const path = value.trim()
    if (!path) continue
    const prefix = '第 ' + (line + 1) + ' 行'
    if (!relative(path) || /[*?]/.test(path)) return { error: prefix + '请填写相对路径，不支持通配符、上级目录或 Git 内部路径。', paths: [] }
    if (seen.has(path)) return { error: prefix + '与已填写的路径重复。', paths: [] }
    seen.add(path)
  }
  return { error: '', paths: [...seen] }
}

type Conflict = { name?: string; path?: string }

function relative(path: string) {
  return !/[\\:\p{Cc}]/u.test(path) && path.split('/').every(part => !!part && part.trim() === part && !part.endsWith('.') && !['.git', '.lfsconfig'].includes(part.toLowerCase()))
}

// Match the server's aliases and path-segment boundaries. Comparing sorted
// paths catches conflicts between nonadjacent rows without all-pairs scans.
export function productIssues(products: BuildProduct[]): Conflict[] {
  const issues: Conflict[] = products.map(() => ({}))
  const names = new Map<string, number>()
  const paths: { path: string; row: number }[] = []
  const pair = (a: number, b: number, field: 'name' | 'path', reason: string) => {
    issues[a]![field] ??= '与第 ' + (b + 1) + ' 项' + reason
    issues[b]![field] ??= '与第 ' + (a + 1) + ' 项' + reason
  }
  for (const [i, { name, path, kind }] of products.entries()) {
    const prev = names.get(name)
    if (!/^[a-z][a-z0-9_]{0,39}$/.test(name)) issues[i]!.name = '以小写字母开头，只能使用小写字母、数字和下划线，最多 40 个字符。'
    else if (prev != null) pair(prev, i, 'name', '重名，请使用不同名称。')
    else names.set(name, i)
    if (path === '.' && kind === 'directory') {
      if (products.length !== 1) issues[i]!.path = '归档整个工作区时，只能配置这一项目录。'
      continue
    }
    if (!relative(path)) issues[i]!.path = '请填写工作区内的相对路径，使用 / 分隔，不可包含上级目录或 Git 内部目录。'
    else paths.push({ path: path.toLowerCase() + '/', row: i })
  }
  paths.sort((a, b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0)
  let root: typeof paths[number] | undefined
  for (const item of paths) {
    if (root && item.path.startsWith(root.path)) pair(root.row, item.row, 'path', '路径相同或相互包含。')
    else root = item
  }
  return issues
}

export function moveProduct(products: BuildProduct[], at: number, by: number) {
  const next = products.slice()
  if (next[at] && next[at + by]) next.splice(at + by, 0, ...next.splice(at, 1))
  return next
}
