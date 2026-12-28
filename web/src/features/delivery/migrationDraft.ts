import type { Client } from '../../api/client'
import type { Account, JobInventory, MigrationRef, Project } from '../../api/generated'
import { emptyInventory, mappings, recipes } from './job.ts'

// Never serialize a form or a server response. A draft is scoped to the
// current authenticated client, tab and project, with no browser storage.
type Entry = { draft: PartialInventory; timeout: ReturnType<typeof setTimeout> }
const drafts = new WeakMap<Client, Map<string, Entry>>()
const lifetime = 30 * 60_000
type PartialInventory = {
  id: string; revision: number; projectRevision: number; expires: number
  name: string; owner: string; recipe: string
  notes: Array<{ area: string; note: string; mapping: string }>
}

export function draftScope(account: Account, project: Project) {
  return JSON.stringify([account.viewKey, account.space.id, account.member.id, account.revision, project.id])
}

// Use a smaller alphabet than the normal inventory endpoint. Paths, URLs,
// command text, secret-like strings and long tokens are for re-entry only.
function description(raw: string) {
  const text = raw.trim()
  if (!/^[\p{L}\p{N} _.\-，。、（）]{1,160}$/u.test(text) ||
    /password|passwd|token|secret|credential|bearer|private|api[_ -]?key|authorization|密钥|私钥|密码|凭据|令牌|口令|gh[pousr]_|github_pat_|AKIA|[A-Za-z\d_-]{24}/i.test(text) ||
    /审批|审核|核验|验证通过|approved|verified|^--|\s-|(?:^|\s)(?:sudo|rm|sh|bash|cmd|echo|curl|wget|git|npm|pnpm|node|python|docker|powershell|kubectl|make|chmod|cat)\s/i.test(text)) return ''
  return text
}

export function partialInventory(ref: MigrationRef, project: Project, form: JobInventory): PartialInventory {
  return {
    id: ref.id, revision: ref.revision, projectRevision: project.revision, expires: Date.now() + lifetime,
    name: description(form.name), owner: description(form.owner),
    recipe: Object.hasOwn(recipes, form.recipe) ? form.recipe : 'BUILD_ONLY',
    notes: emptyInventory().facts.flatMap(({ area }) => {
      const input = form.facts.find(f => f.area === area)
      if (['credentials', 'identity', 'workspace', 'checks'].includes(area) || !input || !Object.hasOwn(mappings, input.mapping)) return []
      const note = description(input.note)
      return note ? [{ area, note, mapping: input.mapping }] : []
    }),
  }
}

export function refill(draft: PartialInventory) {
  const next = emptyInventory()
  next.name = draft.name
  next.owner = draft.owner
  next.recipe = draft.recipe
  for (const fact of next.facts) {
    const kept = draft.notes.find(row => row.area === fact.area)
    // Do not silently assert "no credentials" when that answer was omitted.
    fact.note = kept?.note ?? ''
    if (kept) fact.mapping = kept.mapping
  }
  return next
}

export function temporary(client: Client, scope: string) {
  const row = drafts.get(client)?.get(scope)?.draft
  return row && row.expires > Date.now() && !client.signal.aborted ? row : undefined
}

export function stage(client: Client, scope: string, row?: PartialInventory) {
  let items = drafts.get(client)
  const previous = items?.get(scope)
  if (previous) clearTimeout(previous.timeout)
  if (!row || client.signal.aborted || row.expires <= Date.now()) {
    items?.delete(scope)
    return
  }
  if (!items) {
    const current = new Map<string, Entry>()
    drafts.set(client, current)
    client.signal.addEventListener('abort', () => {
      for (const entry of current.values()) clearTimeout(entry.timeout)
      current.clear()
    }, { once: true })
    items = current
  }
  const timeout = setTimeout(() => items.delete(scope), Math.max(0, row.expires - Date.now()))
  items.set(scope, { draft: row, timeout })
}
