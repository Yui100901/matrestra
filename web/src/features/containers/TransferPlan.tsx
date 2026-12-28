import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerTarget, ImageTransferPlan } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useQuery } from '../../patterns/useQuery'
import { target } from './Common'
import s from '../../patterns/Fields.module.css'

type Endpoint = { key: string; label: string; target: ContainerTarget; revision: number; repository: string; write: boolean }
type Props = { client: Client; projectId: string; hosts: ContainerHost[]; busy: boolean; preview: (plans: ImageTransferPlan[]) => void }
const tagPattern = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/
const option = (v: Endpoint) => ({ value: v.key, label: v.label })

function Browse({ client, source, append }: { client: Client; source: Endpoint; append: (tag: string) => void }) {
  const [pages, set] = useState<string[]>([])
  const { data, error } = useQuery(client, 'registryTags', { target: source.target, policyRevision: source.revision, after: pages.at(-1) ?? '' }, pages.length > 0)
  if (!pages.length) return <div><Button onClick={() => set([''])}>从仓库选择标签</Button></div>
  return <div className={s.actions}>
    <Select className={s.grow} showSearch aria-label="加入来源标签" placeholder="选择标签加入清单" loading={!data && !error}
      value={null} options={data?.tags.map(value => ({ value }))} onChange={append} />
    <Button disabled={pages.length <= 1} onClick={() => set(pages.slice(0, -1))}>上一页</Button>
    <Button disabled={!data?.next} onClick={() => data?.next && set([...pages, data.next])}>下一页</Button>
    {error && <span className={s.problem}>{error}</span>}
  </div>
}

export default function TransferPlan({ client, projectId, hosts, busy, preview }: Props) {
  const [from, selectSource] = useState<string>()
  const [registry, mirror] = useState(false)
  const [picked, choose] = useState<string[]>([])
  const [text, edit] = useState('')
  const [replace, allow] = useState(false)
  const config = useQuery(client, 'registryConfig', { projectId, targetId: '', revision: 0 })
  const endpoints: Endpoint[] = []
  const project = config.data
  if (project?.host && project.repository) {
    const repo = project.host + '/' + project.repository
    endpoints.push({ key: 'project', label: '项目 · ' + repo, target: project.target, revision: project.policyRevision, repository: repo, write: project.version > 0 })
  }
  const machines = hosts.filter(h => h.projectId === projectId && !h.disabledImages && h.stage === 'test')
  const servers: Endpoint[] = machines.map(h => ({
    key: h.targetId, label: h.name + ' · ' + h.platform, target: target(h), revision: h.policyRevision, repository: h.registry, write: h.registryVersion > 0,
  }))
  servers.forEach((entry, i) => {
    if (entry.repository) endpoints.push({ ...entry, label: machines[i]!.name + ' · ' + entry.repository })
  })
  const source = endpoints.find(e => from ? e.key === from : e === endpoints[0])
  const lines = text.trim().split(/\s+/).filter(Boolean).map(v => v.split(':'))
  const invalid = lines.some(parts => parts.length > 2 || parts.some(v => !tagPattern.test(v)))
  const mapping = lines.map(([tag, name]) => ({ tag: tag!, targetTag: name ?? tag! }))
  const clash = new Set(mapping.map(v => v.targetTag)).size !== mapping.length
  const available = registry ? endpoints.filter(e => e.write && e.repository !== source?.repository) : servers
  const selected = available.filter(e => picked.includes(e.key))
  const total = selected.length * mapping.length
  function prepare() {
    if (!source) return
    const requestId = newRequestId()
    preview(mapping.flatMap(v => selected.map(e => ({
      ...v, requestId, source: source.target, sourcePolicy: source.revision, target: e.target, targetPolicy: e.revision, toRegistry: registry, replace,
    }))))
  }
  return <div className={s.stack}>
    {config.error && <Alert type="warning" title={'项目仓库不可用 · ' + config.error} />}
    <div className={s.actions}>
      {[false, true].map(v => <Button key={String(v)} type={registry === v ? 'primary' : 'default'} disabled={busy}
        onClick={() => { mirror(v); choose([]); allow(false) }}>{v ? '仓库到仓库' : '分发到服务器'}</Button>)}
    </div>
    <label className={s.field}>来源仓库
      <Select aria-label="来源仓库" showSearch={{ optionFilterProp: 'label' }} disabled={busy} loading={!project && !config.error}
        placeholder="请先配置项目或服务器仓库" options={endpoints.map(option)} value={source?.key}
        onChange={value => { selectSource(value); choose([]); allow(false); edit('') }} />
    </label>
    <label className={s.field}>{registry ? '目标仓库' : '目标服务器'}
      <Select aria-label={registry ? '目标仓库' : '目标服务器'} mode="multiple" showSearch={{ optionFilterProp: 'label' }}
        disabled={!source || busy} placeholder={registry ? '选择已配置写入凭据的其他仓库' : '选择已授权的测试服务器'}
        value={picked} options={available.map(option)} onChange={choose} />
    </label>
    {source && !available.length && <Alert type="info" title={registry ? '请为其他仓库配置专用写入凭据。' : '请先在项目中接入可管理镜像的测试服务器。'} />}
    <label className={s.field}>标签清单
      <Input.TextArea aria-label="标签清单" placeholder="每行一个来源标签。需要改名时填写 stable:release" rows={4} disabled={busy}
        value={text} onChange={e => edit(e.target.value)} />
    </label>
    {source && !busy && <Browse key={source.key} source={source} client={client} append={tag => {
      if (!mapping.some(v => v.tag === tag)) edit([text.trim(), tag].filter(Boolean).join('\n'))
    }} />}
    {(invalid || clash) && <Alert type="warning" title={invalid ? '请检查标签格式，每行最多指定一个目标标签。' : '同一目标标签只能使用一次。'} />}
    <Checkbox disabled={busy} checked={replace} onChange={e => allow(e.target.checked)}>允许替换已有的目标标签</Checkbox>
    <div className={s.note}>{registry ? '来源和目标分别使用各自的仓库授权。' : '本地镜像沿用来源仓库路径，只会写入所选测试服务器，不启动容器。'}
      {replace ? '确认时请核对原目标摘要。标签在预检后变化会阻止执行。' : '遇到不同摘要时跳过该目标，保留预检记录。'}</div>
    <div><Button type="primary" loading={busy} disabled={!source || !total || invalid || clash || selected.length !== picked.length ||
      !project && !config.error} onClick={prepare}>逐项预检{total ? '（' + total + '）' : ''}</Button></div>
  </div>
}
