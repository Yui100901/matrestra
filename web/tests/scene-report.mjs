// Inspect one uninterrupted replay log. Never print arbitrary input values,
// stack traces, paths, HTTP bodies, or account information from the file.
import { createReadStream } from 'node:fs'
import { createInterface } from 'node:readline'
import { isDeepStrictEqual } from 'node:util'

function check(row) {
  const { tag, viewport, events } = row
  if (!Array.isArray(events)) return 'missing_trace'
  const iot = tag === 'iot'
  const matches = event => iot
    ? event.input?.action === 'bind' && event.input.revision > 0
    : event.input?.action === 'publish'
  const related = events.filter(matches)
  const sent = related.filter(e => e.path === 'scenes/preview')
  const saved = related.filter(e => e.path === 'scenes/apply')
  const reviewed = related.filter(e => e.path === 'scenes/review')
  for (const status of [400, 409]) {
    if (events.some(e => e.path.startsWith('scenes/') && e.status === status)) return 'http_' + status
  }
  if (events.some(e => e.path.startsWith('projects/') && e.status >= 400)) return 'project_error'
  if (row.failed) return sent.length ? 'failed_after_preview' : 'failed_before_preview'
  if (!sent.length || saved.length !== 1 || row.schema === 2 && reviewed.length !== 1) return 'incomplete'
  if (events.some((event, i) => event.n !== i + 1)) return 'request_order'
  if (related.some(e => e.width !== viewport.width || e.status !== 200 || !e.requestId || !e.received)) return 'response_or_width'
  // Signed review performs one final preview after the ticket is issued.
  // Trace both previews around the review so a changed target, graph or
  // revision cannot hide behind a later successful preflight.
  const applied = saved[0]
  const review = reviewed[0]
  const before = review ? sent.filter(e => e.n < review.n).at(-1) : sent.at(-1)
  const last = sent.at(-1)
  const steps = review ? [before, review, last, applied] : [last, applied]
  if (!before || steps.some((e, i) => {
    const prior = steps[i - 1]
    return prior && (prior.n >= e.n || prior.received >= e.received ||
      row.schema === 2 && !(prior.receivedMs <= e.sentMs))
  })) return 'stale_order'
  if (steps.some(e => !isDeepStrictEqual(e.input, applied.input))) return 'changed_input'
  const input = applied.input
  if (!input.instance || input.revision !== 1 || input.version !== 1) return 'revision'
  if (iot) {
    const first = events.find(e => e.path === 'scenes/apply' && e.input?.action === 'bind' && e.input.revision === 0)?.input
    const a = first?.bindings?.[0], b = input.bindings?.[0]
    if (!a?.target || !b?.target || a.target === b.target || a.role !== b.role || first.template !== input.template ||
        !b.reference || a.reference === b.reference || !(b.revision > 0) || input.bindings.length !== 1) return 'wrong_device'
  } else {
    const versions = events.filter(e => e.path === 'engine/version' && e.n < last.n)
    const pinned = versions.at(-1)
    if (!input.entry || !input.graph || input.graph !== pinned?.graph || !input.graphVersion ||
      pinned.version !== input.graphVersion || pinned.status !== 200) return 'wrong_graph'
    if (row.schema === 2 && !versions.some(e => e.graph !== pinned.graph && e.received > pinned.received)) return 'no_reordering'
  }
  return 'ok'
}

export async function report(lines, expected) {
  const result = { rounds: 0, passed: 0, http400: 0, http409: 0, failures: [] }
  for await (const line of lines) {
    if (!line.trimStart().startsWith('{')) continue
    const row = JSON.parse(line)
    const { tag, viewport, round } = row
    const width = viewport?.width
    if (!['iot', 'flows'].includes(tag) || ![320, 390, 1440].includes(width) ||
      (row.schema !== undefined && row.schema !== 2) ||
      viewport.height !== ({ 320: 840, 390: 844, 1440: 900 })[width] ||
      result.rounds && (tag !== result.tag || width !== result.width || row.schema !== result.schema) ||
      round !== result.rounds + 1) throw new Error('Mixed, duplicate or missing scene rounds')
    Object.assign(result, { tag, width, schema: row.schema, rounds: round })
    const reason = check(row)
    for (const event of row.events ?? []) {
      if (!event.path.startsWith('scenes/')) continue
      if (event.status === 400) result.http400++
      if (event.status === 409) result.http409++
    }
    if (reason === 'ok') result.passed++
    else result.failures.push({ round, reason })
  }
  if (result.rounds !== expected) throw new Error('Incomplete scene replay')
  return result
}

if (import.meta.main) {
  const [n, ...files] = process.argv.slice(2)
  if (!files.length || !Number.isSafeInteger(Number(n)) || Number(n) < 1) throw new Error('Pass a round count and one or more single-viewport files')
  for (const file of files) {
    try {
      const lines = createInterface({ input: createReadStream(file, { encoding: 'utf8' }), crlfDelay: Infinity })
      const result = await report(lines, Number(n))
      console.log(JSON.stringify(result))
      if (result.failures.length) process.exitCode = 1
    } catch {
      console.error('Unreadable, mixed or incomplete replay log at argument', files.indexOf(file) + 1)
      process.exitCode = 1
    }
  }
}
