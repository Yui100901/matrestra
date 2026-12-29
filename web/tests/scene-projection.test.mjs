import assert from 'node:assert/strict'
import test from 'node:test'
import { fitsTemplate, graphProjectionIssue, projectionIssue } from '../src/features/scenes/projection.ts'

const field = { key: 'level', type: 'number', required: true, unit: '%', minimum: 0, maximum: 10, maxLength: 0 }
const template = { inputs: [field], outputs: [field] }

test('a compatible template revision preserves a narrower projection', () => {
  assert.ok(fitsTemplate(field, [{ ...field, minimum: null, maximum: 100, required: false }]))
  for (const change of [{ key: 'other' }, { type: 'integer' }, { unit: '' }, { minimum: 1 }, { maximum: 9 }]) {
    assert.ok(!fitsTemplate(field, [{ ...field, ...change }]))
  }
  for (const change of [{ minimum: null }, { maximum: undefined }, { required: false }]) {
    assert.ok(!fitsTemplate({ ...field, ...change }, [field]))
  }
  const text = { key: 'mode', type: 'string', maxLength: 8, choices: ['low', 'high'] }
  assert.ok(fitsTemplate({ ...text, choices: ['low'] }, [text]))
  for (const change of [{ maxLength: 9 }, { choices: [] }, { choices: ['low', 'mid'] }]) {
    assert.ok(!fitsTemplate({ ...text, ...change }, [text]))
  }
})

test('removing one field leaves valid mappings intact and flags unresolved references', () => {
  const mapped = { inputs: [{ key: 'value', from: 'level' }, { key: 'literal', literalJson: '1' }] }
  for (const [kind, list, selected] of [['action', 'effects', 'inputs'], ['flow', 'effects', 'outputs'], ['flow', 'children', 'outputs']]) {
    const operation = { kind, [list]: [mapped], [selected]: [field] }
    const original = structuredClone(operation)
    assert.equal(projectionIssue(template, operation), undefined)
    assert.match(projectionIssue({ ...template, [selected]: [] }, operation), /模板字段/)
    assert.match(projectionIssue({ ...template, [selected]: [{ ...field, type: 'integer' }] }, operation), /模板字段/)
    assert.match(projectionIssue(template, { ...operation, [selected]: [] }), /参数仍引用/)
    assert.deepEqual(operation, original)
  }
})

test('the selected graph validates defaults, input sources, choices and matching outputs', () => {
  const port = { name: 'level', kind: 'number', required: true }
  const check = (operation, change, outputs) => graphProjectionIssue({ source: 'API', ...operation },
    { parameters: [{ ...port, ...change }] }, [{}, { outputs }])
  assert.match(check({}), /必填输入/)
  assert.equal(check({}, { default: '0' }), '')
  assert.equal(check({}, { setting: {} }), '')
  assert.equal(check(template, { overrides: ['API'] }, [port]), '')
  for (const change of [{ kind: 'boolean' }, { overrides: ['APP'] }, { setting: {} }]) {
    assert.match(check(template, change, [port]), /开放输入/)
  }
  assert.match(check(template, {}, [{ ...port, kind: 'text' }]), /开放输出/)
  const operation = { inputs: [{ key: 'level', required: true, type: 'string', choices: ['a'] }] }
  assert.equal(check(operation, { kind: 'text' }), '')
  assert.equal(check(operation, { kind: 'select', options: ['a', 'b'] }), '')
  assert.match(check(operation, { kind: 'select', options: ['b'] }), /开放输入/)
})
