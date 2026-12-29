import type { FieldSpec, GraphNode, SceneArgument } from '../../api/generated'
import { fitsArgument, matchesPort } from './projection.ts'

// Device payloads permit up to 100 keys. Scene schemas and mappings have
// their own limit and must use public keys (scenes/domain/schema.go).
export const parameterLimit = 32
export const publicKey = (key: string) => /^[a-z][a-z0-9_]{0,47}$/.test(key) &&
  !/(password|passwd|token|secret|authorization|api_?key|credential|private_?key)$/.test(key)

// Match fields.Name. Do not trim a draft behind the user's back between
// its preview, review and application.
export function nameIssue(name: string, label: string) {
  if (!name.trim()) return '请填写' + label + '。'
  if (/^\p{White_Space}|\p{White_Space}$/u.test(name)) return label + '首尾不能有空白字符。'
  if (/\p{Cc}/u.test(name)) return label + '不能包含控制字符。'
  if ([...name].length > 80) return label + '不能超过 80 个字符。'
}

export function templateFieldIssue(fields: FieldSpec[], label: string) {
  if (fields.length > parameterLimit) return label + '最多允许 ' + parameterLimit + ' 项，请移除多余字段。'
  const invalid = fields.findIndex(f => !publicKey(f.key))
  if (invalid !== -1) return label + (invalid + 1) + '名称须以小写字母开头，只含小写字母、数字或下划线，最长 48 位，不可使用场景保留名称。'
}

// domain.EndFields narrows the public projection to this particular exit.
export function endFields(outputs: FieldSpec[], end?: GraphNode) {
  return outputs.flatMap(f => {
    const port = end?.outputs?.find(p => matchesPort(p, f))
    return port ? [{ ...f, required: f.required && port.required }] : []
  })
}

// A direct action exposes its own outputs. Flow effects do not replace
// graph outputs. Match the four checks in scenes/app.effectChecks.
export function actionOutputIssue(exposed: FieldSpec[], available: FieldSpec[]) {
  const bad = exposed.find(f => !available.some(v => v.key === f.key && v.type === f.type &&
    v.unit === f.unit && (!f.required || v.required)))
  if (bad) return '设备动作不能提供开放输出 ' + bad.key + '，请移除该字段或选择其他动作。'
}

export function defaultArguments(from: FieldSpec[], to: FieldSpec[]) {
  return to.filter(f => publicKey(f.key) && from.some(v => v.key === f.key && fitsArgument(v, f)))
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
  const targets = to.filter(f => publicKey(f.key))
  const excluded = to.filter(f => !publicKey(f.key))
  const kept: SceneArgument[] = []
  const removed: Pick<SceneArgument, 'key' | 'from'>[] = []
  for (const v of values) {
    if (targets.some(f => f.key === v.key)) kept.push(v)
    else removed.push({ key: v.key, from: v.from })
  }
  // Only mapped parameters count. An action with many optional fields
  // remains usable, including when it has optional reserved names.
  const issue = excluded.some(f => f.required) ? '必填参数使用了场景保留名称，无法映射，请选择其他动作。' :
    targets.filter(f => f.required).length > parameterLimit ? '必填参数超过 ' + parameterLimit + ' 项，无法全部映射，请选择其他动作。' :
    values.length > parameterLimit ? '每个目标最多映射 ' + parameterLimit + ' 个参数，请清除多余的选填映射。' : ''
  const fields = targets.map(field => {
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
  return { removed, kept, fields, issue, excluded }
}
