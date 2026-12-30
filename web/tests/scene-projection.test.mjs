import assert from 'node:assert/strict'
import { actionOutputIssue, checkArguments, defaultArguments, endFields, nameIssue, publicKey, templateFieldIssue } from '../src/features/scenes/arguments.ts'
import test from 'node:test'
import { fitsTemplate, graphProjectionIssue, projectionIssue, roleIssue } from '../src/features/scenes/projection.ts'

const field = { key: 'level', type: 'number', required: true, unit: '%', minimum: 0, maximum: 10, maxLength: 0 }
const template = { inputs: [field], outputs: [field] }

test('scene names and operation identifiers follow the server rules without trimming input', () => {
  const check = name => nameIssue(name, '实例名称')
  for (const name of ['甲 室', '🔆'.repeat(80)]) assert.equal(check(name), undefined)
  for (const name of [' 甲室', '甲室 ', '甲室\u00a0', '\u3000甲室']) assert.match(check(name), /首尾/)
  assert.match(check('甲\u007f室'), /控制字符/)
  assert.match(check('🔆'.repeat(81)), /80/)
  assert.match(check(' '), /请填写/)
  for (const id of ['meeting', 'local_1', 'a'.repeat(48)]) assert.ok(publicKey(id))
  for (const id of ['_bad', 'Bad-key', 'my_token', 'a'.repeat(49)]) assert.ok(!publicKey(id))
})

test('rechecks roles and actions without discarding mappings on a new template version', () => {
  const role = { key: 'lamp', count: 1, fields: ['action.dim', 'property.brightness'] }
  const effect = { role: 'lamp', action: 'dim', inputs: [{ key: 'level', from: 'level' }] }
  const direct = { kind: 'action', source: 'API', effects: [effect] }
  const flow = { ...direct, kind: 'flow' }
  const before = structuredClone(direct)
  const check = (roles, operation = direct) => roleIssue({ roles }, operation)
  assert.equal(check([role]), undefined)
  assert.match(check([{ ...role, fields: ['action.off'] }]), /不再允许/)
  assert.match(check([{ ...role, fields: ['property.brightness'] }]), /没有可用/)
  assert.match(check([{ ...role, key: 'desk' }]), /角色已失效/)
  assert.match(check([{ ...role, count: 2 }]), /没有可用/)
  assert.equal(check([{ ...role, count: 2 }], flow), undefined)
  const desk = { ...role, key: 'desk' }
  assert.equal(check([role, desk], { ...flow, effects: [effect, { ...effect, role: 'desk' }] }), undefined)
  assert.match(check([role, desk], { ...flow, effects: [effect, { ...effect, end: 'another' }] }), /重复动作/)
  assert.match(check([], flow), /移除该动作/)
  assert.equal(check([], { ...flow, effects: [] }), undefined)
  assert.match(check([role], { ...flow, effects: [{ role: 'lamp', action: '' }] }), /选择动作角色/)
  const event = { ...flow, effects: [], source: 'RESOURCE_EVENT', trigger: { role: 'lamp', field: 'property.brightness' } }
  assert.equal(check([role], event), undefined)
  assert.match(check([{ ...role, count: 2 }], event), /事件来源/)
  assert.match(check([{ ...role, fields: ['action.dim'] }], event), /事件来源/)
  assert.deepEqual(direct, before)
})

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

test('direct outputs match action contracts without imposing input range checks', () => {
  assert.equal(actionOutputIssue([], []), undefined)
  assert.equal(actionOutputIssue([field], [{ ...field, minimum: 3 }]), undefined)
  assert.equal(actionOutputIssue([{ ...field, required: false }], [field]), undefined)
  for (const change of [{ key: 'other' }, { type: 'integer' }, { unit: 'V' }, { required: false }]) {
    assert.match(actionOutputIssue([field], [{ ...field, ...change }]), /开放输出 level/)
  }
})

