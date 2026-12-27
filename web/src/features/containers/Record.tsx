import { useEffect, useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { ContainerDecision, ContainerImpact, ContainerOperation } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import { ArchiveDownload } from './ImageTools'
import { Panel } from '../../ui'
import { active, Code, HostFacts, kind, Mounts, stamp, status, Summary } from './Common'
import s from '../../patterns/Fields.module.css'

const actions: Record<string, string> = {
  request: '提交申请', approve: '批准', reject: '驳回', withdraw: '撤回申请', inspect: '只读核对', abandon: '结束跟踪',
}
const warnings: Record<string, string> = {
  approve: '批准后允许原申请人在生产主机执行本次变更。请核对数据范围、停写窗口和恢复安排。',
  reject: '驳回后本次申请结束。',
  withdraw: '撤回后本次批准失效。',
  abandon: '解除主机操作锁。现场数据与容器将原样保留。请先通过独立渠道确认旧任务已经停止。',
}
const outcomes: Record<string, string> = {
  image_changed: '镜像或标签已改变，请重新预览。',
  process_changed: '容器在预览后改变或已不可用，未发出启停指令。请重新读取清单。',
  stale_or_denied: '权限、目标、有效期或策略已变化，请重新预览。',
  invalid_package: '应用包完整性或来源核验失败，请检查备份。',
  postcheck_failed: '完成时的授权核验未通过，请核对现场。',
  export_failed: '未生成可用的导出包，请核对固定摘要和镜像大小。',
  lost_receipt: '未取得可信的完成回执，操作可能已部分生效。请先核对主机，避免重复写入。',
}
const needsComment = (action: string) => ['approve', 'reject', 'abandon'].includes(action)
const runtimeImpact: Record<string, string> = {
  untag: '仅移除指定本地标签。执行前会重新核对全部标签和引用的镜像。',
  deploy: '使用镜像默认配置创建隔离测试容器并等待健康检查。根文件系统只读，无网络、端口映射和额外挂载。',
  tag: '为选定的镜像添加新标签，保留原有标签。',
  remove: '将删除所选镜像及其唯一标签。若容器仍在引用或镜像已变化，操作将停止。删除后无法撤销。',
  export: '将镜像导出为项目内的加密镜像包，完成后可下载或导入其他服务器。',
  import: '将核验过的镜像包加载到此服务器。导入不会自动创建或启动容器。',
  pull: '按清单摘要从已配置的仓库拉取镜像并加载到服务器。',
  push: '将选定镜像推送到所示仓库和标签。请确认覆盖标签的影响。',
  start: '将在目标主机启动已有容器，沿用原镜像、网络与挂载配置。',
  stop: '停止容器将中断服务。Docker 最多等待 15 秒，超时会强制终止进程。容器与挂载保留。',
  restart: '重启期间服务会短暂中断。Docker 最多等待 15 秒，超时会强制终止旧进程。',
}
const impact = (v: ContainerOperation) => runtimeImpact[v.kind] ?? (v.kind === 'capture'
  ? (v.stop ? '执行会停止源容器。' : '源容器已停止。') + '检查写入者后导出镜像、运行配置和卷数据。源容器不会自动重启。'
  : '执行会导入固定镜像、创建新卷并启动隔离容器。健康检查未通过时须人工核对。')
function factsTitle(v: ContainerOperation, action: string) {
  if (action === 'execute' && runtimeImpact[v.kind]) return kind[v.kind]!
  if (action === 'execute') return v.kind === 'capture' ? '停写并打包' : '执行恢复'
  return actions[action] ?? action
}

function Facts({ item: v }: { item: ContainerOperation }) {
  const transfer = v.kind === 'capture' || v.kind === 'restore'
  return <div className={s.stack}>
    <div className={s.note}>
      <Summary item={v} />
      <div>申请人 {v.applicant}{(transfer || !!runtimeImpact[v.kind]) && v.expiresAt > 0 && ['preview', 'approved', 'pending'].includes(v.state) && ' · 有效期至 ' + stamp(v.expiresAt)}</div>
      {v.reason && <div>理由与安排　{v.reason}</div>}
      {v.approver && <div>审批人 {v.approver} · {v.comment}</div>}
      {v.finishedAt > 0 && <div>结束时间　{stamp(v.finishedAt)}</div>}
    </div>
    {v.originEngine && <div className={s.note}>来源 · {v.originHost} / {v.originName}
      <Code label="源引擎" value={v.originEngine} />
    </div>}
    <HostFacts host={v.host} />
    {v.beforeState && <div>操作前 {status[v.beforeState] ?? v.beforeState}{v.afterState && ' → 核验结果 ' + (status[v.afterState] ?? v.afterState)}</div>}
    {(transfer || !!runtimeImpact[v.kind]) && ['preview', 'pending', 'approved'].includes(v.state) && <Alert type="warning" title={impact(v)} />}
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
      <Code label={['tag', 'untag'].includes(v.kind) ? '本地标签' : '仓库标签'} value={v.registryTag} />
    </div>
    {transfer && <div><strong>{v.kind === 'restore' ? '源卷 → 目标卷' : '打包范围'}</strong><Mounts items={v.mounts} /></div>}
  </div>
}

export default function RecordView({ client, item: v, back, reload, restore, quick, consumed }: {
  client: Client, item: ContainerOperation, quick: boolean, consumed: () => void, back: () => void, reload: () => void, restore?: () => void
}) {
  const [comment, edit] = useState('')
  const [plan, confirm] = useState<{ change: ContainerDecision; impact: ContainerImpact }>()
  const { busy, run, error } = useAction()
  const change = plan?.change
  useDraft(!!comment)
  useEffect(() => {
    if (!active(v) || change || v.actions.length) return
    const timer = window.setTimeout(reload, 2000)
    return () => window.clearTimeout(timer)
  }, [v, change, reload])
  useEffect(() => {
    if (!quick) return
    consumed()
    if (runtimeImpact[v.kind] && v.state === 'preview' && v.actions.includes('execute')) prepare('execute')
  }, [quick])
  const needsInput = v.actions.some(needsComment)
  const label = v.actions.includes('abandon') ? '现场处置说明' : '审批意见'
  async function save(change: ContainerDecision, token?: string) {
    await client.call('containerApply', { change, token })
    reload()
  }
  function prepare(action: string) {
    const change = { projectId: v.projectId, id: v.id, revision: v.revision, action, comment: needsComment(action) ? comment.trim() : '' }
    void run(async () => {
      if (action === 'request' || action === 'inspect') await save(change)
      else confirm({ change, impact: await client.call('containerDecisionPreview', change) })
    })
  }
  return <Panel title="操作详情" extra={<Button disabled={busy} onClick={back}>返回项目记录</Button>}>
    <div className={s.stack}>
      <Facts item={v} />
      {v.actions.includes('request') && <div>提交申请只送交独立审批，批准后仍须由申请人执行。</div>}
      {v.actions.includes('inspect') && <div>只读核对会查询容器状态并更新记录，不会再次部署或恢复。</div>}
      {error && <Alert type="error" showIcon title={error} description="请先刷新状态核对操作记录，避免重复提交。" />}
      {needsInput && <label className={s.field}>{label}<Input.TextArea disabled={busy} aria-label={label} rows={3} value={comment}
        maxLength={500} onChange={e => edit(e.target.value)} placeholder="请填写依据，避免包含敏感信息。" /></label>}
      <div className={s.actions}>
        {v.actions.map(action => <Button key={action} aria-label={factsTitle(v, action)}
          type={['reject', 'withdraw', 'abandon'].includes(action) ? 'default' : 'primary'} danger={['execute', 'abandon', 'reject'].includes(action)}
          disabled={busy || needsComment(action) && !comment.trim()}
          onClick={() => prepare(action)}>
          {factsTitle(v, action)}
        </Button>)}
        {v.kind === 'export' && v.state === 'success' && v.packageId && <ArchiveDownload client={client} item={v} />}
        {restore && <Button type="primary" onClick={restore}>恢复到新主机</Button>}
        <Button disabled={busy} onClick={reload}>刷新状态</Button>
      </div>
      {plan && change && <Sensitive client={client} title={factsTitle(v, change.action)}
        danger={warnings[change.action] ?? impact(v)}
        {...(plan.impact.requiresProof
          ? { verify: proof => client.call('containerReview', { change, proof }) }
          : { acknowledge: () => client.call('containerReview', { change }) })}
        unchanged={async () => JSON.stringify(await client.call('containerDecisionPreview', change)) === JSON.stringify(plan.impact)}
        submit={token => save(change, token)}
        close={() => confirm(undefined)}>
        <Facts item={v} />
        {plan.impact.user && <div>执行身份　申请人 {v.applicant} · SSH 用户 {plan.impact.user}</div>}
        {change.comment && <div className={s.note}>{label}　{change.comment}</div>}
      </Sensitive>}
    </div>
  </Panel>
}
