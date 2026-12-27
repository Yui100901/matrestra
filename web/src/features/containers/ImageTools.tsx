import { useState } from 'react'
import { Alert, Button, Checkbox, Modal, Select, Tag } from 'antd'
import { DownloadOutlined, UploadOutlined } from '@ant-design/icons'
import { reason, type Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerOperation, ContainerPreview } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { active, Code, kind, stage, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; host: ContainerHost; hosts: ContainerHost[]; inventory?: ContainerInventory
  open: (id: string) => void; changed: () => void
}

type Mode = 'import' | 'export' | 'remove'
type Row = { label: string; op?: ContainerOperation; status: string }
const short = (v:string) => v.replace(/^sha256:/, '').slice(0,12)

export function ArchiveDownload({ client, item }: { client: Client; item: ContainerOperation }) {
  const grants = useRead(client, 'capabilities', !!item.projectId)
  const server = useQuery(client,'serverDocker',{id:item.host.targetId.slice('server.'.length)}, !item.projectId)
  const { run, busy, error } = useAction()
  if (item.projectId ? !grants.data?.objects.some(v => v.module === 'containers' && v.id === item.projectId && v.actions.includes('containers.archive')) : !server.data?.canArchive) return null
  return <>
    <Button icon={<DownloadOutlined aria-hidden />} loading={busy} onClick={() => void run(async () => {
      const blob = await client.call('imageArchiveDownload', { projectId:item.projectId, id:item.id, revision:item.revision })
      if (blob.size !== item.bytes) throw new Error('archive size')
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = 'image-' + short(item.image) + '.tar'
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 60000)
    })}>下载镜像归档</Button>
    {error && <Alert type="error" title={error} />}
  </>
}

export function ImageTools(props: Props) {
  const [mode, choose] = useState<Mode>()
  return <>
    <Button icon={<UploadOutlined aria-hidden />} onClick={() => choose('import')}>导入镜像归档</Button>
    <Button disabled={!props.inventory?.images.length} onClick={() => choose('export')}>批量导出与回收</Button>
    {mode && <Batch key={props.host.targetId} {...props} initial={mode} close={() => choose(undefined)} />}
  </>
}