test('a flow needs complete child refs and current exits including cross-project pins', () => {
  const child = { end: 'end', operation: { instanceId: 'other', key: 'dim', version: 2 } }
  const ref = { instanceId: 'here', key: 'dim', version: 3 }
  const check = children => graphProjectionIssue({ children, ref }, {}, [{ id: 'end' }])
  assert.equal(check([child]), '')
  const here = { ...child, operation: { ...child.operation, instanceId: 'here' } }
  assert.match(check([here]), /同一实例/)
  assert.equal(check([{ ...here, operation: { ...here.operation, key: 'other' } }]), '')
  for (const change of [{ key: '' }, { version: 0 }, { instanceId: '' }]) {
    assert.match(check([{ ...child, operation: { ...child.operation, ...change } }]), /子操作版本/)
  }
  for (const end of ['', 'missing']) assert.match(check([{ ...child, end }]), /成功出口/)
  assert.equal(check(Array(16).fill(child)), '')
  assert.match(check(Array(17).fill(child)), /16 个/)
  const flow = { kind: 'flow', effects: [{ role: 'lamps' }], children: [child] }
  const t = { roles: [{ key: 'lamps', count: 3 }] }
  assert.equal(projectionIssue(t, { ...flow, maxExpanded: 4 }), undefined)
  assert.match(projectionIssue(t, { ...flow, maxExpanded: 3 }), /合计 4 项/)
})

test('automatic and manual argument choices require the whole source domain to fit', () => {
  const source = { ...field, maximum: 8 }
  const mapping = { key: field.key, from: field.key, literalJson: '' }
  assert.deepEqual(defaultArguments([source], [field]), [mapping])
  for (const change of [{ maximum: 11 }, { maximum: null }, { minimum: -1 }, { required: false },
    { type: 'integer' }, { unit: '' }]) {
    const from = [{ ...source, ...change }]
    assert.deepEqual(defaultArguments(from, [field]), [])
    const { fields: [checked] } = checkArguments(from, [field], [mapping])
    assert.deepEqual(checked.sources, [])
    assert.match(checked.issue, /原引用/)
    assert.deepEqual(checked.value, mapping)
  }
  const text = { key: 'style', type: 'string', maxLength: 8, choices: ['a', 'b'] }
  assert.equal(defaultArguments([{ ...text, choices: ['a'] }], [text]).length, 1)
  assert.deepEqual(defaultArguments([{ ...text, choices: ['c'] }], [text]), [])
  assert.deepEqual(defaultArguments([{ ...text, maxLength: 9 }], [text]), [])
})

test('a renamed target keeps explicit compatible mappings separate from removed parameters', () => {
  const from = [{ ...field, key: 'brightness' }]
  const old = { key: 'brightness', from: 'brightness', literalJson: '' }
  const current = { ...old, key: 'level' }
  const literal = { key: 'mode', from: '', literalJson: 'true' }
  const values = [old, current, literal]
  const original = structuredClone(values)
  const to = [field, { key: 'mode', type: 'boolean', required: true }]
  assert.deepEqual(defaultArguments(from, to), [])
  const { removed, kept, fields } = checkArguments(from, to, values)
  assert.deepEqual(removed, [{ key: old.key, from: old.from }])
  assert.deepEqual(kept, [current, literal])
  assert.deepEqual(fields[0].sources, from)
  assert.ok(fields.every(f => !f.issue))
  assert.deepEqual(values, original)
  // Removed mapping warnings may name the field but never repeat a literal.
  assert.deepEqual(checkArguments(from, [], values).removed, original.map(({ key, from }) => ({ key, from })))
  assert.match(checkArguments(from, to, [old]).fields[0].issue, /请选择/)
  assert.equal(checkArguments(from, [{ ...field, required: false }], []).fields[0].issue, '')
})

