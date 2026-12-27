import { useState } from 'react'
import { Alert, Button, Checkbox, Input } from 'antd'
import type { Artifact, JobComparison, JobMigration, MigrationChange, MigrationWitness } from '../../api/generated'
import { Client } from '../../api/client'
import { Panel } from '../../ui'
import { useDraft } from '../../patterns/useDraft'
import { labels, refOf } from './job'
import { ArtifactPicker } from './Plans'
import s from '../../patterns/Fields.module.css'

export function ComparisonFacts({ value: c, witness: w }: { value: JobComparison, witness?: MigrationWitness | null }) {
  return <div className={s.note}>
    <strong>Jenkins 构建 #{c.jenkinsBuild} · {c.alias}</strong>
    <div className={s.code}>提交 {c.commit}</div>
    <div className={s.code}>产物 SHA-256　{c.digest}</div>
    <div className={s.code}>公开输入　{c.parameters.map(p => p.name + '=' + p.value).join(' · ') || '无'}</div>
    <div>双跑测试{c.testsPassed ? '通过' : '未通过'} · 业务检查{c.businessPassed ? '通过' : '未通过'} · {c.report}</div>
    <strong>阵序原件 {c.artifactId}</strong>
    {w && <>
      <div className={s.code}>提交 {w.commit || '仓库未匹配'}</div>
      <div className={s.code}>原件 SHA-256　{w.digest}</div>
      <div className={s.code}>构建图 {w.graphId} v{w.version} · 运行 {w.runId}</div>
      <div className={s.code}>输入摘要 {w.inputDigest}</div>
      {w.deployRunId && <div className={s.code}>目标 {w.targetId} · 部署运行 {w.deployRunId}</div>}
    </>}
    {c.deploymentId && <div className={s.code}>部署记录 {c.deploymentId}</div>}
  </div>
}

type Props = { item: JobMigration, review: (change: MigrationChange) => void, close: () => void }

export function ComparisonForm({ client, item, review, close, busy }: Props & { client: Client, busy: boolean }) {
  const [artifact, choose] = useState<Artifact>()
  const [draft, set] = useState<JobComparison>({
    alias: '', commit: '', jenkinsBuild: 0, digest: '', artifactId: '', deploymentId: '',
    report: '', testsPassed: false, businessPassed: false,
    parameters: item.inventory.parameters.map(p => ({ name: p.name, value: '' })),
  })
  const edit = (part: Partial<JobComparison>) => set({ ...draft, ...part })
  const distribute = item.inventory.recipe === 'BUILD_DISTRIBUTE'
  const matched = !!(artifact && Number.isSafeInteger(draft.jenkinsBuild) && draft.jenkinsBuild > 0 &&
    /^[a-z][a-z0-9_]{0,39}$/.test(draft.alias) && /^[a-f0-9]{40}([a-f0-9]{24})?$/.test(draft.commit) &&
    /^[a-f0-9]{64}$/.test(draft.digest) && draft.report.trim() && (!distribute || /^[A-Z2-7]{26}$/.test(draft.deploymentId)) &&
    draft.parameters.every((p, i) => {
      const kind = item.inventory.parameters[i]?.kind
      return kind === 'boolean' ? ['true', 'false'].includes(p.value) : kind === 'integer' ? /^-?(0|[1-9]\d*)$/.test(p.value) : p.value.trim()
    }))
  useDraft(!!(artifact || draft.jenkinsBuild || draft.report || draft.commit || draft.digest || draft.parameters.some(p => p.value)))
  return <Panel title="登记同提交双跑">
    <div className={s.stack}>
      <Alert type="info" title="只填写已实际执行的对照" description="Jenkins 数据由负责人核对。阵序会读取实际原件、封存输入和目标回执。登记后保留所选原件，不会启动任务。差异解决前不能交接。" />
      <div className={s.fields}>
        <label className={s.field}>Jenkins 构建号<Input aria-label="Jenkins 构建号" type="number" min={1} value={draft.jenkinsBuild || ''}
          onChange={e => edit({ jenkinsBuild: Number(e.target.value) })} /></label>
        <label className={s.field}>项目仓库别名<Input aria-label="项目仓库别名" placeholder="app" value={draft.alias}
          onChange={e => edit({ alias: e.target.value.trim() })} /></label>
      </div>
      <label className={s.field}>Jenkins 完整提交<Input aria-label="Jenkins 完整提交" value={draft.commit} maxLength={64}
        onChange={e => edit({ commit: e.target.value.trim().toLowerCase() })} /></label>
      <label className={s.field}>Jenkins 原件 SHA-256<Input aria-label="Jenkins 原件摘要" value={draft.digest} maxLength={64}
        onChange={e => edit({ digest: e.target.value.trim().toLowerCase() })} /></label>
      {!!draft.parameters.length && <div className={s.fields}>{draft.parameters.map((p, i) => <label key={p.name} className={s.field}>
        {p.name} · {item.inventory.parameters[i]?.kind}<Input aria-label={'公开值 ' + p.name} value={p.value} maxLength={64}
          placeholder={item.inventory.parameters[i]?.kind === 'boolean' ? 'true 或 false' : '仅非敏感值'}
          onChange={e => edit({ parameters: draft.parameters.map(v => p === v ? { ...v, value: e.target.value } : v) })} />
      </label>)}</div>}
      <ArtifactPicker client={client} projectId={item.projectId} selected={artifact} choose={choose} />
      {distribute && <label className={s.field}>测试机部署记录<Input aria-label="测试机部署记录" value={draft.deploymentId}
        placeholder="本次构建或上游规则触发的部署标识" onChange={e => edit({ deploymentId: e.target.value.trim() })} /></label>}
      <Checkbox checked={draft.testsPassed} onChange={e => edit({ testsPassed: e.target.checked })}>两边测试均已通过</Checkbox>
      <Checkbox checked={draft.businessPassed} onChange={e => edit({ businessPassed: e.target.checked })}>业务检查一致且通过</Checkbox>
      <label className={s.field}>检查结果与差异<Input aria-label="检查结果与差异" maxLength={240} value={draft.report} onChange={e => edit({ report: e.target.value })} /></label>
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!matched} onClick={() => artifact && review({ ...refOf(item), action: 'compare',
          comparison: { ...draft, artifactId: artifact.id, report: draft.report.trim() } })}>保存对照</Button>
        <Button disabled={busy} onClick={close}>取消对照</Button>
      </div>
    </div>
  </Panel>
}

