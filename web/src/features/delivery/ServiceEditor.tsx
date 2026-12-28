import ServiceRepositories, { validServicePath } from './ServiceRepositories'
import HostCheck from './HostCheck'
import { useEffect, useState } from 'react'
import { Alert, Button, Input, InputNumber, Select, Tag } from 'antd'
import { ArrowDownOutlined, ArrowUpOutlined, DeleteOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { DeployConfig, ProjectDetail, ProjectService, ProjectServiceAddress, ProjectServiceResult, ProjectUse } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Panel } from '../../ui'
import { has } from '../inventory/labels'
import { machines } from './machines'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

export const serviceTypes: Record<string, string> = {
  WEB:'Web', API:'API', WORKER:'Worker', SCHEDULED_JOB:'定时任务',
  STATIC_SITE:'静态站点', DOCKER_SERVICE:'Docker 服务', CUSTOM:'自定义',
}
const serviceKey = /^[a-z][a-z0-9_]{0,39}$/

function webAddress(raw: string) {
  try {
    const uri = new URL(raw)
    return /^https?:\/\//i.test(raw) && !uri.username && !uri.password && !!uri.hostname &&
      uri.port !== '0' && !/[\\\s]/.test(raw) && !raw.split('/')[2]?.includes('@')
  } catch { return false }
}

export function TargetPreview({ client, config, ready, verified }: {
  client: Client; config: DeployConfig; ready: boolean; verified?: (key: string) => void
}) {
  const { data, error, reload } = useQuery(client, 'targetPreview', config, ready)
  const key = ready && data ? JSON.stringify(config) : ''
  useEffect(() => { verified?.(key) }, [verified, key])
  if (!ready) return null
  if (error) return <Alert type="warning" title="暂时无法绑定此服务器"
    description={<><span>{error}</span><HostCheck client={client} machine={config.machine} deploy retry={reload} /></>} />
  if (!data) return <span role="status">正在核对部署目录…</span>
  return <div className={css.instance} role="region" aria-label="部署位置">
    <div><Tag color={data.target.stage === 'production' ? 'orange' : 'green'}>{data.target.stage === 'production' ? '生产' : '测试'}</Tag>
      SSH 用户 {data.user}</div>
    <div>实际部署目录　<code>{data.target.path}</code></div>
  </div>
}

