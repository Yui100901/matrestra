import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { Artifact, DeployTarget, ReleaseDetail } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { Panel } from '../../ui'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { ArtifactPicker } from './Plans'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client, projectId: string, restore?: ReleaseDetail
  cancel: () => void, preview: (v: ReleaseDetail) => void
}

export default function ReleaseForm({ client, projectId, restore, cancel, preview }: Props) {
  const [targets, load] = useState<DeployTarget[]>()
  const [failure, fail] = useState('')
  const [picked, select] = useState<string[]>([])
  const [artifact, choose] = useState<Artifact>()
  const [why, change] = useState('')
  const [risk, explain] = useState('')
  const [dataChange, flag] = useState(false)
  const { busy, run, error } = useAction()
  useDraft(!!(why || risk || picked.length || artifact || dataChange))
  useEffect(() => {
    let active = true
    void client.call('deployTargets', { id: projectId }).then(v => {
      if (!active) return
      load(v.targets.filter(t => t.stage === 'production' && t.probe && (!restore ||
        restore.targets.some(d => d.healthy && d.status === 'success' &&
          d.target.path === t.path && d.target.fingerprint === t.fingerprint))))
    }, e => { if (active) fail(reason(e)) })
    return () => { active = false }
  }, [client, projectId, restore])
  const selected = picked.flatMap(id => targets?.filter(t => t.id === id) ?? [])
  const artifactId = restore?.artifactId || artifact?.id
  const ready = !!(artifactId && selected.length && why.trim() && risk.trim())
  return <Panel title={restore ? '申请原件回滚' : '申请生产发布'}>
    <div className={s.stack}>
      {restore ? <div className={s.note}>
        <strong>只使用该次发布已验证的原件</strong>
        <div className={s.code}>历史申请 {restore.id} · 原件 {restore.artifactId}</div>
        <div className={s.code}>SHA-256　{restore.targets[0]?.artifact.digest}</div>
        仅可选择当时检查通过的目标。回滚需重新审批，不会重构或自动恢复数据。
      </div> : <ArtifactPicker client={client} projectId={projectId} selected={artifact} choose={choose} />}
      {(failure || error) && <Alert type="error" title={failure || error} />}
      {targets && !targets.length && <Alert type="warning" title="没有符合条件的生产目标" description="请核对生产主机策略、健康检查和项目引用授权。" />}
      <div className={s.field}>生产目标
        <Select aria-label="选择生产目标" mode="multiple" maxCount={10} placeholder="按执行顺序选择，最多 10 台"
          loading={!targets && !failure} disabled={!targets?.length || busy} value={picked} onChange={select}
          options={targets?.map(t => ({ value: t.id, label: t.name + ' · ' + t.path + ' · v' + t.revision }))} />
      </div>
      {selected.map((t, i) => <div key={t.id} className={s.code}>第 {i + 1} 批 · {t.name} · {t.fingerprint} · {t.path}</div>)}
      <div className={s.fields}>
        <label className={s.field}>申请理由<Input.TextArea aria-label="申请理由" maxLength={500} rows={3} value={why} disabled={busy}
          placeholder="说明本次变更目的及范围" onChange={e => change(e.target.value)} /></label>
        <label className={s.field}>风险与处置<Input.TextArea aria-label="风险与处置" maxLength={500} rows={3} value={risk} disabled={busy}
          placeholder="影响、检查方式与故障处理，勿填写密钥" onChange={e => explain(e.target.value)} /></label>
      </div>
      <Checkbox checked={dataChange} disabled={busy} onChange={e => flag(e.target.checked)}>涉及数据库或其他不可逆变更</Checkbox>
      {dataChange && <Alert type="warning" title="文件回滚无法恢复数据。请在风险与处置中说明专项恢复安排。" />}
      <div className={s.actions}>
        <Button type="primary" disabled={!ready} loading={busy} onClick={() => void run(async () => {
          if (artifactId && ready) preview(await client.call('releasePreview', {
            projectId, artifactId, restoreId: restore?.id ?? '', reason: why.trim(), risk: risk.trim(), dataChange,
            targets: selected.map(({ id, revision }) => ({ id, revision })),
          }))
        })}>预览生产变更</Button>
        <Button disabled={busy} onClick={cancel}>取消申请</Button>
      </div>
      <span className={s.muted}>预览会读取实际版本。申请、审批和执行须在 30 分钟内完成，每批一台，检查失败立即暂停。</span>
    </div>
  </Panel>
}
