import assert from 'node:assert/strict'
import { createHmac } from 'node:crypto'

// Independent RFC 6238 test client for the temporary account only.
export function authenticatorCode(seed) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  assert.ok(/^[A-Z2-7]{32}$/.test(seed), 'unexpected enrollment format')
  const bits = Array.from(seed, char => alphabet.indexOf(char).toString(2).padStart(5, '0')).join('')
  const key = Buffer.from(bits.match(/.{8}/g).map(group => parseInt(group, 2)))
  const timestamp = Buffer.alloc(8)
  timestamp.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)))
  const mac = createHmac('sha1', key).update(timestamp).digest()
  return String((mac.readUInt32BE(mac[19] & 15) & 0x7fffffff) % 1000000).padStart(6, '0')
}