test('only matching ports on the selected exit can supply arguments', () => {
  const output = { name: field.key, kind: field.type, required: true }
  const exit = p => endFields([field], { outputs: [{ ...output, ...p }] })
  assert.deepEqual(exit({ kind: 'text' }), [])
  assert.deepEqual(exit({ name: 'elsewhere' }), [])
  assert.equal(defaultArguments(exit({}), [field]).length, 1)
  assert.deepEqual(defaultArguments(exit({ required: false }), [field]), [])
  assert.equal(defaultArguments(exit({ required: false }), [{ ...field, required: false }]).length, 1)
})

test('fixed JSON values must fit the destination without type coercion', () => {
  function accepts(target, literalJson) {
    const input = { key: 'level', from: '', literalJson }
    return !checkArguments([], [{ ...field, ...target }], [input]).fields[0].issue
  }
  const integer = { type: 'integer' }
  for (const invalid of ['', 'null', 'true', 'NaN', '1.0', '1e0', '"1"', '-1', '11', '[]']) {
    assert.equal(accepts(integer, invalid), false, invalid)
  }
  assert.ok(accepts(integer, '0') && accepts(integer, ' 10 '))
  assert.ok(accepts({}, '1e0') && !accepts({}, '1e999'))
  assert.ok(!accepts({ ...integer, maximum: null }, '9007199254740992'))
  const text = { type: 'string', maxLength: 2 }
  assert.ok(accepts(text, '""') && accepts(text, '"😀中"'))
  assert.ok(!accepts(text, '1') && !accepts(text, '"abc"'))
  assert.ok(!accepts({ ...text, choices: ['a'] }, '"b"'))
  assert.ok(!accepts({ ...text, maxLength: 4096 }, JSON.stringify('中'.repeat(1365))))
  assert.ok(accepts({ type: 'boolean' }, 'false') && !accepts({ type: 'boolean' }, '"true"'))
})

test('optional reserved device keys may be skipped but cannot be mapped or imported', () => {
  for (const key of ['password', 'passwd', 'app_token', 'clientsecret', 'authorization', 'api_key',
    'apikey', 'credential', 'private_key', 'privatekey', '1key', 'x'.repeat(49)]) {
    const target = { ...field, key }
    assert.match(templateFieldIssue([target], '输入参数'), /名称/)
    assert.deepEqual(defaultArguments([target], [target]), [])
    assert.match(checkArguments([], [target], []).issue, /必填参数/)
    const optional = { ...target, required: false }
    const mapped = defaultArguments([field], [field, optional])
    const checked = checkArguments([field], [field, optional], mapped)
    assert.equal(checked.issue, '')
    assert.deepEqual(checked.excluded, [optional])
    assert.deepEqual(checked.kept, mapped)
    assert.deepEqual(checked.fields.map(v => v.field), [field])
  }
  for (const key of ['token_count', 'auth', 'key', 'x'.repeat(48)]) {
    assert.equal(templateFieldIssue([{ ...field, key }], '输出字段'), undefined)
  }
})

test('32 is a per-target mapping limit, not a limit on available action inputs', () => {
  const targets = Array.from({ length: 100 }, (_, i) => ({ ...field, key: 'f' + i, required: false }))
  const args = targets.slice(0, 33).map(({ key }) => ({ key, from: 'level', literalJson: '' }))
  const first = targets.slice(0, 32).map(f => ({ ...f, required: true }))
  assert.equal(templateFieldIssue(first, '输入参数'), undefined)
  assert.match(templateFieldIssue([...first, targets[32]], '输出字段'), /32/)
  const accepted = checkArguments([field], [...first, ...targets.slice(32)], args.slice(0, 32))
  assert.equal(accepted.issue, '')
  assert.ok(accepted.fields.every(f => !f.issue))
  const excess = checkArguments([field], targets, args)
  assert.match(excess.issue, /最多映射 32/)
  assert.deepEqual(excess.kept, args)
  assert.match(checkArguments([], [...first, { ...targets[32], required: true }], []).issue, /必填参数超过/)
})
