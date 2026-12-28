// A busy SQLite writer can briefly block the first list read after saving.
// Only repeat a GET rejected by this server for storage contention. A failed
// write, even one without a response, must be reconciled by the caller.
export async function requestWithReadRecovery(path: string, init: RequestInit & { signal: AbortSignal }, send = fetch) {
  for (let attempt = 0; ; attempt++) {
    init.signal.throwIfAborted()
    const response = await send(path, init)
    if (init.method !== 'GET' || response.status !== 503 || attempt >= 2) return response
    const problem = await response.clone().json().catch(() => undefined)
    if (problem?.code !== 'storage_busy') return response
    await new Promise(resolve => setTimeout(resolve, attempt === 0 ? 180 : 500))
  }
}
