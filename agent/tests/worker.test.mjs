import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const program = fileURLToPath(new URL('../dist/worker.js', import.meta.url))
const cli = ['--permission', '--no-addons', '--disable-proto=throw', '--max-old-space-size=96', program]
const ids = { version: 1, sessionId: 'turn-X', requestId: 'r_1' }
const hello = { ...ids, kind: 'hello', budgetMs: 3000 }
const prepare = { ...ids, kind: 'prepare', mode: 'diagnosis', question: '哪个步骤失败？', context: 'run-1' }
const complete = { ...ids, kind: 'complete', content: '  第 1 步超时  ' }
const line = frame => JSON.stringify(frame) + '\n'
const lines = (...frames) => frames.map(line).join('')
function run(input, args = ['--stdio']) {
  const result = spawnSync(process.execPath, [...cli, ...args], { input, timeout: 6000, encoding: 'utf8', env: {} })
  if (result.error) throw result.error
  assert.equal(result.signal, null)
  return result
}

test('a request in two chunks keeps UTF-8 and statement boundaries intact', async t => {
  const child = spawn(process.execPath, [...cli, '--stdio'], { env: {} })
  const close = once(child, 'close')
  t.after(() => child.kill())
  const reader = createInterface({ input: child.stdout })[Symbol.asyncIterator]()
  const next = async () => JSON.parse((await reader.next()).value)
  child.stdin.write(line(hello))
  assert.deepEqual(await next(), { ...ids, kind: 'ready' })
  const bytes = Buffer.from(line(prepare))
  const split = bytes.indexOf('哪') + 1
  child.stdin.write(bytes.subarray(0, split))
  child.stdin.write(bytes.subarray(split))
  const req = await next()
  assert.equal(req.kind, 'request')
  assert.match(req.system, /人工核对/)
  assert.deepEqual(JSON.parse(req.user), { question: prepare.question, context: prepare.context })
  child.stdin.write(line(complete))
  assert.deepEqual(await next(), { ...ids, kind: 'result', text: '第 1 步超时' })
  assert.deepEqual(await close, [0, null])
})

test('draft keeps original JSON for validation and never emits a tool request', () => {
  const content = '{ "title": "仅部署", "steps": [] }'
  const out = run(lines(hello, { ...prepare, mode: 'draft' }, { ...complete, content }))
  assert.equal(out.status, 0)
  assert.equal(out.stderr, '')
  const frames = out.stdout.trim().split('\n').map(s => JSON.parse(s))
  assert.deepEqual(frames.map(f => f.kind), ['ready', 'request', 'result'])
  assert.deepEqual(frames[2], { ...ids, kind: 'result', draft: content })
})

test('only stdio, one negotiated version and identical correlation IDs are valid', () => {
  assert.equal(run('', []).status, 64)
  assert.equal(run('', ['--ipc']).status, 64)
  for (const input of [
    lines({ ...hello, version: 2 }), lines({ ...hello, budgetMs: 0 }),
    lines({ ...hello, requestId: 'a\nb' }), lines(hello, { ...prepare, requestId: 'other' }),
    lines(hello, { ...prepare, sessionId: 'other' }), lines(hello, hello),
    lines(hello, complete), lines(prepare), lines(hello, prepare, prepare),
    lines(hello, { ...prepare, mode: 'tool' }),
    lines(hello, { ...prepare, token: 'DO-NOT-ECHO' }),
    lines(hello, { ...prepare, question: '问'.repeat(5462) }),
    lines(hello, prepare, { ...complete, content: '' }),
    lines(hello, { ...prepare, mode: 'draft' }, complete),
    line(hello).replace('"version":', '"version":2,"version":'),
    lines(hello) + '{"DO-NOT-ECHO":',
    '{"DO-NOT-ECHO":true}\n', Buffer.from([255, 10])
  ]) {
    const out = run(input)
    assert.equal(out.status, 65)
    assert.doesNotMatch(out.stdout + out.stderr, /DO-NOT-ECHO|Error:|\.js:/)
    assert.equal(out.stderr, 'agent protocol failure\n')
  }
})

test('limit applies before a newline or JSON decoding', async t => {
  const child = spawn(process.execPath, [...cli, '--stdio'], { env: {} })
  const close = once(child, 'close')
  t.after(() => child.kill())
  child.stdin.write(' '.repeat((1 << 20) + 1))
  assert.deepEqual(await close, [65, null])
})

test('explicit cancel and absolute budget stop a waiting process without closing stdin', async t => {
  for (const before of [[hello], [hello, prepare]]) {
    const out = run(lines(...before, { ...ids, kind: 'cancel' }))
    assert.equal(out.status, 0)
    assert.deepEqual(JSON.parse(out.stdout.trim().split('\n').at(-1)), { ...ids, kind: 'cancelled' })
  }
  const child = spawn(process.execPath, [...cli, '--stdio'], { env: {} })
  t.after(() => child.kill())
  const close = once(child, 'close')
  child.stdin.write(lines({ ...hello, budgetMs: 50 }, prepare))
  assert.deepEqual(await close, [75, null])
})
