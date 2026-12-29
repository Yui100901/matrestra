import assert from 'node:assert/strict'
import { EventEmitter } from 'node:events'
import { failureLocation, trace } from './scene-replay.mjs'

// Exercise the postmortem format even when the normal browser path has no
// failures. Supply unexpected types, not only valid fields with sensitive values.
const page = Object.assign(new EventEmitter(), { viewportSize: () => ({ width: 320 }) })
const log = trace()
log.watch(page)
const secret = 'never-print-this'
function send(data) {
  const req = { url: () => 'http://localhost/api/v1/scenes/preview?q=' + secret, postDataJSON: () => data }
  page.emit('request', req)
  return req
}
function respond(data, code, id) {
  const req = send(data)
  page.emit('response', { request: () => req, status: () => 400, headers: () => ({ 'x-request-id': id }),
    json: async () => ({ code, detail: secret }) })
}
respond({ action: 'bind', password: secret, instance: { id: secret, templateId: secret, templateVersion: 3,
  revision: 2, bindings: [{ role: secret, target: secret, reference: secret, targetRevision: 7 }] } },
'invalid_input', 'Z'.repeat(26))
respond({ action: secret, operation: { ref: { instanceId: secret, version: secret }, bindingRevision: secret,
  kind: secret, graphId: secret, graphVersion: secret, entry: secret, source: secret } }, secret, secret)
respond({ action: 'template', template: { id: secret, version: secret, roles: [{ typeId: secret, capability: secret, count: secret }] } },
  { code: secret }, ['A'.repeat(26), secret])
page.emit('requestfailed', send(null))
const logData = JSON.stringify(await log.result())
assert.ok(!logData.includes(secret), 'unexpected free-form field in scene replay log')
const [first, second, third, fourth] = JSON.parse(logData)
assert.equal(first.input.revision, 2)
assert.equal(first.input.bindings[0].revision, 7)
assert.equal(first.requestId, 'Z'.repeat(26))
assert.equal(first.error, 'invalid_input')
assert.equal(first.input.instance, second.input.instance)
assert.equal(second.error, 'other')
assert.equal(second.requestId, undefined)
assert.equal(third.requestId, undefined)
assert.equal(fourth.error, 'transport')
assert.equal(fourth.invalidInput, true)

const failure = failureLocation({ message: 'Host stopped during startup', code: 'EADDRINUSE', name: secret,
  stack: secret + '/runtime.mjs:138:47\n' + secret + '/scenes.mjs:282:3' })
assert.deepEqual(failure, { type: 'Error', code: 'EADDRINUSE', host: 'startup', at: 'runtime.mjs:138', callers: ['scenes.mjs:282'] })
assert.ok(!JSON.stringify(failureLocation({ name: secret, code: secret, message: secret, stack: secret })).includes(secret))
