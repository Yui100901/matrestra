import assert from 'node:assert/strict'

const phone = { width: 320, height: 840 }
export const sizes = [phone, { width: 390, height: 844 }, { width: 1440, height: 900 }]

// Only synthetic scene traffic. Never record names, credentials, cookies,
// proofs, response bodies or free-form parameter values.
export function trace() {
  const ids = new Map(), pending = new Map(), readings = [], events = [], controls = []
  const start = performance.now()
  const elapsed = () => Math.round(performance.now() - start)
  const integer = v => Number.isSafeInteger(v) ? v : undefined
  const choice = (v, allowed) => allowed.includes(v) ? v : undefined
  const requestId = value => typeof value === 'string' && /^[A-Z2-7]{26}$/.test(value) ? value : undefined
  const errorCode = value => choice(value, ['invalid_input', 'permission_denied', 'authentication_required', 'conflict',
    'not_found', 'unavailable', 'internal_error', 'module_unavailable', 'invalid_request']) ?? 'other'
  let received = 0
  function alias(id) {
    if (!id) return undefined
    if (!ids.has(id)) ids.set(id, 'obj' + (ids.size + 1))
    return ids.get(id)
  }
  function summary({ action: raw, template: t, instance: v, operation: o } = {}) {
    const action = choice(raw, ['bind', 'template', 'retire', 'publish', 'disable'])
    if (t) return { action, template: alias(t.id), version: integer(t.version),
      roles: Array.isArray(t.roles) ? t.roles.map(r => [alias(r?.typeId), integer(r?.capability), integer(r?.count)]) : [] }
    if (v) return { action, template: alias(v.templateId), version: integer(v.templateVersion),
      instance: alias(v.id), revision: integer(v.revision), environment: alias(v.environment),
      bindings: Array.isArray(v.bindings) ? v.bindings.map(b => ({
        role: alias(b?.role), reference: alias(b?.reference), target: alias(b?.target), revision: integer(b?.targetRevision),
      })) : [] }
    if (o) return { action, instance: alias(o.ref?.instanceId), revision: integer(o.bindingRevision), version: integer(o.ref?.version),
      kind: choice(o.kind, ['flow', 'action', 'scene']), graph: alias(o.graphId), graphVersion: integer(o.graphVersion),
      entry: alias(o.entry), source: choice(o.source, ['API', 'APP', 'RESOURCE_EVENT']) }
    return { action }
  }
  function watch(page) {
    page.on('request', req => {
      const path = new URL(req.url()).pathname.replace(/^\/api\/v1\//, '')
      if (!/^(scenes\/(preview|review|apply|catalog|history|invoke)|engine\/version|nodes(\/types)?|projects\/detail)$/.test(path)) return
      const event = { n: events.length + 1, path, width: page.viewportSize().width, sentMs: elapsed() }
      try {
        if (path === 'scenes/preview') event.input = summary(req.postDataJSON())
        if (path === 'scenes/review' || path === 'scenes/apply') event.input = summary(req.postDataJSON()?.change)
        if (path === 'engine/version') {
          const { id, version } = req.postDataJSON()
          event.graph = alias(id)
          event.version = integer(version)
        }
      } catch { event.invalidInput = true }
      events.push(event)
      pending.set(req, event)
    })
    page.on('response', r => {
      const event = pending.get(r.request())
      if (!event) return
      Object.assign(event, { received: ++received, receivedMs: elapsed(), status: r.status(), requestId: requestId(r.headers()['x-request-id']) })
      if (r.status() >= 400) readings.push(r.json().then(body => { event.error = errorCode(body.code) }).catch(() => { event.error = 'unreadable' }))
      pending.delete(r.request())
    })
    page.on('requestfailed', req => {
      const event = pending.get(req)
      if (event) Object.assign(event, { failedMs: elapsed(), error: 'transport' })
    })
  }
  // Explicit controls are isolated API requests on fresh synthetic fixtures.
  // Never merge them into normal browser statistics or use a write endpoint.
  if (process.env.MATRESTRA_SCENE_CONTROLS === '1') watch.compare = async (page, request) => {
    const value = request.postDataJSON()
    const bind = value.action === 'bind' && value.instance?.id
    if (controls.length || !bind && value.operation?.kind !== 'flow') return
    for (const [test, expected] of [['missing', 400], ['stale', 409], ['valid', 200]]) {
      const data = structuredClone(value)
      if (test === 'missing') {
        if (bind) data.instance.bindings = []
        else data.operation.entry = ''
      }
      if (test === 'stale') {
        if (bind) data.instance.revision--
        else data.operation.ref.version--
      }
      const control = { test, after: events.length, input: summary(data), sentMs: elapsed() }
      controls.push(control)
      const r = await page.request.post(request.url(), { data, maxRedirects: 0 })
      Object.assign(control, { receivedMs: elapsed(), status: r.status(), requestId: requestId(r.headers()['x-request-id']) })
      if (r.status() !== 200) control.error = errorCode((await r.json()).code)
      assert.ok(control.requestId && control.status === expected && control.error ===
        ({ 400: 'invalid_input', 409: 'conflict' })[expected], 'scene control mismatch')
    }
  }
  return { watch, controls, result: async () => { await Promise.all(readings); return events } }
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
          if (log && log.watch.compare) assert.equal(log.controls.length, 3, 'missing control')
        } catch (err) {
          if (!rounds) throw err
          const frames = err.stack?.match(/(?:scenes|scene-preview|live)\.mjs:\d+/g) ?? []
          failed = { type: ['AssertionError', 'TimeoutError'].includes(err.name) ? err.name : 'Error',
            at: frames[0], callers: frames.slice(1, 4) }
          failures++
          await Promise.all(browser.contexts().map(c => c.close()))
        }
        if (log) console.log(JSON.stringify({ tag, viewport, round, failed, events: await log.result(),
          controls: log.watch.compare ? log.controls : undefined }))
      }
    }
  }
  assert.equal(failures, 0, 'scene replay failures')
}
