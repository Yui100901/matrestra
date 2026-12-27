import assert from 'node:assert/strict'

const phone = { width: 320, height: 840 }
export const sizes = [phone, { width: 390, height: 844 }, { width: 1440, height: 900 }]

// Only synthetic scene traffic. Never record names, credentials, cookies,
// proofs, response bodies or free-form parameter values.
function trace() {
  const ids = new Map(), pending = new Map(), readings = [], events = []
  let received = 0
  const start = performance.now()
  const elapsed = () => Math.round(performance.now() - start)
  function alias(id) {
    if (!id) return undefined
    if (!ids.has(id)) ids.set(id, 'obj' + (ids.size + 1))
    return ids.get(id)
  }
  function summary({ action, template: t, instance: v, operation: o }) {
    if (t) return { action, template: alias(t.id), version: t.version, roles: t.roles.map(r => [alias(r.typeId), r.capability, r.count]) }
    if (v) return { action, template: alias(v.templateId), version: v.templateVersion,
      instance: alias(v.id), revision: v.revision, bindings: v.bindings.map(b => ({
        role: alias(b.role), reference: alias(b.reference), target: alias(b.target), revision: b.targetRevision,
      })) }
    if (o) return { action, instance: alias(o.ref.instanceId), revision: o.bindingRevision, version: o.ref.version,
      kind: o.kind, graph: alias(o.graphId), graphVersion: o.graphVersion, entry: alias(o.entry), source: o.source }
    return { action }
  }
  function watch(page) {
    page.on('request', req => {
      const path = new URL(req.url()).pathname.replace(/^\/api\/v1\//, '')
      if (!/^(scenes\/(preview|review|apply|catalog|history|invoke)|engine\/version|nodes(\/types)?|projects\/(detail|preview|review|save|apply))$/.test(path)) return
      const event = { n: events.length + 1, sentMs: elapsed(), path, width: page.viewportSize().width }
      if (path === 'scenes/preview') event.input = summary(req.postDataJSON())
      if (path === 'scenes/apply' || path === 'scenes/review') event.input = summary(req.postDataJSON().change)
      if (path === 'engine/version') {
        const { id, version } = req.postDataJSON()
        event.graph = alias(id)
        event.version = version
      }
      events.push(event)
      pending.set(req, event)
    })
    page.on('requestfailed', req => {
      const event = pending.get(req)
      if (event) Object.assign(event, { failedMs: elapsed(), interrupted: true })
    })
    page.on('response', r => {
      const event = pending.get(r.request())
      if (!event) return
      Object.assign(event, { received: ++received, receivedMs: elapsed(), status: r.status(), requestId: r.headers()['x-request-id'] })
      if (r.status() >= 400) readings.push(r.json().then(body => { event.error = body.code }).catch(() => {}))
    })
  }
  return { watch, result: async () => { await Promise.all(readings); return events } }
}

// CI runs each complete business path once. Opt in to full, fresh databases
// for every (assembly, viewport, round) and retain the first failure as-is.
export async function exercise(browser, paths) {
  const rounds = Number(process.env.MATRESTRA_SCENE_REPLAY ?? 0)
  assert.ok(Number.isSafeInteger(rounds) && rounds >= 0)
  const tags = process.env.MATRESTRA_SCENE_PATH ? [process.env.MATRESTRA_SCENE_PATH] : Object.keys(paths)
  if (process.env.MATRESTRA_BIN) assert.equal(tags.length, 1, 'Select the matching MATRESTRA_SCENE_PATH')
  const width = process.env.MATRESTRA_SCENE_WIDTH
  const selected = width ? sizes.filter(v => v.width === Number(width)) : sizes
  assert.ok(!width || (rounds > 0 && selected.length === 1), 'Choose a replay width from 320, 390 or 1440')
  let failures = 0
  for (const tag of tags) {
    assert.ok(Object.hasOwn(paths, tag))
    for (const viewport of rounds ? selected : [phone]) {
      for (let round = 1; round <= (rounds || 1); round++) {
        const log = rounds && trace()
        let failed
        try {
          await paths[tag](viewport, log ? log.watch : () => {})
        } catch (err) {
          if (!rounds) throw err
          failed = { type: err.name, at: err.stack?.match(/(?:scenes|scene-preview|live)\.mjs:\d+/)?.[0] }
          failures++
          await Promise.all(browser.contexts().map(c => c.close()))
        }
        if (log) console.log(JSON.stringify({ schema: 2, tag, viewport, round, failed, events: await log.result() }))
      }
    }
  }
  assert.equal(failures, 0, 'scene replay failures')
}
