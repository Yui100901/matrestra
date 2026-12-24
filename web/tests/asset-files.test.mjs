import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { checkedAssets } from './asset-files.mjs'

const root = mkdtempSync(join(tmpdir(), 'matrestra-assets-'))
try {
  const dir = join(root, 'assets')
  mkdirSync(dir)
  writeFileSync(join(root, 'index.html'), '<script src="/assets/index-aB12_Z-c.js"></script>')
  writeFileSync(join(dir, 'index-aB12_Z-c.js'), 'import("./chunk-aB12_Z-d.js")')
  assert.throws(() => checkedAssets(root), /missing asset/)
  writeFileSync(join(dir, 'chunk-aB12_Z-d.js'), 'import "./index-aB12_Z-c.js"; const css = "assets/resource-R99DEMo_.css"')
  writeFileSync(join(dir, 'resource-R99DEMo_.css'), 'body{background:url(/assets/resource-03f58yS1.svg)}')
  writeFileSync(join(dir, 'resource-03f58yS1.svg'), '<svg/>')
  assert.deepEqual(checkedAssets(root), ['chunk-aB12_Z-d.js','index-aB12_Z-c.js','resource-03f58yS1.svg','resource-R99DEMo_.css'])
  writeFileSync(join(dir, 'chunk-EXPIRED1.js'), 'console.log("old build")')
  assert.throws(() => checkedAssets(root), /unreferenced asset/)
} finally {
  rmSync(root, { recursive: true, force: true })
}