export const notices: Record<string, string> = {
  save: '修订后将清除当前对照和见证。原证据保留在历史修订中，重新对照前不能交接。本次保存不会启动任务。',
  freeze_old: '先在 Jenkins 停用触发和作业、排空队列，撤销旧写权。两个入口都必须保持停用。',
  enable_new: '核实 Jenkins 已停用且无写权。只放行核验过的隔离执行图。启用新规则和外部写权须另行办理。',
  freeze_new: '立即阻止新构建或分发。已发出的操作可能继续，请停用触发、排空任务、撤销写权并核对实态。',
  restore_old: '核实新入口已冻结、无在途写入并确认目标版本。旧入口仍需在外部手动恢复。',
  finish: '须再次停用旧入口并撤销其写权。确认双方都停止后解除隔离演练的限制，不能用于生产切换。',
}

export function HandoverForm({ item, review, close, action }: Props & { action: string }) {
  const [check, set] = useState({ stopped: false, drained: false, revoked: false, verified: false, version: '', evidence: '' })
  useDraft(!!(check.version || check.evidence || check.stopped || check.drained || check.revoked || check.verified))
  const checks = { stopped: '已停用相关作业和触发入口', drained: '已核对队列、在途任务和不明回执', revoked: '已撤销原写入方的目标写权', verified: '已核对实际版本、业务状态和恢复方案' }
  const keys = Object.keys(checks) as Array<keyof typeof checks>
  return <Panel title={labels[action] ?? '演练交接'}>
    <div className={s.stack}>
      <Alert type="warning" title={item.inventory.name + ' · 仅限隔离演练'} description={notices[action]} />
      {keys.map(k => <Checkbox key={k} checked={check[k]} onChange={e => set({ ...check, [k]: e.target.checked })}>{checks[k]}</Checkbox>)}
      <label className={s.field}>实际版本<Input aria-label="实际版本" maxLength={80} value={check.version} onChange={e => set({ ...check, version: e.target.value })} /></label>
      <label className={s.field}>证据索引<Input aria-label="证据索引" maxLength={200} value={check.evidence} onChange={e => set({ ...check, evidence: e.target.value })} /></label>
      <div className={s.actions}>
        <Button disabled={!keys.every(k => check[k]) || !check.version.trim() || !check.evidence.trim()}
          onClick={() => review({ ...refOf(item), action, check: { ...check, evidence: check.evidence.trim(), version: check.version.trim() } })}>复核演练步骤</Button>
        <Button onClick={close}>返回记录</Button>
      </div>
    </div>
  </Panel>
}
