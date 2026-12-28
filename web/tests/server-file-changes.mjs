import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fileProblem, iniError, lineChanges, matchesFilePreview, validRelativePath } from '../src/features/ops/fileChanges.ts'

test('server file paths follow the controlled relative path policy', () => {
  assert.ok(validRelativePath('settings/default.ini'))
  assert.ok(validRelativePath('A-1/x_2.cnf'))
  for (const path of ['', '/etc/passwd', 'app//file', 'app/../other', './test', 'sub/.env',
    'a'.repeat(81), 'sub/'.repeat(52) + 'file', 'app\\file', 'app/\n']) {
    assert.equal(validRelativePath(path), false)
  }
})

test('INI checks sections and duplicate keys without copying contents to errors', () => {
  assert.equal(iniError('; note\r\n[http]\r\nport=8080\r\n[server]\r\nport: 443'), '')
  assert.match(iniError('[x]\nport=abc\nport=xyz'), /第 3 行与第 2 行/)
  assert.match(iniError('[x\nport=abc'), /第 1 行/)
  assert.doesNotMatch(iniError('private-value'), /private-value/)
  assert.ok(iniError('# comment\n\n'))
})

test('write validation and confirmation remain bound to the chosen receipt and targets', () => {
  assert.equal(fileProblem('{"enabled":true}', 'JSON'), '')
  assert.ok(fileProblem('{"enabled":}', 'JSON'))
  assert.ok(fileProblem('a=1\na:2', 'INI'))
  assert.ok(fileProblem('x', 'unknown'))
  const fileSource = { mode: 'retry', path: 'app/config', run: { id: 'origin', revision: 4 } }
  const definition = { kind: 'write', content: 'mode=yes', path: fileSource.path, nodes: ['a'], validation: 'INI' }
  const request = { fileSource, definition }
  const preview = { action: 'run', definition, fileSource, requiresConfirmation: true, targets: [{ node: 'a', before: 'a'.repeat(64), sourceDigest: 'b'.repeat(64) }] }
  assert.ok(matchesFilePreview(request, preview))
  for (const changed of [{ requiresConfirmation: false }, { fileSource: undefined },
    { fileSource: { ...fileSource, run: { id: 'origin', revision: 5 } } },
    { definition: { ...definition, validation: undefined } }, { targets: [] },
    { targets: [{ ...preview.targets[0], before: 'invalid' }] }, { targets: [{ ...preview.targets[0], node: 'other' }] }]) {
    assert.ok(!matchesFilePreview(request, { ...preview, ...changed }))
  }
  const reload = { ...fileSource, mode: 'reload' }
  assert.ok(!matchesFilePreview({ ...request, fileSource: reload }, { ...preview, fileSource: reload }))
})

test('configuration line numbers do not cascade after insertion or removal', () => {
  assert.deepEqual(lineChanges('A\nB\nC', 'A\nX\nB\nC'), { removed: 0, added: 1, lines: ['+ 2 │ X'], grouped: false })
  assert.deepEqual(lineChanges('A\nX\nB\nC', 'A\nB\nC!').lines, ['− 2 │ X', '− 4 │ C', '+ 3 │ C!'])
  assert.deepEqual(lineChanges('', 'A').lines, ['+ 1 │ A'])
  assert.deepEqual(lineChanges('A', 'A\n').lines, ['+ 2 │ '])
  assert.equal(lineChanges('A\n'.repeat(8000), 'B\n'.repeat(8000)).grouped, true)
  const large = lineChanges('A\n'.repeat(8000), 'B\n'.repeat(8000))
  assert.equal(large.lines.length, 60)
  assert.equal(large.lines[30], '+ 1 │ B')
  assert.match(lineChanges('A', 'B'.repeat(5000)).lines.at(-1), /本行已截断/)
  assert.deepEqual(lineChanges('a\r\n', 'a\n').lines, ['− 1 │ a␍', '+ 1 │ a'])
})
