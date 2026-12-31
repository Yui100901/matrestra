// Rows are presentation only. Never register pages, load a module, or infer
// a grant from a neighbouring tool. Each row takes its first usable member.
export const groups = [
  { title: '资源', rows: [
    ['servers'], ['nodes', 'node-types', 'node-groups'], ['catalog'], ['vault'],
  ] },
  { title: '设备运行', rows: [
    ['device-overview', 'devices', 'telemetry', 'actions'], ['batches'],
  ] },
  { title: '项目与交付', rows: [
    ['projects'], ['containers', 'images'],
  ] },
  { title: '自动化', rows: [
    ['engine'], ['scenes'], ['ai'],
  ] },
  { title: '监控与运维', rows: [
    ['services'], ['logs'], ['ops'], ['inbox', 'notifications'],
  ] },
  { title: '应用与许可', rows: [
    ['clients'], ['products', 'licenses'],
  ] },
  { title: '空间管理', rows: [
    ['members', 'spaces'], ['roles', 'grants', 'grant-groups', 'delegation', 'effective'], ['audit'], ['settings', 'modules'],
  ] },
] as const

const pinned = ['home', 'tasks', 'calendar']

// A domain has a stable name even when only a secondary page is authorized.
// Keys are the first registered page in each row, not the first visible page.
export const domains: Readonly<Record<string, string>> = {
  nodes: '节点管理',
  inbox: '通知与告警',
  'device-overview': '设备管理',
  containers: '容器与镜像',
  products: '产品与许可',
  settings: '系统设置',
  members: '成员与空间',
  roles: '角色与权限',
}

type Item = {
  id: string; label: string; section: string
  keywords?: string[]; accountLabel?: string
}

export function workspaceMenu<T extends Item>(items: T[], active: string, tab: (item: T) => T | T[] = item => item) {
  const byId = new Map(items.map(v => [v.id, v]))
  // Delivery is a project capability. Its resource links remain available
  // without exposing a second project picker or a second navigation row.
  byId.delete('delivery')
  const personal = items.filter(v => v.section === '个人' || v.id === 'references')
  // The flat search list is also used to resolve menu navigation. Preserve
  // the exact authorized href, including the current node where applicable.
  type Domain = { label: string; pages: T[]; current: boolean }
  const links: (T & { domain?: Domain; searchSection: string; searchOnly: boolean; pinned: boolean })[] = []
  function put(item: T, section = item.section, searchOnly = false, domain?: Domain) {
    const keywords = [...(item.keywords ?? [])]
    if (item.accountLabel) keywords.push(item.accountLabel)
    if (item.section !== section && item.section) keywords.push(item.section)
    // 空间管理 is also a permission-gated page. A user without that
    // page must not hit Enter on its old name and land in another editor.
    const searchSection = section === '空间管理' ? '' : section
    if (domain) keywords.push(domain.label)
    links.push({ ...item, section, searchSection, searchOnly, keywords, domain,
      pinned: pinned.includes(item.id) })
    byId.delete(item.id)
  }

  for (const id of pinned) {
    const item = byId.get(id)
    if (item) put(item, '')
  }
  for (const { title, rows } of groups) {
    for (const row of rows) {
      const members = row.flatMap(id => byId.get(id) ?? [])
      const [head, ...others] = members
      if (!head) continue
      const label = domains[row[0]]
      const current = members.some(v => v.id === active)
      // Only adjacent tabs may carry the current object. Search and the
      // sidebar always allow a fresh entry, even from a stale deep link.
      put(head, title, false, label ? { label, pages: current ? members.flatMap(tab) : members, current } : undefined)
      for (const other of others) put(other, title, true)
    }
  }
  // Keep unmapped future pages discoverable until they have a row.
  for (const item of byId.values()) {
    if (personal.includes(item)) put(item, '个人', true)
    else put(item)
  }
  return { links, personal }
}

type SearchItem = Item & { href: string; domain?: { label: string } }

// Only compact spaces in one visible label. IDs and independent fields
// retain their original token boundaries.
function compact(name: string) {
  return name.toLowerCase().replace(/([\p{Script=Han}\p{Nd}])\s+(?=[\p{Script=Han}\p{Nd}])/gu, '$1')
}

export function findMenu<T extends SearchItem>(links: T[], query: string) {
  const words = query.toLowerCase().trim().split(/\s+/)
  const needle = compact(query.trim())
  const unique = new Set<string>()
  return links.flatMap(link => {
    const title = link.domain && compact(link.label) !== needle ? link.domain.label : link.label
    const names = [title, link.label, ...(link.keywords ?? [])].map(compact)
    const hay = [link.id, ...names].join(' ').toLowerCase()
    if (!words.every(word => hay.includes(word))) return []
    const href = link.domain ? link.href.split('?')[0]! : link.href
    return [{ link, title, href, rank: names[0] === needle ? 0 : names.includes(needle) ? 1 : 2 }]
  }).sort((a, b) => a.rank - b.rank).filter(({ href }) => {
    if (unique.has(href)) return false
    unique.add(href)
    return true
  })
}
