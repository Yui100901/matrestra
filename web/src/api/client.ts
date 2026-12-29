import type { Requests, Responses, Problem } from './generated'
import { endpoints } from './routes'
import { requestWithReadRecovery } from './readRecovery'
import { sceneResponse, type SceneResponse } from './sceneResponse'

const descriptions: Record<string, string> = {
  not_installed: '本安装包未提供该功能',
  invalid_input: '请检查输入内容和长度',
  invalid_request: '请检查请求字段',
  authentication_required: '登录已失效，请重新登录',
  permission_denied: '当前账号无权执行此操作',
  setup_unavailable: '引导码无效、已过期或初始化已经完成',
  secure_transport_required: '请通过 HTTPS 安全连接访问',
  action_pending_check: '该设备有结果不明的动作，请先到操作记录核对原操作',
  conflict: '标识已占用或内容已被修改，请重新核对',
  space_stopped: '空间已停写，请刷新查看当前状态。已发出的操作请先核对回执。',
  last_administrator: '须保留至少一位长期有效的管理员',
  executor_platform: '未找到匹配的执行器，请核对目标机系统、CPU 架构和控制端安装包。',
  executor_start: '执行器校验或启动失败，请检查目标机基础命令和临时目录执行权限。',
  storage_busy: '存储暂时繁忙。请稍后刷新，已提交的操作请先核对结果',
  retry_later: '请求过于频繁，请稍后重试',
  configuration_impact_unavailable: '无法核对受影响的配置，本次变更未生效。请稍后重新预检。',
  refresh_impact: '预检已过期或影响发生变化，请重新预览',
  backup_invalid: '备份校验未通过，请检查备份完整性、关联文件和本机密钥',
  backup_modules: '模块或迁移记录不匹配，请用对应安装包进行离线备份或校验',
}

export class Failure extends Error {
  readonly code: string
  constructor(readonly status: number, readonly issue: Problem, readonly scene?: SceneResponse) {
    super((descriptions[issue.code] ?? (status >= 500 ? '服务接口暂不可用' : '请求失败，请稍后重试')) +
      (issue.requestId ? ' · ' + issue.requestId : ''))
    this.code = issue.code
  }
}

export function reason(err: unknown) {
  return err instanceof Failure ? err.message : '连接失败，请检查网络后重试'
}

// Every request belongs to one view of one space. Aborting invalidates even
// responses that arrived just before the old view was discarded.
export class Client {
  private readonly controller = new AbortController()
  get signal() { return this.controller.signal }
  constructor(private readonly space?: string, private readonly expire?: () => void) {}
  dispose() { this.controller.abort() }

  async call<K extends keyof Requests>(key: K, input: Requests[K], id?: string, cancel?: AbortSignal,
    onPreview?: (requestId: string | null) => void): Promise<Responses[K]> {
    const endpoint = endpoints[key]
    if (!endpoint) throw new Failure(404, { code: 'not_installed', requestId: '' })
    const path = endpoint.path.replace('{id}', encodeURIComponent(id ?? ''))
    const headers = new Headers()
    if (this.space) headers.set('X-Matrestra-Space', this.space)
    let body: Blob | string | undefined
    if (key === 'imageArchiveUpload' || key === 'imageBundleUpload') {
      const upload = input as Requests['imageArchiveUpload']
      headers.set('X-Matrestra-Target', JSON.stringify(upload.target))
      headers.set('Content-Type', 'application/x-tar')
      body = upload.file
    } else if (input !== undefined) {
      headers.set('Content-Type', 'application/json')
      body = JSON.stringify(input)
    }
    const signal = cancel ? AbortSignal.any([this.signal, cancel]) : this.signal
    const response = await requestWithReadRecovery(path, {
      method: endpoint.method, credentials: 'same-origin', cache: 'no-store', redirect: 'error',
      signal, headers, body,
    })
    if ((key === 'imageArchiveDownload' || key === 'imageBundleDownload' || key === 'instanceBackupDownload') && response.ok) {
      const gzip = key === 'instanceBackupDownload' || key === 'imageBundleDownload' && (input as Requests['imageBundleDownload']).gzip
      if (response.headers.get('Content-Type') !== (gzip ? 'application/gzip' : 'application/x-tar')) throw new Error('archive type')
      const archive = await response.blob()
      signal.throwIfAborted()
      return archive as Responses[K]
    }
    // An upstream proxy may send HTML or an empty body on an outage.
    // Preserve the HTTP status, especially an expired session.
    const result = await response.json().catch(err => {
      if (response.ok) throw err
      return { code: response.status === 401 ? 'authentication_required' : 'unavailable' }
    })
    signal.throwIfAborted()
    if (!response.ok) {
      if (response.status === 401) this.expire?.()
      if (key === 'scenePreview' || key === 'sceneReview') {
        const scene = sceneResponse(response, new URL(path, window.location.origin).href, result)
        const code = typeof result?.code === 'string' && (Object.hasOwn(descriptions, result.code) ||
          ['not_found', 'module_unavailable', 'internal_error'].includes(result.code)) ? result.code : 'unavailable'
        throw new Failure(response.status, { code, requestId: scene.requestId ?? '' }, scene)
      }
      throw new Failure(response.status, result ?? { code: 'unavailable' })
    }
    if (key === 'scenePreview' && onPreview) {
      onPreview(sceneResponse(response, new URL(path, window.location.origin).href).requestId)
    }
    return result as Responses[K]
  }
}
