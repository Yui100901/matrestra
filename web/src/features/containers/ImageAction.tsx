import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerImage, ContainerOperation } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { Code, Hosts, kind, stage, target } from './Common'
import s from '../../patterns/Fields.module.css'

export type ImagePlan =
  | { kind: 'tag' | 'untag' | 'deploy' | 'remove' | 'export' | 'push'; image: ContainerImage; host: ContainerHost }
  | { kind: 'pull'; host: ContainerHost; tag: string; manifest: string }
  | { kind: 'import'; source: ContainerOperation }

const tagPattern = /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/
const localPattern = /^(?:[a-z0-9][a-z0-9.-]*:[0-9]{1,5}\/)?[a-z0-9]+(?:(?:[._/]|__|-+)[a-z0-9]+)*:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/

export default function ImageAction({ client, plan, hosts, close, open }: {
  client: Client; plan: ImagePlan; hosts: ContainerHost[]; close: () => void; open: (id: string) => void
}) {
  const [tag, edit] = useState('')
  const [reason, explain] = useState('')
  const [destination, select] = useState('')
  const { busy, error, run, clear } = useAction()
  const live = useRef(true)
  useEffect(() => {
    live.current = true
    return () => { live.current = false }
  }, [])
  useDraft(!!reason || !!tag || !!destination)
  const source = plan.kind === 'import' ? plan.source : undefined
  const options = source ? hosts.filter(h => !h.disabledImages && h.projectId === source.projectId && h.platform === source.host.platform &&
    (source.host.stage !== 'production' || h.stage === 'production')) : []
  const host = plan.kind === 'import' ? options.find(h => h.targetId === destination) : plan.host
  const image = 'image' in plan ? plan.image : undefined
  const title = kind[plan.kind]!
  const local = plan.kind === 'tag'
  const remote = plan.kind === 'push'
  const untag = plan.kind === 'untag'
  const deploy = plan.kind === 'deploy'
  const valid = deploy ? /^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$/.test(tag.trim()) && !/^[a-f0-9]{64}$/.test(tag.trim())
    : untag ? !!image && image.tags.length > 1 && image.tags.includes(tag)
    : local ? localPattern.test(tag.trim()) && !/^sha256:[0-9a-f]{64}$/.test(tag.trim()) && !image?.tags.includes(tag.trim())
    : !remote || tagPattern.test(tag.trim())

  function preview() {
    if (!host || !valid || busy) return
    void run(async () => {
      const v = await client.call('containerPreview', {
        kind: plan.kind, target: target(host), reason: reason.trim() || '控制台 · ' + title,
        containerId: '', packageId: source?.packageId ?? '', name: deploy ? tag.trim() : '', image: image?.id,
        tag: plan.kind === 'pull' ? plan.tag : local || remote || untag ? tag.trim() : undefined,
        manifest: plan.kind === 'pull' ? plan.manifest : undefined,
      })
      if (live.current) { close(); open(v.id) }
    })
  }

  return <Modal open title={title} onCancel={close} closable={!busy} keyboard={!busy} mask={{ closable: false }}
    footer={<div className={s.actions}>
      <Button type="primary" disabled={!host || !valid} loading={busy} onClick={preview}>预览影响</Button>
      <Button disabled={busy} onClick={close}>取消</Button>
    </div>}>
    <div className={s.stack}>
      {source && <>
        <div className={s.note}>来源 · {source.host.name} · {source.host.platform}
          <Code label="镜像包" value={source.packageId} />
          <Code label="包摘要" value={source.digest} />
        </div>
        {options.length ? <Hosts label="导入服务器" hosts={options} host={host} choose={id => { select(id); clear() }} />
          : <Alert type="warning" title="没有可导入的服务器" description="需要同一项目、同一平台的主机。生产镜像包只能导入生产主机。" />}
      </>}
      {host && <div className={s.note}>
        <strong>{host.name}</strong> · {stage(host)} · {host.platform}
        {image && <><div>{image.tags.join('、') || '无标签'}</div><Code label="镜像 ID" value={image.id} /></>}
        {(remote || plan.kind === 'pull') && <div>镜像仓库 · {host.registry}</div>}
        {plan.kind === 'pull' && <><div>标签 · {plan.tag}</div><Code label="清单摘要" value={plan.manifest} /></>}
      </div>}
      {untag && <div className={s.field}>移除哪个标签
        <Select aria-label="选择移除的标签" placeholder="选择已有标签" disabled={busy} options={image?.tags.map(value => ({ value, label:value }))}
          value={tag || undefined} onChange={v => { edit(v); clear() }} />
        <span className={s.muted}>将保留其他标签和镜像内容。</span>
      </div>}
      {deploy && <>
        <label className={s.field}>测试容器名
          <Input value={tag} maxLength={120} placeholder="orders-test" disabled={busy} onChange={e => { edit(e.target.value); clear() }} />
        </label>
        <Alert type="info" title="仅用于隔离试运行" description="使用镜像默认入口和健康检查，镜像不能声明数据卷。根文件系统只读，无网络、挂载和端口映射，启动后最多等待 60 秒。" />
      </>}
      {(local || remote) && <div className={s.field}>
        <label>{local ? '新镜像名称' : '仓库标签'}</label>
        <Input aria-label={local ? '新镜像名称' : '仓库标签'} value={tag} maxLength={local ? 255 : 128} disabled={busy}
          onChange={e => { edit(e.target.value); clear() }} placeholder={local ? 'team/orders:v2' : 'v2.0.1'} status={tag && !valid ? 'error' : undefined} />
        <span className={tag && !valid ? s.problem : s.muted}>{local
          ? '填写完整名称，包括小写仓库名和标签，例如 team/orders:v2。已有标签不会被覆盖。'
          : '只填写标签。预览时会核对当前仓库中的同名标签。'}</span>
      </div>}
      {plan.kind === 'export' && <span>导出后可从操作记录下载镜像包，或导入同项目的其他服务器。不会打包容器数据卷。</span>}
      {plan.kind === 'remove' && <Alert type="warning" title="将从当前引擎删除镜像" description="正在被容器引用或有多个标签的镜像不能删除。" />}
      {host?.stage === 'production' && <Alert type="warning" title="生产操作需要另一位成员批准后再执行。" />}
      <label className={s.field}>操作说明（可选）
        <Input.TextArea placeholder={'控制台 · ' + title} maxLength={500} rows={2} disabled={busy} value={reason}
          onChange={e => { explain(e.target.value); clear() }} />
      </label>
      {error && <Alert type="error" title={error} description="请核对目标、镜像和操作权限，刷新后重新预览。" />}
    </div>
  </Modal>
}
