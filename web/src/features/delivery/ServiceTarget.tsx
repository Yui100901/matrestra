import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { DeployConfig, DeployTarget, ProjectDetail, ProjectService, TargetImpact } from '../../api/generated'
import type { Client } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import { useProjectMachine } from './useProjectMachine'
import { useQuery } from '../../patterns/useQuery'
import { TargetPreview } from './ServiceEditor'
import { VariableContext } from './VariableContext'
import ProjectServerPicker from './ProjectServerPicker'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  detail: ProjectDetail
  service: ProjectService
  before?: DeployTarget
  refresh: () => void
  close: () => void
  afterBind?: (id: string) => void
}

export default function ServiceTarget({ client, detail, service, before, refresh, close, afterBind }: Props) {
  const [version, fetchLatest] = useState(0)
  const latest = useQuery(client, 'projectDetail', { id: detail.project.id }, version > 0, String(version))
  const { options, selected, bind, select, changed, unavailable } = useProjectMachine(
    version ? latest.data : detail, before?.machine)
  const reload = () => fetchLatest(n => n + 1)
  const [name, rename] = useState(before?.name ?? service.name)
  const [configureLogs, setConfigureLogs] = useState(false)
  const [review, confirm] = useState<{ config: DeployConfig; impact: TargetImpact }>()
  const [requestId] = useState(newRequestId)
  const { busy, run, error, clear } = useAction()
  useDraft(name !== (before?.name ?? service.name) || changed || busy)
  const save = async (config: DeployConfig, token?: string) => {
    const saved = await client.call('targetApply', { config, token, requestId: config.id ? undefined : requestId })
    if (configureLogs) afterBind?.(saved.id)
    close(); refresh()
  }
  function apply() {
    if (!selected) return
    const config = { projectId: detail.project.id, service: service.service, name: name.trim(), machine: selected.use,
      id: before?.id ?? '', revision: before?.revision ?? 0 }
    void run(async () => {
      const impact = await client.call('targetPreview', config)
      if (before) confirm({ config, impact })
      else await save(config)
    })
  }
  return <Panel title={service.name + (before ? ' · 修改实例' : ' · 绑定服务器')}>
    <div className={s.stack}>
      <div className={s.actions}>
        <ProjectServerPicker client={client} project={detail.project} onBound={value => { clear(); bind(value); reload() }} />
        <Button onClick={reload}>刷新可用服务器</Button>
      </div>
      {unavailable && <Alert type="warning" title="原服务器或引用已变化，请重新选择。" />}
      {latest.error && <Alert type="error" title={latest.error} action={<Button onClick={reload}>重新读取</Button>} />}
      {options.length ? <>
        <div className={s.fields}>
          <label className={s.field}>实例名称<Input aria-label="实例名称" maxLength={100} value={name} onChange={e => rename(e.target.value)} /></label>
          <div className={s.field}>环境与服务器<Select aria-label="部署服务器" placeholder="选择项目已关联的服务器" showSearch={{ optionFilterProp:'label' }}
            options={options} value={selected?.value} onChange={v => { clear(); select(v) }} /></div>
        </div>
        {selected && <>
          <div className={s.actions}>
            <span>服务目录　{service.service}</span>
            <PageLink to="servers" params={{ server:selected.use.target, tab:'delivery' }} label="查看服务器用途" newTab />
          </div>
          <TargetPreview client={client} ready={!!name.trim()} config={{ projectId:detail.project.id, service:service.service, name:name.trim(),
            machine:selected.use, id:before?.id ?? '', revision:before?.revision ?? 0 }} />
          <VariableContext client={client} machine={selected.use} deploy />
        </>}
        {afterBind && !before && <Checkbox checked={configureLogs} onChange={e => setConfigureLogs(e.target.checked)}>
          保存后设置自动日志采集（Docker 容器名或 systemd 服务名）
        </Checkbox>}
        {error && <Alert type="error" title={error} description="请检查这台服务器的 SSH 凭据、指纹、部署用途和项目授权。" />}
      </> : <span className={s.muted}>请选择已接入的服务器并关联到所需环境。登记和连接设置在服务器管理中完成。</span>}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!selected || !name.trim()} onClick={apply}>{before ? '核对修改' : '保存实例'}</Button>
        <Button disabled={busy} onClick={close}>取消</Button>
      </div>
    </div>
    {review && before && <Sensitive client={client} title="修改服务实例" danger="修改会更新服务实例版本。请在执行图中重新核对目标后再运行。"
      acknowledge={() => client.call('targetReview', { config: review.config })}
      unchanged={async () => JSON.stringify(await client.call('targetPreview', review.config)) === JSON.stringify(review.impact)}
      submit={token => save(review.config, token)} close={() => confirm(undefined)}>
      <strong>{detail.project.name} · {service.name}</strong>
      <div>{before.name} · {before.path} → {review.impact.target.name} · {review.impact.target.path}</div>
      <span className={s.code}>{selected?.label} · SSH 账号 {review.impact.user} · {review.impact.target.fingerprint}</span>
    </Sensitive>}
  </Panel>
}
