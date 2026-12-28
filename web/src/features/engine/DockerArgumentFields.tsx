import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { BuildArgument, VariableSet } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { argumentProblem, emptyArgument } from './dockerArguments'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; project: string; value?: BuildArgument[]; change: (items: BuildArgument[]) => void; disabled?: boolean
}
type RowProps = Pick<Props, 'client' | 'project' | 'disabled'> & {
  sets: VariableSet[]; item: BuildArgument; i: number
  edit: (next: BuildArgument) => void; remove: () => void
}

function Row({ client, project, item, sets, i, edit, remove, disabled }: RowProps) {
  const index = i + 1
  const { setId, setting } = item
  const selected = sets.find(v => v.id === setId)
  const result = useQuery(client, 'projectSettings', { projectId: project, setId, environment: '' }, !!selected)
  const fields = result.data?.values.filter(v => v.setId === setId && v.projectId === project && ['text','number','boolean'].includes(v.kind)) ?? []
  const field = fields.find(v => v.id === setting.id)
  const current = field?.version === setting.version
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>ARG 名称
        <Input aria-label={'构建参数名称 ' + index} placeholder="如 APP_VERSION" maxLength={128} disabled={disabled}
          value={item.name} onChange={e => edit({ ...item, name: e.target.value })} />
      </label>
      <label className={s.field}>变量集合
        <Select aria-label={'构建参数来源集合 ' + index} placeholder="选择项目变量集合" disabled={disabled} showSearch={{ optionFilterProp: 'label' }}
          options={sets.map(v => ({ value: v.id, label: v.name }))} value={selected?.id}
          onChange={id => edit({ ...emptyArgument(), name: item.name, setId: id })} />
      </label>
      <label className={s.field}>来源变量
        <Select aria-label={'构建参数来源变量 ' + index} placeholder="选择普通变量" disabled={disabled || !selected}
          showSearch={{ optionFilterProp: 'label' }} loading={!!selected && !result.data && !result.error}
          options={fields.map(v => ({ value: v.id, label: v.name + ' · v' + v.version }))} value={current ? setting.id : undefined}
          onChange={(id: string) => {
            const v = fields.find(x => x.id === id)
            if (v) edit({ ...item, name: item.name || v.name, setting: { id, version: v.version } })
          }} />
      </label>
    </div>
    <div className={s.actions}>
      {result.error && <span role="alert">{result.error}</span>}
      {!!setting.id && !!result.data && !current && <span>已固定 {field?.name || '历史变量'} · v{setting.version}。重新选择可更新版本。</span>}
      <Button size="small" disabled={disabled} onClick={remove}>移除参数 {index}</Button>
    </div>
  </div>
}

export default function DockerArguments({ client, project, value = [], change, disabled }: Props) {
  const sets = useQuery(client, 'variableSets', { id: project }, value.length > 0)
  const choices = sets.data?.items.filter(v => v.projectId === project && !v.archived && v.count > 0) ?? []
  const problem = argumentProblem(value)
  return <div className={s.stack} role="group" aria-label="Dockerfile 构建参数">
    <div className={s.actions}>
      <strong>构建参数 · ARG</strong>
      <Button disabled={disabled || value.length >= 64} onClick={() => change([...value, emptyArgument()])}>添加构建参数</Button>
    </div>
    {!!value.length && <>
      <span className={s.muted}>按选定的变量版本构建。ARG 值可能出现在镜像层或构建历史中，仅适用于可公开的普通变量。</span>
      {sets.error && <Alert type="warning" title={sets.error} />}
      {sets.data && !choices.length && <span>请先在项目的环境变量中添加含普通变量的集合。</span>}
      {value.map((item, i) => <Row key={i} i={i} client={client} project={project} disabled={disabled} item={item} sets={choices}
        edit={next => change(value.map((v, j) => j === i ? next : v))} remove={() => change(value.filter((_, j) => j !== i))} />)}
      {problem && <span role="alert">{problem}</span>}
    </>}
  </div>
}
