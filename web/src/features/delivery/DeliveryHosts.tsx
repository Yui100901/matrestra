import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Popconfirm, Radio, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeliveryHost, DeliveryHostInput, Project } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { LoadState, Panel } from '../../ui'
import ProjectServerPicker from './ProjectServerPicker'
import { ProjectLink } from './ProjectLink'
import { machines } from './machines'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

function Role({ client, nodeId, project, role, revision, saved }: {
  client: Client; nodeId: string; project: string; role?: DeliveryHost; revision: number; saved: () => void
}) {
  const [edit, set] = useState<DeliveryHostInput>()
  const { busy, error, clear, run } = useAction()
  useDraft(!!edit)
  const apply = (value: DeliveryHostInput, remove = false) => void run(async () => {
    const host = value.deploy ? value : { nodeId, build: value.build, deploy: false }
    await client.call('deliverySettingsApply', { revision, host, remove })
    set(undefined)
    saved()
  })
  const valid = edit && (edit.build || edit.deploy) && (!edit.deploy ||
    edit.root?.startsWith('/') && (edit.stage !== 'production' || !edit.build && edit.probe?.startsWith('/')))
  return <div className={s.stack}>
    {!edit && <>
      <div>{role ? <>
        {role.build && <Tag color="blue">构建</Tag>}
        {role.deploy && <Tag color="green">{role.stage === 'production' ? '生产部署' : '测试部署'}</Tag>}
        {role.user} {role.root}
      </> : <span className={s.muted}>尚未在控制台配置用途</span>}</div>
      {role && <div className={s.code}>{role.fingerprint}</div>}
      <div className={s.actions}>
        <Button type={role ? 'default' : 'primary'} onClick={() => {
          clear(); set({ nodeId, build: role?.build ?? true, deploy: role?.deploy ?? true,
            root: role?.root || '/srv/releases', stage: role?.stage || 'test', probe: role?.probe || '' })
        }}>{role ? '编辑用途' : '设置用途'}</Button>
        {role?.build && <ProjectLink project={project} panel="builds" label="构建配置" />}
        {role?.deploy && <ProjectLink project={project} panel="services" label="绑定服务" />}
        {role && <Popconfirm title="移除当前空间的主机用途？" description={role.stage === 'production' ? '将解除生产保护，请确认该机已停止承载生产服务。' : '引用此策略的构建和部署需要重新配置。不会删除节点和已部署的文件。'}
          okText="移除" cancelText="取消" onConfirm={() => apply({ nodeId, build: false, deploy: false }, true)}>
          <Button danger disabled={busy}>移除用途</Button>
        </Popconfirm>}
      </div>
    </>}
    {edit && <>
      <div className={s.actions}>
        <Checkbox checked={edit.build} disabled={edit.deploy && edit.stage === 'production'} onChange={e => set({ ...edit, build: e.target.checked })}>构建</Checkbox>
        <Checkbox checked={edit.deploy} onChange={e => set({ ...edit, deploy: e.target.checked, stage: edit.build ? 'test' : edit.stage })}>部署</Checkbox>
      </div>
      {edit.deploy && <>
        <Radio.Group value={edit.stage} onChange={e => set({ ...edit, stage: e.target.value, build: e.target.value === 'production' ? false : edit.build })}>
          <Radio value="test">测试</Radio><Radio value="production">生产（独立审批）</Radio>
        </Radio.Group>
        <label className={s.field}>部署根目录<Input value={edit.root} onChange={e => set({ ...edit, root: e.target.value.trim() })} /></label>
        <label className={s.field}>健康检查程序{edit.stage === 'production' ? '（必填）' : '（选填）'}<Input value={edit.probe}
          placeholder="/usr/local/bin/check-release" onChange={e => set({ ...edit, probe: e.target.value.trim() })} /></label>
      </>}
      <div className={s.muted}>使用已核验指纹的非 root SSH 账号。用途对本空间生效，修改后需复核已有配置。
        {edit.build && edit.deploy && '同机运行时，构建脚本可能改写该账号的部署文件，请只运行受信任的代码。'}</div>
      <div className={s.actions}>
        {role?.stage === 'production' && (!edit.deploy || edit.stage !== 'production') ?
          <Popconfirm title="解除这台主机的生产保护？" description="会改变运维和交付限制。请确认该机已停止承载生产服务。"
            okText="解除保护并保存" cancelText="取消" onConfirm={() => apply(edit)}>
            <Button danger loading={busy} disabled={!valid}>保存用途</Button>
          </Popconfirm> :
          <Button type="primary" loading={busy} disabled={!valid} onClick={() => apply(edit)}>保存用途</Button>}
        <Button disabled={busy} onClick={() => { clear(); set(undefined) }}>取消</Button>
      </div>
    </>}
    {error && <Alert type="error" title={error} description="请核对 SSH 授权、主机指纹、非 root 账号、绝对路径及生产隔离要求。如果空间配置已经变更，请刷新后重试。" />}
  </div>
}

export default function DeliveryHosts({ client, project }: {client: Client; project: Project}) {
  const { params } = useNavigation()
  const service = params.get('service')
  const detail = useQuery(client, 'projectDetail', { id: project.id })
  const settings = useQuery(client, 'deliverySettings', {})
  const [notice, notify] = useState('')
  const refresh = () => { detail.reload(); settings.reload() }
  const options = detail.data ? machines(detail.data) : []
  const ids = new Set(options.map(o => o.use.target))
  const data = settings.data
  return <div className={s.stack}>
    <Panel title="接入服务器">
      <ProjectServerPicker client={client} project={project} onBound={refresh} />
    </Panel>
    <Panel title="构建与部署用途" extra={<Button onClick={refresh}>刷新用途</Button>}>
      <div className={s.stack}>
        {service && <ProjectLink project={project.id} panel="services" extra={{ service }} label="返回服务并绑定" />}
        {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
        {detail.error || settings.error ? <Alert type="error" title={detail.error || settings.error} /> :
          !detail.data || !data ? <LoadState state="loading" /> : <>
            {!ids.size && <span className={s.muted}>关联项目服务器后，在这里设置用途。一台测试服务器可以同时构建和部署。</span>}
            {!!ids.size && !data.canManage && <span>请空间管理员为服务器配置用途。已授权的服务器可直接用于构建和部署。</span>}
            <div className={css.cards}>{[...ids].map(id => {
              const role = data.hosts.find(v => v.managed && v.nodeId === id)
              return <article key={id} className={css.service}>
                <div className={s.actions}><strong className={s.grow}>{options.filter(v => v.use.target === id).map(v => v.label).join(' / ')}</strong>
                  <PageLink to="nodes" params={{ node: id, connect: '1' }} label="核对 SSH" newTab />
                </div>
                {data.canManage && <Role client={client} nodeId={id} project={project.id} role={role} revision={data.revision}
                  saved={() => { notify('已更新服务器用途。'); settings.reload() }} />}
              </article>
            })}</div>
            {data.hosts.some(v => !v.managed) && <span className={s.muted}>本空间另有安装预置的主机策略，沿用原配置。</span>}
            {data.canManage && data.hosts.some(v => v.managed && !ids.has(v.nodeId)) && <details>
              <summary>本空间其他已授权用途</summary>
              {data.hosts.filter(v => v.managed && !ids.has(v.nodeId)).map(role =>
                <div key={role.nodeId} className={css.service}>节点 {role.nodeId}
                  <Role client={client} nodeId={role.nodeId} project={project.id} role={role} revision={data.revision} saved={settings.reload} />
                </div>)}
            </details>}
          </>}
      </div>
    </Panel>
  </div>
}
