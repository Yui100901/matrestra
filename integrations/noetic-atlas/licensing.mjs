// Attach to the product's Fastify instance before ready() or listen().
// The control methods belong to trusted installation code, never to a route.
export const features = [
  { key: 'quality.overview', label: '查看质量概览', capability: 1, access: 'free' },
  { key: 'quality.scan', label: '扫描题库质量', capability: 1, access: 'licensed', entitlement: 'pro', seatMode: 'seat' },
]
const prefix = '/api/content-quality/'
const [overview, scan] = features.map(({ key, capability }) => Object.freeze({ key, capability }))
const denied = new Set(['business_denied', 'seat_quota', 'binding_quota', 'authentication_denied'])

function rejection(code) {
  const refused = denied.has(code)
  return Object.assign(new Error(refused ? '当前安装无权使用此功能' : '暂时无法核验许可'), {
    statusCode: refused ? 403 : 503, code: refused ? 'LICENSE_DENIED' : 'LICENSE_UNAVAILABLE',
  })
}

export function attachLicensing(app, terminal) {
  if (typeof terminal?.call !== 'function' || typeof terminal.close !== 'function' ||
    !app.hasRoute({ method: 'GET', url: prefix + 'overview' }) ||
    !app.hasRoute({ method: 'POST', url: prefix + 'scans' }) ||
    !app.hasRoute({ method: 'POST', url: prefix + 'scans/:id/process' })) {
    throw new Error('Missing quality routes or license terminal')
  }
  let timer, closing, pending = 0, tail = Promise.resolve()
  // The SDK uses one ordered channel per installation. Keep the queue
  // bounded and never turn a transport failure into a cached grant.
  function serial(work, control = false) {
    if (closing || (!control && pending >= 16)) return Promise.resolve('unavailable')
    pending++
    const result = tail.then(() => closing ? 'unavailable' : work())
      .catch(() => 'unavailable').finally(() => { pending-- })
    tail = result
    return result
  }
  async function call(op, fields) {
    const reply = await terminal.call(op, fields)
    if (!reply || typeof reply.code !== 'string') return 'unavailable'
    if (reply.code !== 'ok') return reply.code
    if (op === 'enroll' && reply.state !== 'active') return 'unavailable'
    if (op === 'heartbeat' && (!Number.isSafeInteger(reply.seatUntil) || reply.seatUntil <= Date.now())) return 'unavailable'
    if (op === 'authorize' || op === 'authorizeFree') {
      if (!Number.isSafeInteger(reply.idleUntil) || reply.idleUntil <= Date.now()) return 'unavailable'
    }
    return 'ok'
  }
  function pause() {
    clearInterval(timer)
    timer = undefined
  }
  async function heartbeat() {
    let code = 'unavailable'
    try {
      code = await call('heartbeat')
      return code
    } finally {
      // Reacquisition after failure is an explicit control operation.
      if (code !== 'ok') pause()
    }
  }
  function acquire() {
    return serial(async () => {
      pause()
      const code = await heartbeat()
      if (code === 'ok' && !closing) {
        timer = setInterval(() => {
          const current = timer
          void serial(() => timer === current ? heartbeat() : 'unavailable', true)
        }, 60000)
        timer.unref()
      }
      return code
    }, true)
  }
  async function requireAccess(free) {
    const code = await serial(() => call(free ? 'authorizeFree' : 'authorize', { feature: free ? overview : scan }))
    if (closing || code !== 'ok') throw rejection(code)
  }
  // Use the router's matched template. Only the overview read is free.
  // Check after parsing, immediately before dispatch, including continuations.
  app.addHook('preHandler', async (request, reply) => {
    const route = request.routeOptions.url
    if (!route?.startsWith(prefix) && route !== prefix.slice(0, -1)) return
    const free = route === prefix + 'overview' && (request.method === 'GET' || request.method === 'HEAD')
    try { await requireAccess(free) }
    catch (error) {
      return reply.code(error.statusCode).send({ error: { code: error.code, message: error.message } })
    }
  })
  function close() {
    if (!closing) {
      pause()
      closing = tail.then(async () => {
        try { await call('disconnect') } catch { /* the center expires an unreachable lease */ }
        finally { await terminal.close() }
      })
    }
    return closing
  }
  app.addHook('onClose', close)
  return Object.freeze({
    enroll: enrollment => serial(() => call('enroll', { enrollment }), true),
    connect: () => serial(() => {
      // Connect replaces the session. Its first seat needs an explicit
      // acquire, even if a tick from the old session is already queued.
      pause()
      return call('connect')
    }, true),
    renew: () => serial(() => call('renew'), true),
    activate: (key, requestId) => serial(() => {
      pause()
      return call('activate', { key, requestId })
    }, true),
    acquire,
    disconnect: () => serial(() => {
      pause()
      return call('disconnect')
    }, true),
    // For non-HTTP workers, invoke once per batch, never once per whole job.
    async runScan(processBatch) {
      await requireAccess(false)
      return processBatch()
    },
    close,
  })
}
