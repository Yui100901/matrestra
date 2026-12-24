import { useEffect, useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { ContainerDecision, ContainerOperation } from '../../api/generated'
import type { Client } from '../../api/client'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import { active, Code, HostFacts, Mounts, stamp, Summary } from './Common'
import s from '../../patterns/Fields.module.css'

const actions: Record<string, string> = {
  request: '提交申请', approve: '批准', reject: '驳回', withdraw: '撤回申请', inspect: '只读核对', abandon: '结束跟踪',
}
const warnings: Record<string, string> = {
  request: '提交后由另一名有权限的人员审批。批准后仅原申请人能执行。',
  approve: '请核对目标、数据范围、停写窗口和恢复安排。批准仅适用于本次变更。',
  reject: '驳回后本次申请结束。',
  withdraw: '撤回后本次批准失效。',
  inspect: '仅查询容器身份、配置、镜像和健康状态，保留运行期间产生的新数据。',
  abandon: '解除主机操作锁。现场数据与容器将原样保留。请先通过独立渠道确认旧任务已经停止。',
}
const outcomes: Record<string, string> = {
  stale_or_denied: '权限、目标、有效期或策略已变化，请重新预览。',
  invalid_package: '应用包完整性或来源核验失败，请检查备份。',
  postcheck_failed: '完成时的授权核验未通过，请核对现场。',
  export_failed: '未生成可用的导出包，请核对固定摘要和镜像大小。',
  lost_receipt: '未取得可信的完成回执，操作可能已部分生效。请先核对主机，避免重复写入。',
}
const needsComment = (action: string) => ['approve', 'reject', 'abandon'].includes(action)
const impact = (v: ContainerOperation) => v.kind === 'capture'
  ? (v.stop ? '执行会停止源容器。' : '源容器已停止。') + '重新检查所有写入者并打包，完成后保持停写。'
  : '执行会导入固定镜像、创建新卷并启动隔离容器。健康检查未通过时须人工核对。'
function factsTitle(v: ContainerOperation, action: string) {
  if (action === 'execute') return v.kind === 'capture' ? '停写并打包' : '执行恢复'
  return actions[action] ?? action
}

function Facts({ item: v }: { item: ContainerOperation }) {
  const transfer = v.kind === 'capture' || v.kind === 'restore'
  return <div className={s.stack}>
    <div className={s.note}>
      <Summary item={v} />
      <div>申请人 {v.applicant}{transfer && ' · 有效期至 ' + stamp(v.expiresAt)}</div>
      {v.reason && <div>理由与安排　{v.reason}</div>}
      {v.approver && <div>审批人 {v.approver} · {v.comment}</div>}
      {v.finishedAt > 0 && <div>结束时间　{stamp(v.finishedAt)}</div>}
    </div>
    {v.originEngine && <div className={s.note}>来源 · {v.originHost} / {v.originName}
      <Code label="源引擎" value={v.originEngine} />
    </div>}
    <HostFacts host={v.host} />
    {transfer && ['preview', 'pending', 'approved'].includes(v.state) && <Alert type="warning" title={impact(v)} />}
    {v.kind === 'capture' && v.state === 'success' && <Alert type="info" title="应用包已加密保存，源容器保持停止。" />}
    {v.health && <Alert type={v.health === 'healthy' ? 'success' : 'warning'} title={'容器健康状态 · ' + v.health} />}
    {v.outcome && v.outcome !== 'verified' && <Alert type={v.state === 'abandoned' ? 'info' : 'warning'}
      title={v.state === 'abandoned' ? '处置说明 · ' + v.outcome : outcomes[v.outcome] ?? v.outcome} />}
    <div>
      <Code label="容器" value={v.containerId} />
      <Code label="镜像摘要" value={v.image} />
      <Code label="清单摘要" value={v.manifest} />
      <Code label="配置摘要" value={v.configuration} />
      <Code label={transfer ? '应用包' : '镜像包'} value={v.packageId} />
      <Code label={v.kind === 'build' ? '原件摘要' : '包摘要'} value={v.kind === 'deploy' ? '' : v.digest} />
      {v.bytes > 0 && <div className={s.muted}>包大小　{v.bytes.toLocaleString()} 字节</div>}
      <Code label="执行图运行" value={v.runId} />
      <Code label="推送标签" value={v.registryTag} />
    </div>
    {transfer && <div><strong>{v.kind === 'restore' ? '源卷 → 目标卷' : '打包范围'}</strong><Mounts items={v.mounts} /></div>}
  </div>
}

export default function RecordView({ client, item: v, back, reload, restore }: {
  client: Client, item: ContainerOperation, back: () => void, reload: () => void, restore?: () => void
}) {
  const [comment, edit] = useState('')
  const [change, confirm] = useState<ContainerDecision>()
  useDraft(!!comment)
  useEffect(() => {
    if (!active(v) || change || v.actions.length) return
    const timer = window.setTimeout(reload, 2000)
    return () => window.clearTimeout(timer)
  }, [v, change, reload])
  const needsInput = v.actions.some(needsComment)
  const label = v.actions.includes('abandon') ? '现场处置说明' : '审批意见'
  return <Panel title="操作详情" extra={<Button onClick={back}>返回项目记录</Button>}>
    <div className={s.stack}>
      <Facts item={v} />
      {needsInput && <label className={s.field}>{label}<Input.TextArea aria-label={label} rows={3} value={comment}
        maxLength={500} onChange={e => edit(e.target.value)} placeholder="请填写依据，避免包含敏感信息。" /></label>}
      <div className={s.actions}>
        {v.actions.map(action => <Button key={action} aria-label={factsTitle(v, action)}
          type={['reject', 'withdraw', 'abandon'].includes(action) ? 'default' : 'primary'} danger={['execute', 'abandon', 'reject'].includes(action)}
          disabled={needsComment(action) && !comment.trim()}
          onClick={() => confirm({ projectId: v.projectId, id: v.id, revision: v.revision, action, comment: needsComment(action) ? comment.trim() : '' })}>
          {factsTitle(v, action)}
        </Button>)}
        {restore && <Button type="primary" onClick={restore}>恢复到新主机</Button>}
        <Button onClick={reload}>刷新状态</Button>
      </div>
      {change && <Sensitive client={client} title={factsTitle(v, change.action)}
        danger={warnings[change.action] ?? impact(v)} verify={proof => client.call('containerReview', { change, proof })}
        submit={async token => { await client.call('containerApply', { change, token }); reload() }}
        close={() => confirm(undefined)}>
        <Facts item={v} />
        {change.comment && <div className={s.note}>{label}　{change.comment}</div>}
      </Sensitive>}
    </div>
  </Panel>
}
