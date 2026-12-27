import { productLabel } from '../../api/productPorts'
import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import { Alert, Button, Select, Tag } from 'antd'
import type { Artifact, ArtifactPage, DeployPlan, Deployment } from '../../api/generated'
import { Client, reason } from '../../api/client'
import s from '../../patterns/Fields.module.css'

export const stageName = (s: string) => s === 'production' ? '生产' : '测试'
const phases: Record<string, string> = { skipped: '已跳过', planned: '计划中', queued: '排队中', sending: '传输中', staged: '传输完成', switching: '切换中', confirmed: '已确认', aborted: '已作废', blocked: '已阻止' }
const statuses: Record<string, string> = { pending: '等待审批', running: '处理中', success: '成功', failed: '失败', review: '待核对' }
const reasons: Record<string, string> = {
  previous_batch_failed: '前一批未通过检查，本批未执行', health_failed: '未通过健康检查', postcheck_failed: '发送后复核失败', lost_receipt: '回执不明',
  executor_platform: '未找到匹配的执行器，请核对目标机系统、CPU 架构和控制端安装包。',
  executor_start: '执行器校验或启动失败，请检查目标机基础命令和临时目录执行权限。',
  target_full: '部署目标的磁盘或配额不足。请释放空间并核对当前版本后重试。',
  target_io: '部署目标写入失败。请检查发布路径与写入权限，核对当前版本后重试。',
  incomplete: '发送中断，临时文件未激活。请检查连接后重新部署。',
  invalid_content: '部署目标收到的内容校验失败。请重新校验产物并检查目录结构。',
  source_corrupt: '平台上的产物无法读取或校验失败。请核对存储、恢复内容或重新构建。',
  drift_or_mismatch: '基线或内容不一致', stale_or_denied: '版本、时效或授权已变更', not_active: '未生效',
}

export function ArtifactPicker({ client, projectId, selected, choose }: {
  client: Client, projectId: string, selected?: Artifact, choose: (v?: Artifact) => void
}) {
  const [page, set] = useState<ArtifactPage>()
  const [error, fail] = useState('')
  const [offset, move] = useState(0)
  useEffect(() => {
    let active = true
    set(undefined)
    void client.call('deliveryArtifacts', { projectId, offset }).then(p => {
      if (active) { set(p); fail('') }
    }, err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, projectId, offset])
  return <div className={s.stack}>
    {error && <Alert type="error" title={error} />}
    <div className={s.field}>历史版本<Select aria-label="选择历史产物" placeholder="按名称或标识查找本页版本" showSearch={{ optionFilterProp: 'label' }}
      value={selected?.id} loading={!page && !error} options={page?.items.map(v => ({
        value: v.id, label: productLabel(v.product) + ' · ' + new Date(v.createdAt).toLocaleString() + ' · ' + v.id,
      }))} onChange={id => choose(page?.items.find(v => v.id === id))} /></div>
    {(!!offset || page?.more) && <div className={s.actions}>
      <Button disabled={!offset} onClick={() => { choose(); move(offset - 50) }}>上一批版本</Button>
      <Button disabled={!page?.more} onClick={() => { choose(); move(offset + 50) }}>下一批版本</Button>
    </div>}
    {selected && <div className={s.code}>{selected.platform} · {selected.bytes} 字节 · {selected.digest}</div>}
  </div>
}

export function PlanFacts({ plan: p }: { plan: DeployPlan }) {
  return <div className={s.note}>
    <strong>{p.target.name}</strong> · {stageName(p.target.stage)} · {p.artifact.platform} · {p.target.path}
    <div className={s.code}>项目 {p.input.projectId} · 目标 {p.target.id} · 节点 {p.target.machine.target}</div>
    <div className={s.code}>主机 {p.target.fingerprint}</div>
    <div className={s.code}>执行成员 {p.member}{p.runAs && ' · SSH 账号 ' + p.runAs}</div>
    <div>目标修订 {p.target.revision} · 策略 {p.target.policyRevision} · 连接凭据 v{p.target.credentialVersion}</div>
    <div className={s.code}>基线 {p.before.slot || '首次部署'} {p.before.digest}</div>
    <div className={s.code}>新原件 {productLabel(p.artifact.product)} · {p.artifact.id} · {p.artifact.digest}</div>
    <div className={s.code}>图 {p.artifact.graphId} v{p.artifact.version} · 运行 {p.artifact.runId}</div>
    <div className={s.code}>封存输入 {p.artifact.inputDigest}</div>
    {p.artifact.pins.map(pin => <div className={s.code} key={pin.alias}>{pin.alias} · {pin.commit}</div>)}
    <div className={s.code}>变量文件 · {p.target.path}/versions/部署编号/.env，需由服务加载</div>
    <div>{p.target.probe ? '切换后执行健康检查' : '仅核验完整性'}</div>
  </div>
}

export function Progress({ item: v, compact }: { item: Deployment; compact?: boolean }) {
  return <div className={s.grow}>
    <span><Tag>{statuses[v.status] ?? v.status}</Tag>{v.target.name} · {phases[v.phase] ?? v.phase} · {new Date(v.createdAt).toLocaleString()}</span>
    {v.reason && <div>{reasons[v.reason] ?? v.reason}</div>}
    <div>部署 <CopyableID value={v.id} label="复制部署编号" /> · 作业 <CopyableID value={v.jobId} label="复制作业编号" /></div>
    {v.runId && <div>触发运行 <CopyableID value={v.runId} label="复制运行编号" /></div>}
    {v.releaseId && <div>生产申请 <CopyableID value={v.releaseId} label="复制生产申请编号" /></div>}
    {!compact && <details><summary>查看版本与核验结果</summary>
      <PlanFacts plan={v} />
      <div className={s.code}>实际版本 {v.after.slot || '尚未确认'} {v.after.digest}</div>
    </details>}
  </div>
}
