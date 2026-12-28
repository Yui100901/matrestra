import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Artifact, ArtifactEntry } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { ProjectLink } from './ProjectLink'
import { sameProduct } from '../engine/artifactBuilds'
import type { ArtifactLaunch } from '../engine/artifactLaunch'
import s from '../../patterns/Fields.module.css'

const uses: Record<string, string> = {
  'delivery.deploy': '部署', 'delivery.shell': '历史工作目录', 'containers.build': '可执行文件构建镜像',
  'containers.dockerfile': 'Dockerfile 构建镜像',
}

export default function ArtifactInputs({ client, artifact, verified, select, close }: {
  client: Client; artifact: Artifact; verified: (v: ArtifactEntry) => void; select: (v: ArtifactLaunch) => void; close: () => void
}) {
  const { projectId, id } = artifact
  const { data, error, reload } = useQuery(client, 'graphArtifactInputs', { projectId, id })
  const [choice, set] = useState<string>()
  const [issue, warn] = useState('')
  const action = useAction()
  const active = useRef(false)
  useEffect(() => { active.current = true; return () => { active.current = false } }, [])
  const matches = (v: Artifact) => v.id === id && v.projectId === projectId && v.digest === artifact.digest && sameProduct(v.product, artifact.product)
  const options = data?.items.map(v => ({
    value: [v.id, v.version, v.entry, v.parameter].join('/'),
    label: v.name + ' · v' + v.version + ' · ' + (v.entryLabel || v.entry) + ' → ' + (v.label || v.parameter) + ' · ' + v.entry + '.' + v.parameter,
    choice: v,
  }))
  const current = options?.find(v => v.value === choice)?.choice
  const prepare = () => action.run(async () => {
    if (!current || !data || !matches(data.artifact)) return
    const v = await client.call('deliveryVerify', { projectId, id })
    if (!active.current) return
    if (!matches(v)) { warn('产物已变化，请返回刷新记录。'); return }
    verified(v)
    if (!v.valid) { warn('原件核验未通过，无法使用该版本。'); return }
    select({ artifact: data.artifact, choice: current })
  })
  return <div className={s.note} role="region" aria-label="选择已发布执行链">
    <div className={s.stack}>
      <div className={s.actions}>
        <strong className={s.grow}>使用当前版本 · {artifact.product.name}</strong>
        <Button size="small" disabled={action.busy} onClick={() => { set(undefined); warn(''); reload() }}>刷新入口</Button>
        <Button size="small" disabled={action.busy} onClick={close}>收起入口</Button>
      </div>
      {data?.origin && matches(data.artifact) && <div className={s.actions}>
        <span>构建来源 · {data.origin} · v{artifact.version} · {artifact.step}</span>
        <ProjectLink project={projectId} panel="chains" label="查看来源运行"
          extra={{ chain: artifact.graphId, version: String(artifact.version), run: artifact.runId }} />
      </div>}
      {error ? <Alert type="warning" title={error} /> : !data ? <span role="status">正在查找匹配的手动入口…</span>
        : !matches(data.artifact) ? <Alert type="warning" title="产物版本已变化，请刷新。" />
        : !options?.length ? <span>暂无匹配且可运行的手动入口。请核对产物定义、执行链发布版本、部署目标和运行权限。</span>
        : <>
          <label className={s.field}>执行链、入口和输入
            <Select aria-label="匹配的执行链入口" options={options} value={choice} onChange={set} showSearch={{ optionFilterProp: 'label' }}
              placeholder="按名称或参数查找" disabled={action.busy} />
          </label>
          {current && <div>用途 · {[...new Set(current.uses.map(v => uses[v] ?? v))].join('、')} · {current.uses.length} 个步骤</div>}
          <div className={s.actions}>
            <Button type="primary" disabled={!current || !!issue} loading={action.busy} onClick={prepare}>核验原件并填写参数</Button>
            <span>仅填写选定的输入。核对其他参数与目标后，再手动确认启动。</span>
          </div>
        </>}
      {(action.error || issue) && <Alert type="error" title={action.error || issue} />}
    </div>
  </div>
}
