// Opt-in product pilot. Noetic Atlas is supplied by the operator. This module
// never starts a listener or opens an existing database or personal question bank.
import assert from 'node:assert/strict'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const features = [
  { key: 'quality.overview', label: '查看质量概览', capability: 1, access: 'free' },
  { key: 'quality.scan', label: '扫描题库质量', capability: 1, access: 'licensed', entitlement: 'pro', seatMode: 'seat' },
]
const [overview, scan] = features.map(({ key, capability }) => ({ key, capability }))

export async function atlas(root, call) {
  const load = name => import(pathToFileURL(join(root, 'dist/server', name)))
  const { buildApp } = await load('index.js')
  const { questionSchema } = await load('core/validation.js')
  const app = await buildApp({
    databasePath: ':memory:', seedPath: '', dailyPushScheduler: false,
    onStore(store) {
      const now = new Date().toISOString()
      store.put('domains', 'demo', { id: 'demo', name: '模拟题库', description: '', sortOrder: 0 })
      store.put('categories', 'cat', { id: 'cat', name: '基础', domainId: 'demo', description: '', parentId: null, sortOrder: 0 })
      const q = questionSchema.parse({ id: 'Q1', title: '单位换算', type: 'single_choice', stemMarkdown: '每分钟有多少秒？',
        options: [{ key: 'A', text: '60' }, { key: 'B', text: '60' }], correctAnswers: ['A'],
        answerMarkdown: 'A', explanationMarkdown: '每分钟 60 秒。', categoryIds: ['cat'], status: 'published', createdAt: now, updatedAt: now })
      store.put('questions', q.id, q)
    },
  })
  // The only entry to the in-process product is this adapter. A stale initial
  // grant cannot be reused for a later batch of an already-created scan.
  let dispatched = 0
  async function invoke(feature, path, payload) {
    const decision = await call(feature === overview ? 'authorizeFree' : 'authorize', { feature }, null)
    if (decision.code !== 'ok') return { code: decision.code }
    dispatched++
    const res = await app.inject({ method: payload ? 'POST' : 'GET', url: '/api/content-quality/' + path, payload })
    assert.equal(res.statusCode, path === 'scans' ? 201 : 200)
    return { code: 'ok', data: res.json() }
  }
  return {
    close: () => app.close(),
    dispatched: () => dispatched,
    overview: () => invoke(overview, 'overview'),
    start: () => invoke(scan, 'scans', {}),
    process: id => invoke(scan, 'scans/' + encodeURIComponent(id) + '/process', { batchSize: 1 }),
  }
}
