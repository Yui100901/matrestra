// Rows are presentation only. Never register pages, load a module, or infer
// a grant from a neighbouring tool. Each row takes its first usable member.
export const groups = [
  { key: 'resources', title: '资源', rows: [
    ['catalog'], ['nodes', 'node-types', 'node-groups', 'ssh'], ['vault'],
  ] },
  { key: 'devices', title: '设备运行', rows: [
    ['device-overview', 'devices', 'telemetry', 'actions'], ['batches'], ['inbox'],
  ] },
  { key: 'projects', title: '项目与交付', rows: [
    ['projects', 'settings'], ['delivery'], ['containers'],
  ] },
  { key: 'automation', title: '自动化', rows: [
    ['engine'], ['scenes'], ['ai'],
  ] },
  { key: 'operations', title: '监控与运维', rows: [
    ['services'], ['logs'], ['ops'],
  ] },
  { key: 'apps', title: '应用与许可', rows: [
    ['clients'], ['products'], ['licenses'],
  ] },
  { key: 'space', title: '空间管理', rows: [
    ['members', 'spaces'], ['roles', 'grants', 'grant-groups', 'delegation', 'effective'], ['audit'], ['modules'],
  ] },
] as const

export type Group = (typeof groups)[number]
export type GroupKey = Group['key']
export const allGroups = groups.map(g => g.key)
export const defaultGroups: GroupKey[] = allGroups

export function readGroups(saved: string | null) {
  if (saved !== null) {
    try {
      const list: unknown = JSON.parse(saved)
      if (Array.isArray(list) && list.every(k => allGroups.includes(k))) {
        return allGroups.filter(k => list.includes(k))
      }
    } catch { /* an invalid preference cannot add or remove an entry */ }
  }
  return defaultGroups
}
const pinned = ['home', 'tasks', 'calendar']

type Item = {
  id: string; label: string; section: string; searchOnly?: boolean
  keywords?: string[]; accountLabel?: string
}

export function workspaceMenu<T extends Item>(items: T[], compact: GroupKey[], active: string) {
  const byId = new Map(items.map(v => [v.id, v]))
  const available = groups.filter(g => g.rows.some(row => row.some(id => byId.has(id))) ||
    g.key === 'apps' && byId.has('references'))
  const personal = items.filter(v => v.section === '个人' || (v.id === 'references' && compact.includes('apps')))
  // The flat search list is also used to resolve menu navigation. Preserve
  // the exact authorized href, including the current node where applicable.
  const links: (T & { related?: T[]; searchSection?: string; pinned: boolean })[] = []
  function put(item: T, section = item.section, searchOnly = !!item.searchOnly, related?: T[]) {
    const keywords = [...(item.keywords ?? [])]
    if (item.accountLabel) keywords.push(item.accountLabel)
    if (item.section !== section && item.section) keywords.push(item.section)
    // 空间管理 is also a permission-gated page. A user without that
    // page must not hit Enter on its old name and land in another editor.
    const searchSection = section === '空间管理' ? '' : section
    links.push({ ...item, section, searchSection, searchOnly, keywords, related,
      pinned: compact.length > 0 && pinned.includes(item.id) })
    byId.delete(item.id)
  }

  if (compact.length) {
    for (const id of pinned) {
      const item = byId.get(id)
      if (item) put(item, '')
    }
    for (const group of available) {
      for (const row of group.rows) {
        const members = row.flatMap(id => byId.get(id) ?? [])
        if (!compact.includes(group.key)) {
          for (const item of members) put(item, group.title)
          continue
        }
        // A direct visit still has a visible, accurately labelled current
        // link. The disclosure gives access to all other authorized peers.
        const head = members.find(v => v.id === active) ?? members[0]
        if (!head) continue
        const others = members.filter(v => v !== head)
        put(head, group.title, false, others.length ? others : undefined)
        for (const other of others) put(other, group.title, true)
      }
      if (group.key === 'apps' && !compact.includes('apps')) {
        const refs = byId.get('references')
        if (refs) put(refs, group.title)
      }
    }
  }
  // Preserve the original ordering in classic mode. Unmapped future pages
  // must stay discoverable even before a compact row has been designed.
  for (const item of byId.values()) {
    if (personal.includes(item)) put(item, '个人', true)
    else put(item)
  }
  return { available, links, personal }
}
