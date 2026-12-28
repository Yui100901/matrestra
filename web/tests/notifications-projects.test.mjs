import assert from 'node:assert/strict'
import test from 'node:test'
import { projectResultHref, projectTitle, toggleStage } from '../src/features/notifications/projectResults.ts'

const projectId = 'A'.repeat(26)
const target = 'B'.repeat(26)
const runId = 'C'.repeat(26)
const graphId = 'D'.repeat(26)
const item = { projectId, target, graphId, runId, version: 3, attemptId: target, source: 'projects', stage: 'build', kind: 'failed' }

test('project and stage changes are independent and idempotent', () => {
  const old = [{ projectId, stage: 'deploy' }, { projectId: 'another', stage: 'build' }]
  const next = toggleStage(old, projectId, 'build', true)
  assert.equal(next.length, 3)
  assert.deepEqual(toggleStage(next, projectId, 'build', true), next)
  assert.deepEqual(toggleStage(next, projectId, 'build', false), old)
  assert.deepEqual(toggleStage([{ projectId, stage: 'build' }], projectId, 'build', false), [])
})

test('task navigation binds project, version and operation and rejects substitute URLs', () => {
  const href = projectResultHref(item)
  const url = new URL(href, 'https://fixture.invalid')
  assert.equal(url.pathname, '/console/projects')
  assert.deepEqual(Object.fromEntries(url.searchParams), {
    project: projectId, tab: 'delivery', panel: 'chains', chain: graphId, run: runId, version: '3', attempt: target,
  })
  for (const bad of [{ version: 0 }, { version: 1.5 }, { version: Number.MAX_SAFE_INTEGER + 1 },
    { source: 'operations' }, { target: 'https://example.test/' }, { graphId: '' }, { projectId: '../other' },
    { runId: '' }, { stage: 'other' }, { attemptId: runId }, { stage: 'protection', service: '' },
    { stage: 'protection', service: 'db&tab=other' }]) {
    assert.equal(projectResultHref({ ...item, ...bad }), undefined)
  }
  const protection = new URL(projectResultHref({ ...item, stage: 'protection', service: 'db' }), url)
  assert.deepEqual(Object.fromEntries(protection.searchParams), {
    project: projectId, tab: 'delivery', panel: 'protection', service: 'db', protectionJob: target,
  })
  assert.equal(projectTitle(item), '构建 · 失败')
  assert.equal(projectTitle({ stage: 'rollback', kind: 'restored' }), '回滚 · 已恢复原实例')
})
