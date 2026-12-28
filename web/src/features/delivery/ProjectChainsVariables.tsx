import { useContext, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphPort, GraphValue } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import EditorModal from '../../patterns/EditorModal'
import { useQuery } from '../../patterns/useQuery'
import { VariableScope } from '../projects/VariableScope'
import { compatibleVariables, pinVariables, runVariables } from '../engine/variables'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; projectId: string; ports: GraphPort[]; disabled?: boolean } & (
  { bind: (ports: GraphPort[]) => void } | { inputs: GraphValue[]; fill: (inputs: GraphValue[]) => void }
)

export default function ProjectChainsVariables(props: Props) {
  const { settings, environments } = useContext(VariableScope)
  const [open, show] = useState(false)
  const [layer, choose] = useState('')
  const setId = layer.startsWith('set:') ? layer.slice(4) : undefined
  const environment = setId ? '' : layer
  const sets = useQuery(props.client, 'variableSets', { id: props.projectId }, open && settings)
  const [keys, select] = useState<string[]>([])
  const result = useQuery(props.client, 'projectSettings', { projectId: props.projectId, environment, setId }, open && settings)
  const editing = 'bind' in props
  if (!settings || !editing && !props.ports.some(p => !p.setting && ['text', 'number', 'boolean'].includes(p.kind))) return null
  const matches = compatibleVariables(result.data?.values ?? [], props.ports, editing)
  const selected = matches.filter(v => keys.includes(v.name))
  const canApply = !result.data?.set?.archived && !!selected.length && (!editing || pinVariables(props.ports, selected).length <= 32)
  function clear() { select([]); show(false) }
  return <>
    <Button disabled={props.disabled} onClick={() => show(true)}>{editing ? '绑定变量集合' : '用变量集合填写参数'}</Button>
    {open && <EditorModal title="选择项目变量集合" onCancel={clear} okText={editing ? '固定选中版本' : '填写所选参数'}
      okButtonProps={{ disabled: !canApply || props.disabled }} onOk={() => {
        if (!canApply || props.disabled) return
        if ('bind' in props) props.bind(pinVariables(props.ports, selected))
        else props.fill(runVariables(props.inputs, selected))
        clear()
      }}>
      <div className={s.stack}>
        <div className={s.field}>变量范围
          <Select aria-label="变量范围" options={[{ value: '', label: '项目默认' }, ...environments.map(e => ({ value: e.id, label: e.name })),
            ...(sets.data?.items ?? []).filter(v => !v.archived).map(v => ({ value: 'set:' + v.id, label: '集合 · ' + v.name }))]}
            value={layer} onChange={id => { select([]); choose(id) }} />
        </div>
        <div className={s.actions}>
          {result.data?.set && <span>{result.data.set.name} · 修订 {result.data.set.revision}</span>}
          <PageLink to="projects" newTab params={{ project: props.projectId, tab: 'settings', variableSet: setId || 'all' }} label="管理变量集合" />
        </div>
        <div className={s.field}>选择变量
          <Select aria-label="选择变量" mode="multiple" value={keys} onChange={select} allowClear
            options={matches.map(v => ({ value: v.name, label: v.name + ' · ' + v.kind + ' · v' + v.version }))}
            loading={!result.data && !result.error} />
        </div>
        {result.data?.set?.archived && <Alert type="warning" title="此集合已归档，请重新选择。" />}
        {sets.error && <Alert type="warning" title="暂时无法读取变量集合，仍可选择项目或环境变量。" />}
        {result.error && <Alert type="error" title={result.error} />}
        {result.data && !matches.length && <span>没有可用的同类型变量，或所有同名参数均已固定。</span>}
        <div className={s.actions}>
          <Button onClick={() => select(matches.map(v => v.name))} disabled={!matches.length}>全选</Button>
          <Button onClick={() => { select([]); result.reload(); sets.reload() }}>刷新变量</Button>
        </div>
        {editing && setId && <span>本集合中按原名绑定的变量会直接传入构建脚本，并写入部署版本的 .env，优先于环境同名值。继承的项目变量和改名的参数仅通过 MATRESTRA_PARAM_参数名 读取固定值。</span>}
        {editing ? <span>同名参数将改为固定配置，清除原默认值与覆盖来源。缺少的参数会添加到入口。只保存版本引用，运行时按执行人权限读取。</span> :
          <span>仅为本次手动运行填写同名、同类型且允许覆盖的参数。提交前可以继续修改。</span>}
        {!!selected.length && !canApply && !result.data?.set?.archived && <Alert type="warning" title="入口最多支持 32 项参数，请减少选择。" />}
      </div>
    </EditorModal>}
  </>
}
