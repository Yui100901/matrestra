// Public wire fixtures only. No application server or Go implementation is
// loaded. The throwaway signing key is never serialized.
import assert from 'node:assert/strict'
import { generateKeyPairSync, sign, verify, createPublicKey } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'

const vectors = new URL('../testdata/device-v1.json', import.meta.url)
const encode = value => Buffer.from(JSON.stringify(value)).toString('base64url')
const decode = value => JSON.parse(Buffer.from(value, 'base64url'))

if (process.argv.includes('--generate')) {
  const { publicKey, privateKey } = generateKeyPairSync('ed25519')
  const header = { alg: 'EdDSA', kid: 'device.synthetic-node-000000001', typ: 'matrestra-device-v1+jws' }
  const payload = { version: 1, id: 'message-00000000001', correlation: 'correlate-000000001',
    issuedAt: 1780000000000, expiresAt: 1780000060000, operation: 'probe',
    capability: 1, keyVersion: 1, generation: 0, body: {} }
  const input = encode(header) + '.' + encode(payload)
  const packet = input + '.' + sign(null, Buffer.from(input), privateKey).toString('base64url')
  writeFileSync(vectors, JSON.stringify({ publicKey: publicKey.export({ format: 'jwk' }).x,
    header, payload, packet }, null, 2) + '\n')
}

const v = JSON.parse(readFileSync(vectors))
const [header, payload, signature] = v.packet.split('.')
assert.deepEqual(decode(header), v.header)
assert.deepEqual(decode(payload), v.payload)
assert.equal(v.header.alg, 'EdDSA')
assert.equal(v.header.typ, 'matrestra-device-v1+jws')
const key = createPublicKey({ key: { kty: 'OKP', crv: 'Ed25519', x: v.publicKey }, format: 'jwk' })
const check = input => verify(null, Buffer.from(input), key, Buffer.from(signature, 'base64url'))
assert.ok(check(header + '.' + payload))
assert.ok(!check(header + '.' + encode({ ...v.payload, generation: 1 })))
console.log('Device v1 public probe fixture verified with Node.js crypto')
