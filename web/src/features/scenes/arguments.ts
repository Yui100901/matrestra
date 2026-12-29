import type { FieldSpec, GraphNode, SceneArgument } from '../../api/generated'
import { fitsArgument, matchesPort } from './projection.ts'

// domain.EndFields narrows the public projection to this particular exit.
export function endFields(outputs: FieldSpec[], end?: GraphNode) {
  return outputs.flatMap(f => {
    const port = end?.outputs?.find(p => matchesPort(p, f))
    return port ? [{ ...f, required: f.required && port.required }] : []
  })
}

export function defaultArguments(from: FieldSpec[], to: FieldSpec[]) {
  return to.filter(f => from.some(v => v.key === f.key && fitsArgument(v, f)))
    .map(f => ({ key: f.key, from: f.key, literalJson: '' }))
}

// A retained literal is JSON, including quotes for text. In particular,
// switching the target from integer to string must not silently coerce it.
function validLiteral(f: FieldSpec, raw: string, v: unknown) {
  if (!raw || new TextEncoder().encode(raw).length > 4096) return false
  if (f.type === 'boolean') return typeof v === 'boolean'
  if (f.type === 'string') return typeof v === 'string' && [...v].length <= f.maxLength &&
    (!f.choices?.length || f.choices.includes(v))
  // fields.Values decodes integer tokens with json.Number.Int64.
  if (f.type === 'integer' && (!Number.isSafeInteger(v) || !/^-?\d+$/.test(raw.trim()))) return false
  return typeof v === 'number' && Number.isFinite(v) &&
    (f.minimum == null || v >= f.minimum) && (f.maximum == null || v <= f.maximum)
}

export function checkArguments(from: FieldSpec[], to: FieldSpec[], values: SceneArgument[]) {
  const removed = values.filter(v => !to.some(f => f.key === v.key))
  const fields = to.map(field => {
    const value = values.find(v => v.key === field.key)
    const sources = from.filter(v => fitsArgument(v, field))
    let issue = '', literal = value?.literalJson ?? ''
    if (!value) {
      if (field.required) issue = '请选择 ' + field.key + ' 的取值方式。'
    } else if (value.from) {
      if (!sources.some(v => v.key === value.from)) issue = '原引用 ' + value.from + ' 已不可用，请重新选择取值方式。'
    } else {
      let decoded: unknown
      try { decoded = JSON.parse(literal) } catch { /* Keep incomplete edits visible. */ }
      if (!validLiteral(field, literal, decoded)) issue = '请按当前参数要求填写 ' + field.key + ' 的固定值。'
      if (field.type === 'string' && typeof decoded === 'string') literal = decoded
    }
    return { field, value, sources, issue, literal }
  })
  return { removed, kept: values.filter(v => !removed.includes(v)), fields }
}
