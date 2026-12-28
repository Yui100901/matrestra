import { useContext, useState } from 'react'
import { Alert, Button, InputNumber, Select } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { ArtifactRetentionPolicy, RetentionValues } from '../../api/generated'
import EditorModal from '../../patterns/EditorModal'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { LoadState } from '../../ui'
import { VariableScope } from '../projects/VariableScope'
import s from '../../patterns/Fields.module.css'

const summary = (v: RetentionValues) => `最近 ${v.maxBuilds} 次成功构建 · ${v.maxDays} 天`

export default function ArtifactRetention({ client, projectId = '', saved }: {
  client: Client; projectId?: string; saved?: () => void
}) {
  const [open, show] = useState(false)
  const [service, choose] = useState('')
  const [environment, select] = useState('')
  const { environments } = useContext(VariableScope)
  const services = useQuery(client, 'deployTargets', { id: projectId }, open && !!projectId)
  const { data, error, reload } = useQuery(client, 'artifactRetention', { projectId, service, environment }, open)
  const [draft, edit] = useState<RetentionValues>()
  const action = useAction()
  const dirty = !!draft && !!data && (draft.maxBuilds !== data.effective.maxBuilds || draft.maxDays !== data.effective.maxDays)
  const discard = useDraft(dirty)
  const values = draft ?? data?.effective
  function leave(next: () => void) {
    if (action.busy) return
    const apply = () => { edit(undefined); action.clear(); next() }
    if (dirty) discard(apply, '放弃尚未保存的保留策略？')
    else apply()
  }
  function save(base: ArtifactRetentionPolicy, next: RetentionValues) {
    if (!base.editable) return
    void action.run(async () => {
      try {
        await client.call('artifactRetentionSave', { projectId, service, environment, stamp: base.stamp, values: next })
      } catch (err) {
        if (err instanceof Failure && err.status === 409) reload()
        throw err
      }
      show(false)
      edit(undefined)
      saved?.()
    })
  }
  const title = (environment ? '服务环境' : service ? '服务' : projectId ? '项目' : '系统') + '产物保留策略'
  const inherited = !projectId ? '安装默认值' : !service ? '系统策略' : !environment ? '项目策略' : '服务策略'
  return <>
    <Button onClick={() => { action.clear(); choose(''); select(''); show(true) }}>{projectId ? '保留策略' : '系统产物保留策略'}</Button>
    {open && <EditorModal title={title} onCancel={() => leave(() => show(false))} okText="保存策略"
      confirmLoading={action.busy} okButtonProps={{ disabled: !data?.editable || !dirty || !values?.maxDays || !values.maxBuilds }}
      onOk={() => { if (data && values && dirty) save(data, values) }}>
      <div className={s.stack}>
        {projectId && <div className={s.field}>适用范围
          <Select aria-label="适用范围" value={service} disabled={action.busy}
            onChange={v => leave(() => { choose(v); select('') })} options={[
              { value: '', label: '项目默认' },
              ...(services.data?.services ?? []).map(v => ({ value: v.service, label: '服务 · ' + v.name })),
            ]} />
          {service && <Select aria-label="构建环境" value={environment} disabled={action.busy}
            onChange={v => leave(() => select(v))} options={[{ value: '', label: '全部构建环境' },
              ...environments.map(e => ({ value: e.id, label: e.name }))]} />}
        </div>}
        {services.error && <Alert type="warning" title="服务列表暂时不可用，可先设置项目默认值。" action={<Button onClick={services.reload}>刷新服务</Button>} />}
        {error ? <Alert type="error" title={error} action={<Button onClick={reload}>重新读取</Button>} /> :
          !data || !values ? <LoadState state="loading" /> : <>
            <div className={s.note}>
              <div>当前生效　{summary(data.effective)}</div>
              <div>{data.values.maxBuilds ? '此范围单独设置' : '继承' + inherited}　·　{inherited}为{summary(data.inherited)}</div>
              {service && <div>适用于该服务关联的产物。多个服务共用时，任一服务仍需保留就不会进入清理候选。</div>}
            </div>
            <div className={s.row}>
              <label className={s.field}>保留成功构建数
                <InputNumber min={1} max={1000} precision={0} aria-label="保留成功构建数" disabled={!data.editable || action.busy} value={values.maxBuilds || null}
                  onChange={n => edit({ ...values, maxBuilds: n ?? 0 })} />
              </label>
              <label className={s.field}>保留天数
                <InputNumber min={1} max={3650} precision={0} aria-label="保留天数" disabled={!data.editable || action.busy} value={values.maxDays || null}
                  onChange={n => edit({ ...values, maxDays: n ?? 0 })} />
              </label>
            </div>
            <div>按产物、平台和构建环境分别计数。超过任一条件会列为候选。保存不会删除文件，仍需在构建产物记录里勾选并确认。</div>
            {data.editable && data.values.maxBuilds > 0 && <Button disabled={action.busy} onClick={() => save(data, { maxBuilds: 0, maxDays: 0 })}>
              恢复{inherited}
            </Button>}
            {!data.editable && <span>需要本项目的产物清理权限才能修改。</span>}
          </>}
        {action.error && <Alert type="error" title={action.error} description="请核对当前生效的设置后再提交。" />}
      </div>
    </EditorModal>}
  </>
}
