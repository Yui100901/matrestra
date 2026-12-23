// Standalone v1 messages for the isolated test host.
import { sign } from 'node:crypto'
import { request as post } from 'node:https'
import { secret } from './live.mjs'

const encode = v => Buffer.from(JSON.stringify(v)).toString('base64url')
export function envelope(privateKey, kid, operation, body, fields = {}) {
  const now = Date.now()
  const header = { typ: 'matrestra-device-v1+jws', alg: 'EdDSA', kid }
  const payload = { version: 1, operation, id: secret(), correlation: secret(), capability: 1, keyVersion: 1,
    issuedAt: now, expiresAt: now + 60000, generation: 0, body, ...fields }
  const signed = encode(header) + '.' + encode(payload)
  return { id: payload.id, packet: signed + '.' + sign(null, Buffer.from(signed), privateKey).toString('base64url') }
}

export function exchange({ origin, ca }, packet, options = {}) {
  return new Promise((resolve, reject) => {
    const r = post(origin + '/device/v1/exchange', {
      agent: false, method: 'POST', ca, minVersion: 'TLSv1.3', timeout: 10000,
      headers: { 'Content-Type': 'application/jose' }, ...options,
    }, response => {
      const trusted = response.socket.authorized && response.socket.getProtocol() === 'TLSv1.3'
      const chunks = []
      response.on('data', chunk => chunks.push(chunk))
      response.once('end', () => resolve({ response, trusted, data: Buffer.concat(chunks) }))
      response.once('error', reject)
    })
    r.once('timeout', () => r.destroy(new Error('device timeout')))
    r.once('error', reject)
    r.end(packet)
  })
}