function Batch({client,host,hosts,inventory,open,changed,initial,close}: Props & {initial: Mode; close: () => void}) {
  const [mode, change] = useState(initial)
  const [picked, select] = useState<string[]>(initial === 'import' ? [host.targetId] : [])
  const [file, attach] = useState<File>()
  const [source, save] = useState<ContainerOperation>()
  const [rows, update] = useState<Row[]>([])
  const [complete, done] = useState(false)
  const { run, busy, error, clear } = useAction()
  const importing = mode === 'import'
  const locations = hosts.filter(v => !v.disabledImages && v.platform === host.platform && (host.stage !== 'production' || v.stage === 'production'))
  const selected = locations.filter(v => picked.includes(v.targetId))
  const images = inventory?.images ?? []
  const used = new Set(inventory?.containers.map(v => v.image))
  const toggle = (id: string) => select(old => old.includes(id) ? old.filter(v => v !== id) : [...old, id])
  const prepared = rows.some(row => row.op?.host.stage === 'test')
  const exit = () => { close(); if (source || rows.length) changed() }
  const preview = () => void run(async () => {
    let pkg = source
    if (importing && !pkg) {
      if (!file) return
      pkg = await client.call('imageArchiveUpload', { target: target(host), file })
      save(pkg)
    }
    const list: Row[] = []
    const pending = importing ? selected.map(v => ({ location: v, image: '', label: v.name })) :
      images.filter(v => picked.includes(v.id)).map(v => ({ location: host, image: v.id, label: (v.tags[0] || '无标签') + ' · ' + short(v.id) }))
    for (const v of pending) {
      client.signal.throwIfAborted()
      const req: ContainerPreview = { target:target(v.location), kind:mode, image:v.image, packageId:pkg?.packageId || '',
        name:'', containerId:'', reason:importing ? '导入已核验的离线镜像' : '批量' + kind[mode] }
      try {
        const op = await client.call('containerPreview', req)
        list.push({ label:v.label, op, status:op.host.stage === 'production' ? '待逐项确认' : '待确认' })
      } catch (e) {
        list.push({ label:v.label, status:reason(e) })
      }
    }
    update(list)
  })

  const execute = () => void run(async () => {
    done(true)
    const results = rows.slice()
    for (const [index,row] of rows.entries()) {
      const op = row.op
      if (!op || op.host.stage !== 'test') continue
      client.signal.throwIfAborted()
      const status = (value: string) => {
        results[index] = { ...row, status:value }
        update(results.slice())
      }
      status('正在提交')
      try {
        const change = { projectId: op.projectId, id: op.id, revision: op.revision, action: 'execute', comment: '' }
        const impact = await client.call('containerDecisionPreview', change)
        if (impact.requiresProof) { status('请在详情中复核'); continue }
        const { token } = await client.call('containerReview', { change })
        let v = await client.call('containerApply', { change, token })
        status('已提交')
        // Do not submit another mutation on this engine until its lock is released.
        for (let n = 0; active(v) && n < 60; n++) {
          await new Promise(resolve => window.setTimeout(resolve, 1000))
          const page = op.projectId ? await client.call('containerList', { projectId:op.projectId, id:op.id, offset:0 })
            : await client.call('serverDockerRecords', { serverId:op.host.targetId.slice('server.'.length), id:op.id, offset:0 })
          if (!page.items[0]) throw new Error('operation unavailable')
          v = page.items[0]
        }
        status(v.state === 'success' ? '已完成' : active(v) ? '执行中，请查看记录' : '请核对结果')
        if (active(v) && !importing) break
      } catch (e) { status(reason(e)) }
    }
  })

  return <Modal open width={620} title={importing ? '导入镜像归档' : '批量导出与回收'} onCancel={exit}
    closable={!busy} keyboard={!busy} mask={{closable:false}} footer={<div className={s.actions}>
      {!rows.length && <Button type="primary" loading={busy} disabled={!picked.length || importing && !file}
        onClick={preview}>{importing ? '上传并预览' : '预览所选镜像'}</Button>}
      {!!rows.length && prepared && !complete && <Button type="primary" danger={mode === 'remove'} loading={busy} onClick={execute}>
        确认{kind[mode]}</Button>}
      <Button disabled={busy} onClick={exit}>{complete || rows.length ? '关闭' : '取消'}</Button>
    </div>}>
    <div className={s.stack}>
      <div><strong>{host.name}</strong> · {host.platform} · {stage(host)}</div>
      {!!rows.length ? <>
        <Alert type={mode === 'remove' ? 'warning' : 'info'} title={kind[mode] + ' · ' + rows.length + ' 项'}
          description={complete ? '可到操作记录查看每项结果。' : '确认后按顺序提交已通过预览的测试目标。生产目标需逐项打开详情确认执行。'} />
        {source && <Code label="镜像摘要" value={source.image} />}
        {rows.map((row, i) => <div key={i} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{row.label}</strong><div>{row.status}</div></div>
          {row.op && <Button disabled={busy} onClick={() => {close();open(row.op!.id)}}>操作详情</Button>}
        </div>)}
      </> : importing ? <>
        <div className={s.note}>选择 docker save 生成的单镜像 tar 文件。先核验配置和镜像层，再按摘要导入。原归档标签不会覆盖已有镜像，导入后可添加新标签。</div>
        <label className={s.field}>镜像归档<input type="file" aria-label="镜像归档" style={{maxWidth:'100%'}} disabled={busy}
          onChange={e => { clear(); save(undefined); attach(e.target.files?.[0]) }} /></label>
        <strong>导入服务器</strong>
        {locations.map(v => <Checkbox key={v.targetId} checked={picked.includes(v.targetId)} disabled={busy} onChange={() => toggle(v.targetId)}>
          {v.name} · {stage(v)}</Checkbox>)}
      </> : <>
        <Select aria-label="批量镜像操作" value={mode} disabled={busy} onChange={v => { change(v); select([]); clear() }}
          options={[{value:'export',label:'导出为独立镜像包'},{value:'remove',label:'回收未使用镜像'}]} />
        <div className={s.muted}>{mode === 'remove' ? '仅可选择无容器引用且至多有一个标签的镜像。删除后无法撤销。' : '导出后可以下载归档，或导入项目内的其他服务器。'}</div>
        {images.map(item => {
          const blocked = mode === 'remove' && (item.protected || used.has(item.id) || item.tags.length > 1)
          return <Checkbox key={item.id} checked={picked.includes(item.id)} disabled={busy || blocked} onChange={() => toggle(item.id)}>
            <span className={s.wrap}>{item.tags[0] || '无标签'} · {short(item.id)}</span>{blocked && <Tag>{item.protected?'保留保护':used.has(item.id)?'容器引用中':'多个标签'}</Tag>}
          </Checkbox>
        })}
      </>}
      {error && <Alert type="error" title={error} description="请核对归档格式、平台和目标授权。" />}
    </div>
  </Modal>
}
