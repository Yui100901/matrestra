// Rows are presentation only. Never register pages, load a module, or infer
// a grant from a neighbouring tool. Each row takes its first usable member.
export const groups = [
  { title: '资源', rows: [
    ['servers'], ['nodes', 'node-types', 'node-groups'], ['catalog'], ['vault'],
  ] },
  { title: '设备运行', rows: [
    ['device-overview', 'devices', 'telemetry', 'actions'], ['batches'], ['inbox'],
  ] },
  { title: '项目与交付', rows: [
    ['projects'], ['containers'], ['images'],
  ] },
  { title: '自动化', rows: [
    ['engine'], ['scenes'], ['ai'],
  ] },
  { title: '监控与运维', rows: [
    ['services'], ['logs'], ['ops'],
  ] },
  { title: '应用与许可', rows: [
    ['clients'], ['products'], ['licenses'],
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
  'device-overview': '设备管理',
  settings: '系统设置',
  members: '成员与空间',
  roles: '角色与权限',
}

type Item = {
  id: string; label: string; section: string
  keywords?: string[]; accountLabel?: string
}

export function workspaceMenu<T extends Item>(items: T[], active: string) {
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
      put(head, title, false, label ? { label, pages: members, current: members.some(v => v.id === active) } : undefined)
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
