import assert from 'node:assert/strict'
import { test } from 'node:test'
import { iniError, lineChanges, validRelativePath } from '../src/features/ops/fileChanges.ts'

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