function AddressFields({ rows, set, detail, client, manualOnly }: {
  rows: ProjectServiceAddress[]; set: (next: ProjectServiceAddress[]) => void; detail: ProjectDetail; client: Client
  manualOnly?: boolean
}) {
  const [generate, select] = useState(false)
  const [selected, mark] = useState<string[]>([])
  const [protocol, scheme] = useState('http')
  const [port, changePort] = useState<number | null>(80)
  const [message, notify] = useState('')
  const account = useRead(client, 'me', generate)
  const servers = useRead(client, 'serverList', generate && !!account.data && has(account.data,'nodes.read'))
  const allowed = new Set(machines(detail).map(v => v.use.target))
  const choices = (servers.data ?? []).filter(n => allowed.has(n.id) && !n.retired).flatMap(n => n.endpoints
    .filter(e => e.transport === 'ssh' && e.host).map(e => ({
      value:n.id + '/' + e.id, name:n.name, host:e.host, label:n.name + ' · ' + e.host,
    })))
  function add() {
    const next = [...rows]
    for (const id of selected) {
      const item = choices.find(v => v.value === id)
      if (!item) continue
      const host = item.host.includes(':') && !item.host.startsWith('[') ? '[' + item.host + ']' : item.host
      const suffix = port === (protocol === 'http' ? 80 : 443) ? '' : ':' + port
      const url = protocol + '://' + host + suffix
      if (!next.some(v => v.url === url)) next.push({ name:item.name, url })
    }
    if (next.length > 100) { notify('最多登记 100 条访问地址，请减少本次选择。'); return }
    notify(next.length > rows.length ? '已添加 ' + (next.length - rows.length) + ' 条地址' : '地址已存在或服务器不可用')
    set(next); mark([])
  }
  function move(index: number, delta: number) {
    const next = [...rows]
    next.splice(index + delta, 0, ...next.splice(index, 1))
    set(next)
  }
  return <Panel title="访问地址" extra={<div className={s.actions}>
    {!manualOnly && <Button onClick={() => select(!generate)}>{generate ? '收起生成器' : '按服务器生成'}</Button>}
    <Button disabled={rows.length >= 100} onClick={() => set([...rows, { name:'', url:'' }])}>手动添加地址</Button>
  </div>}>
    <div className={s.stack}>
      {generate && <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>服务器地址<Select mode="multiple" showSearch={{ optionFilterProp:'label' }} aria-label="生成地址的服务器" options={choices} value={selected}
            placeholder="选择项目已关联的服务器" onChange={mark} /></label>
          <label className={s.field}>协议<Select aria-label="访问协议" value={protocol}
            options={['http','https'].map(value => ({ value, label:value.toUpperCase() }))} onChange={v => {
              if (port === 80 || port === 443) changePort(v === 'http' ? 80 : 443)
              scheme(v)
            }} /></label>
          <label className={s.field}>访问端口<InputNumber aria-label="访问端口" min={1} max={65535} precision={0} value={port} onChange={changePort} /></label>
        </div>
        <div className={s.actions}>
          <Button onClick={add} disabled={!selected.length || !port || port < 1 || port > 65535}>加入地址列表</Button>
          {(!choices.length || servers.error) && <span className={s.muted}>需要已关联且有权查看的服务器地址，也可以手动添加。</span>}
          <span role="status">{message}</span>
        </div>
      </div>}
      {rows.map((row, i) => {
        const change = (value: ProjectServiceAddress) => set(rows.map((r, j) => j === i ? value : r))
        return <div key={i} role="group" aria-label={'第 ' + (i + 1) + ' 条地址'} className={css.address}>
          <label className={s.field}>地址名称<Input aria-label="地址名称" value={row.name} maxLength={100}
            placeholder="例如 内网管理台" onChange={e => change({ ...row, name:e.target.value })} /></label>
          <label className={s.field}>地址<Input aria-label="访问地址" placeholder="https://example.com" maxLength={2048} value={row.url}
            onChange={e => change({ ...row, url:e.target.value })} /></label>
          <div className={s.actions}>
            <Button aria-label={'上移第 ' + (i + 1) + ' 条地址'} disabled={!i} icon={<ArrowUpOutlined />} onClick={() => move(i,-1)} />
            <Button aria-label={'下移第 ' + (i + 1) + ' 条地址'} disabled={i + 1 === rows.length} icon={<ArrowDownOutlined />} onClick={() => move(i,1)} />
            <Button danger aria-label={'删除第 ' + (i + 1) + ' 条地址'} icon={<DeleteOutlined />} onClick={() => set(rows.filter((_, j) => i !== j))} />
          </div>
        </div>
      })}
      {!!rows.length && <div className={s.muted}>地址按列表顺序展示。请使用不含登录凭据和密钥的 HTTP 或 HTTPS 地址。</div>}
    </div>
  </Panel>
}

