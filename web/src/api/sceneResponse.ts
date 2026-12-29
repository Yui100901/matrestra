export function requestNumber(value: unknown) {
  return typeof value === 'string' && /^[A-Z2-7]{26}$/.test(value) ? value : null
}

const checks = ['binding', 'template_inputs', 'template_outputs', 'flow_target', 'graph_contract'] as const

export type SceneResponse = {
  requestId: string | null
  requestIdSource: 'matched' | 'header' | 'body' | 'missing' | 'mismatch'
  validation: typeof checks[number] | null
}

// Only accept metadata from this exact, unredirected, same-origin endpoint.
// An upstream error page can retain the original header but replace the body.
export function sceneResponse(response: Response, expectedURL: string, issue?: unknown): SceneResponse {
  if (response.redirected || response.url !== expectedURL) {
    return { requestId: null, requestIdSource: 'missing', validation: null }
  }
  const header = requestNumber(response.headers.get('X-Request-ID'))
  const problem = issue && typeof issue === 'object' ? issue : {}
  const body = requestNumber('requestId' in problem ? problem.requestId : null)
  if (header && body && header !== body) {
    return { requestId: null, requestIdSource: 'mismatch', validation: null }
  }
  const matched = !!header && !!body
  const validation = matched && response.status === 400 && 'code' in problem && problem.code === 'invalid_input'
    ? checks.find(c => c === response.headers.get('X-Matrestra-Scene-Check')) ?? null : null
  return { requestId: header ?? body, requestIdSource: matched ? 'matched' : header ? 'header' : body ? 'body' : 'missing', validation }
}
