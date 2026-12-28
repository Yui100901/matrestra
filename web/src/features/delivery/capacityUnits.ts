export const byteUnits = { B: 0, MiB: 20, GiB: 30 }
export type ByteUnit = keyof typeof byteUnits

// Empty means not measured. Invalid inputs must never silently round to bytes.
export function parseBytes(text: string, unit: ByteUnit): string | null {
  if (!text) return ''
  if (!/^\d+(?:\.\d+)?$/.test(text)) return null
  const [integer, digits = ''] = text.split('.')
  const fraction = digits.replace(/0+$/, '')
  const bits = byteUnits[unit]
  if (fraction.length > bits) return null
  const scale = 10n ** BigInt(fraction.length)
  const numerator = BigInt(integer! + fraction) << BigInt(bits)
  return numerator % scale ? null : String(numerator / scale)
}

export function displayBytes(bytes: string, unit: ByteUnit): string {
  if (!bytes || unit === 'B') return bytes
  const n = BigInt(bytes)
  const bits = BigInt(byteUnits[unit])
  const divisor = 1n << bits
  // 2^-bits has a terminating decimal representation with at most bits digits.
  const fraction = String(n % divisor * 5n ** bits).padStart(Number(bits), '0').replace(/0+$/, '')
  return String(n / divisor) + (fraction ? '.' + fraction : '')
}
