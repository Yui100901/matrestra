import type { OpsResult } from '../../api/generated'
import CopyValue from '../../patterns/CopyValue'
import s from '../../patterns/Fields.module.css'
import terminal from './Terminal.module.css'

export const results: Record<string, string> = {
  pending: '排队中', inflight: '运行中', running: '执行中', review: '待核对', unknown: '结果未知',
  blocked: '已阻断', success: '执行成功', failed: '执行失败', timeout: '已超时', stopped: '已停止',
}

export default function CommandOutput({ result: v, allowRetry = true }: { result: OpsResult; allowRetry?: boolean }) {
  return <div className={s.stack}>
    <div className={s.actions}>
      {v.exit >= 0 ? <span>退出码 {v.exit}</span> :
        v.status === 'failed' ? <span>因信号 {-v.exit} 结束</span> : <span>无退出码</span>}
      {v.durationMs != null && <span>耗时 {v.durationMs} 毫秒</span>}
      {v.retryable && allowRetry && <span>可重试</span>}
    </div>
    {v.status === 'unknown' && <div className={s.problem}>派发后未收到有效回执。请通过独立渠道核对，在分批运维登记结果。系统不会自动重发。</div>}
    {v.status === 'timeout' && <div className={s.problem}>主机已终止超时命令。请核对已发生的影响。</div>}
    {v.status === 'stopped' && <div className={s.muted}>{v.attempt ? '主机已确认停止，已产生的影响仍需核对。' : '派发前已停止。'}</div>}
    {v.status === 'blocked' && <div className={s.problem}>未通过运行前核对，请检查目标、授权、主机身份和命令配置。</div>}
    <div className={terminal.terminal}>
      <div className={terminal.bar}>
        <strong>标准输出</strong>stdout
        {!!v.output && <CopyValue compact label="复制标准输出" value={v.output} />}
      </div>
      <pre className={terminal.output} dir="ltr">{v.output || '无输出'}</pre>
      <div className={terminal.bar + ' ' + (v.stderr ? terminal.error : '')}>
        <strong>错误输出</strong>stderr
        {!!v.stderr && <CopyValue compact label="复制错误输出" value={v.stderr} />}
      </div>
      <pre className={terminal.output} dir="ltr">{v.stderr || '无输出'}</pre>
    </div>
  </div>
}