export default function ServiceEditor({ client, initial, detail, saved, close, registrationOnly, chain }: {
  client:Client; initial:ProjectService; detail:ProjectDetail; saved:(result:ProjectServiceResult, machine?:ProjectUse) => void; close:() => void
  registrationOnly?:boolean
  chain?: { refresh: () => void; busy: boolean; failed: boolean }
}) {
  const [edit, set] = useState<ProjectService>({ ...initial, serviceType:initial.serviceType || 'API' })
  const [custom, customize] = useState(!!initial.service)
  const products = useQuery(client, 'deliveryProductDefinitions', { id:initial.projectId }, !chain)
  const [machine, select] = useState<string>()
  const [verified, verify] = useState('')
  const [requestId] = useState(newRequestId)
  const action = useAction()
  const { params } = useNavigation()
  const environment = params.get('environment')
  const options = machines(detail).filter(v => !environment || v.use.environment === environment)
  const selected: ProjectUse | undefined = registrationOnly ? undefined : options.find(o => o.value === machine)?.use
  const config = selected && { id:'', revision:0, projectId:initial.projectId, service:edit.service, name:edit.name.trim(), machine:selected }
  const addresses = edit.addresses ?? []
  const invalid = addresses.findIndex(row => !row.name.trim() || !webAddress(row.url.trim()))
  const duplicate = new Set(addresses.map(v => v.url.trim())).size < addresses.length
  const keyOK = serviceKey.test(edit.service)
  const valid = !edit.repositories?.some(v => !validServicePath(v.path)) && !!edit.name.trim() && keyOK && invalid < 0 && !duplicate &&
    (!machine || !!selected) && (!chain || !!config && !chain.busy && !chain.failed && verified === JSON.stringify(config))
  const save = () => action.run(async () => {
    if (!valid) return
    const result = await client.call('projectServiceApply', { ...edit, name:edit.name.trim(),
      ...(selected && { machine:selected, requestId }) })
    saved(result, selected)
  })
  useDraft(true)
  return <div className={s.stack}>
    <Panel title={initial.revision ? '编辑服务' : '登记服务'}>
      <div className={s.stack} inert={action.busy}>
        <div className={s.fields}>
          <label className={s.field}>服务名称<Input aria-label="服务名称" autoFocus value={edit.name} placeholder="例如 订单接口" maxLength={100}
            onChange={e => {
              const name = e.target.value
              const alias = name.trim().toLowerCase().replace(/[\s-]+/g,'_')
              set({ ...edit, name, ...(!custom && (registrationOnly || chain) && { service:serviceKey.test(alias) ? alias : '' }) })
            }} /></label>
          <label className={s.field}>服务标识<Input aria-label="服务标识" value={edit.service} placeholder="orders_api" maxLength={40}
            disabled={!!edit.revision || !!initial.service} onChange={e => {customize(true);set({ ...edit, service:e.target.value })}} /></label>
          <label className={s.field}>服务类型<Select aria-label="服务类型" value={edit.serviceType} onChange={serviceType => set({ ...edit, serviceType })}
            options={Object.entries(serviceTypes).map(([value,label]) => ({ value,label }))} /></label>
        </div>
        <div className={s.muted}>标识用作部署目录名，保存后固定。以小写字母开头，可含数字和下划线。</div>
        {!chain && <>
        <label className={s.field}>说明<Input.TextArea aria-label="服务说明" autoSize={{ minRows:2, maxRows:6 }} value={edit.description}
          maxLength={500} onChange={e => set({ ...edit, description:e.target.value })} /></label>
        <label className={s.field}>服务标签<Select aria-label="服务标签" mode="tags" value={edit.tags ?? []}
          tokenSeparators={[',','，']} placeholder="可选，输入后回车，例如 内网、监控"
          onChange={tags => set({ ...edit,tags })} /></label>
        <ServiceRepositories client={client} projectId={initial.projectId} rows={edit.repositories ?? []}
          update={repositories => set({ ...edit, repositories })} />
        <label className={s.field}>关联产物<Select aria-label="关联产物" showSearch={{ optionFilterProp:'label' }} mode="multiple" value={edit.products ?? []}
          onChange={products => set({ ...edit, products })} placeholder="可选，按部署优先顺序选择"
          options={products.data?.items.map(({product:p}) => ({ value:p.name, label:p.name + ' · ' + (p.kind === 'image' ? '镜像' : p.path) }))} /></label>
        {products.error && <Alert type="warning" title={products.error} action={<Button onClick={products.reload}>重试</Button>} />}
        </>}
        {!registrationOnly && !initial.revision && !initial.service && <div className={s.stack}>
          <label className={s.field}>{chain ? '环境与部署服务器' : '首个实例'}<Select aria-label="首个部署服务器" allowClear showSearch={{ optionFilterProp:'label' }}
            placeholder={chain ? '选择项目中允许自动化的服务器' : '可选，保存后也可绑定多台服务器'} options={options}
            value={!chain || selected ? machine : undefined} onChange={select} disabled={chain?.busy} /></label>
          {chain ? <div className={s.actions}>
            <Button size="small" loading={chain.busy} onClick={() => { select(undefined); chain.refresh() }}>刷新可选服务器</Button>
            <PageLink to="servers" label="前往服务器管理" newTab />
            {!options.length && <PageLink to="projects" params={{project:initial.projectId, tab:'resources'}} label="查看项目资源授权" newTab />}
            {machine && !selected && <span role="alert">原服务器或授权已变化，请重新选择。</span>}
            {!options.length && <span>当前没有符合条件的服务器，请核对项目环境、资源关联与自动化权限。</span>}
          </div> : !options.length && <div className={s.actions}><span className={s.muted}>此环境暂无可选服务器。可先保存服务，再选择服务器关联。</span>
            <PageLink to="servers" label="前往服务器管理" newTab /></div>}
          {config && <TargetPreview client={client} ready={keyOK && !!edit.name.trim()} config={config} verified={chain && verify} />}
        </div>}
      </div>
    </Panel>
    {!chain && <AddressFields client={client} detail={detail} rows={addresses} set={addresses => set({ ...edit, addresses })} manualOnly={registrationOnly} />}
    {invalid >= 0 && <Alert type="warning" title={'请补全第 ' + (invalid + 1) + ' 条地址的名称和 HTTP(S) 地址，移除登录凭据。'} />}
    {duplicate && <Alert type="warning" title="访问地址不能重复。" />}
    {action.error && <Alert type="error" title={action.error} description={chain ? '请核对服务标识、服务器用途和项目权限。若提交结果不明，请先查看项目服务。' : machine ? '请核对服务器配置，或清除首个实例后先保存服务。' : undefined} />}
    <div className={s.actions}>
      <Button type="primary" loading={action.busy} disabled={!valid} onClick={() => void save()}>{chain ? '保存并选用实例' : '保存服务'}</Button>
      <Button disabled={action.busy} onClick={close}>取消</Button>
    </div>
  </div>
}
