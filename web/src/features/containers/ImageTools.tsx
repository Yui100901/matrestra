import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Modal, Select, Tag } from 'antd'
import { DownloadOutlined, UploadOutlined } from '@ant-design/icons'
import { reason, type Client } from '../../api/client'
import type { ContainerHost, ContainerInventory, ContainerOperation, ContainerPreview, ImageArchivePreview } from '../../api/generated'
import { BundleContents, BundleDownload, bundleLimit, saveArchive, shortImage as short, useArchiveGrant } from './ArchiveBundle'
import { heldBy } from './assetReferences'
import { useAction } from '../../patterns/useAction'
import { active, Code, kind, stage, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; host: ContainerHost; hosts: ContainerHost[]; inventory?: ContainerInventory
  open: (id: string) => void; changed: () => void
}

type Mode = 'import' | 'export' | 'remove' | 'protect_image' | 'unprotect_image' | 'pull'
type Row = { label: string; op?: ContainerOperation; status: string }

export function ArchiveDownload({ client, item }: { client: Client; item: ContainerOperation }) {
  const allowed = useArchiveGrant(client, item)
  const { run, busy, error } = useAction()
  if (!allowed) return null
  return <>
    <Button icon={<DownloadOutlined aria-hidden />} loading={busy} onClick={() => void run(async () => {
      const blob = await client.call('imageArchiveDownload', { projectId:item.projectId, id:item.id, revision:item.revision })
      if (blob.size !== item.bytes) throw new Error('archive size')
      saveArchive(blob, 'image-' + short(item.image) + '.tar')
    })}>下载镜像归档</Button>
    {error && <Alert type="error" title={error} />}
  </>
}

export function ImageTools(props: Props) {
  const [mode, choose] = useState<Mode>()
  return <>
    <Button icon={<UploadOutlined aria-hidden />} onClick={() => choose('import')}>导入镜像归档</Button>
    {!!props.host.registry && props.host.stage === 'test' && <Button onClick={() => choose('pull')}>批量同步</Button>}
    <Button disabled={!props.inventory?.images.length} onClick={() => choose('export')}>批量导出与回收</Button>
    {mode && <Batch key={props.host.targetId} {...props} initial={mode} close={() => choose(undefined)} />}
  </>
}

export function ArchiveDistribution({client, hosts, item, open, changed}: Omit<Props,'host'|'inventory'> & { item: ContainerOperation }) {
  const [visible, show] = useState(false)
  return <>
    <Button type="primary" onClick={() => show(true)}>导入到服务器</Button>
    {visible && <Batch client={client} host={item.host} hosts={hosts} open={open} changed={changed}
      initial="import" existing={item} close={()=>show(false)}/>}
  </>
}

function Batch({client,host,hosts,inventory,open,changed,initial,close,existing}: Props & {initial: Mode; close: () => void; existing?:ContainerOperation}) {
  const [mode, change] = useState(initial)
  const [picked, select] = useState<string[]>(initial === 'pull' || initial === 'import' && !existing ? [host.targetId] : [])
  const [file, attach] = useState<File>()
  const [multiple, bundle] = useState(false)
  const [contents, inspect] = useState<ImageArchivePreview>()
  const [packages, pick] = useState<string[]>([])
  const [source, save] = useState<ContainerOperation | undefined>(existing)
  const [refs, edit] = useState('')
  const [age, retain] = useState(0)
  const tags = [...new Set(refs.split(/\s+/).filter(Boolean))]
  const valid = tags.length && tags.every(v=>/^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(v))
  const [rows, update] = useState<Row[]>([])
  const [complete, done] = useState(false)
  const { run, busy, error, clear } = useAction()
  const importing = mode === 'import'
  const pulling = mode === 'pull'
  const distributing = importing || pulling
  const locations = hosts.filter(v => !v.disabledImages && v.platform === host.platform && v.projectId === host.projectId &&
    (host.stage !== 'production' || v.stage === 'production') && (!pulling || v.stage === 'test' && v.registry === host.registry))
  const selected = locations.filter(v => picked.includes(v.targetId))
  const images = inventory?.images ?? []
  const used = new Set(inventory?.containers.map(v => v.image))
  const excluded = (v: typeof images[number]) => {
    if (mode === 'protect_image' && v.protected) return '已保护'
    if (mode === 'unprotect_image' && !v.protected) return '未保护'
    if (mode !== 'remove') return ''
    if (heldBy(v)) return heldBy(v)
    if (v.protected) return '保留保护'
    if (used.has(v.id)) return '容器引用中'
    if (v.tags.length > 1) return '多个标签'
    if (age && (!v.createdAt || v.createdAt > Date.now() - age*86400000)) return '保留期内或时间未知'
    return ''
  }
  const available = images.filter(v=>!excluded(v))
  const toggle = (id: string) => select(old => old.includes(id) ? old.filter(v => v !== id) : [...old, id])
  const prepared = rows.some(row => row.op?.host.stage === 'test')
  const exit = () => { close(); if (source || contents || rows.length) changed() }
  const preview = () => void run(async () => {
    let pkg = source
    if (importing && multiple && !contents) {
      if (!file || file.size > bundleLimit) return
      const value = await client.call('imageBundleUpload', { target: target(host), file })
      if (value.bytes !== file.size) throw new Error('archive size')
      inspect(value)
      pick(value.items.flatMap(v => v.packageId ? [v.packageId] : []))
      return
    }
    if (importing && !pkg && !multiple) {
      if (!file) return
      pkg = await client.call('imageArchiveUpload', { target: target(host), file })
      save(pkg)
    }
    const list: Row[] = []
    async function add(location: ContainerHost, label: string, image = '', tag = '', manifest = '', packageId = pkg?.packageId || '') {
      client.signal.throwIfAborted()
      const req: ContainerPreview = { target:target(location), kind:mode, image, tag, manifest, packageId,
        name:'', containerId:'', reason:importing ? '导入已核验的离线镜像' : '批量' + kind[mode] }
      try {
        const op = await client.call('containerPreview', req)
        list.push({ label, op, status:op.host.stage === 'production' ? '待逐项确认' : '待确认' })
      } catch (e) {
        list.push({ label, status:reason(e) })
      }
    }
    if (pulling) {
      for (const tag of tags) {
        client.signal.throwIfAborted()
        try {
          // Pin once on the source. Each destination's own binding must
          // resolve the same tag to that exact manifest during preview.
          const pin = await client.call('containerResolve', { target:target(host), policyRevision:host.policyRevision, tag })
          for (const v of selected) await add(v, v.name+' · '+tag,'',tag,pin.digest)
        } catch (e) { list.push({label:tag, status:reason(e)}) }
      }
    } else if (importing && contents) {
      for (const item of contents.items) {
        if (!item.packageId || !packages.includes(item.packageId)) continue
        for (const v of selected) await add(v, v.name + ' · ' + short(item.image), '', '', '', item.packageId)
      }
    } else if (importing) {
      for (const v of selected) await add(v,v.name)
    } else {
      for (const v of available.filter(v=>picked.includes(v.id))) await add(host,(v.tags[0] || '无标签')+' · '+short(v.id),v.id)
    }
    update(list)
  })

  const execute = () => void run(async () => {
    done(true)
    const results = rows.slice()
    const pending = new Set<string>()
    for (const [index,row] of rows.entries()) {
      const op = row.op
      if (!op || op.host.stage !== 'test') continue
      client.signal.throwIfAborted()
      const status = (value: string) => {
        results[index] = { ...row, status:value }
        update(results.slice())
      }
      if (pending.has(op.host.engine)) { status('该引擎有未完成操作，未提交'); continue }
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
        results[index] = { ...row, op: v, status: v.state === 'success' ? '已完成' : active(v) ? '执行中，请查看记录' : '请核对结果' }
        update(results.slice())
        if (active(v) || v.state === 'review') pending.add(op.host.engine)
      } catch (e) { pending.add(op.host.engine); status(reason(e)) }
    }
  })

  return <Modal open width={620} title={pulling ? '批量同步仓库镜像' : existing ? '分发镜像包' : importing ? '导入镜像归档' : '批量导出与回收'} onCancel={exit}
    closable={!busy} keyboard={!busy} mask={{closable:false}} footer={<div className={s.actions}>
      {!rows.length && <Button type="primary" loading={busy} disabled={!picked.length || importing && !source && !file || pulling && !valid || distributing && !selected.length ||
        multiple && (!!file && file.size > bundleLimit || !!contents && !packages.length)}
        onClick={preview}>{pulling || existing || contents ? '预览分发' : multiple ? '校验归档清单' : importing ? '上传并预览' : '预览所选镜像'}</Button>}
      {!!rows.length && prepared && !complete && <Button type="primary" danger={mode === 'remove' || mode === 'unprotect_image'} loading={busy} onClick={execute}>
        确认{kind[mode]}</Button>}
      <Button disabled={busy} onClick={exit}>{complete || rows.length ? '关闭' : '取消'}</Button>
    </div>}>
    <div className={s.stack}>
      <div><strong>{host.name}</strong> · {host.platform} · {stage(host)}</div>
      {!!rows.length ? <>
        <Alert type={mode === 'remove' ? 'warning' : 'info'} title={kind[mode] + ' · ' + rows.length + ' 项'}
          description={complete ? '可到操作记录查看每项结果。' : '确认后按顺序提交已通过预览的测试目标。生产目标需逐项打开详情确认执行。'} />
        {source && <Code label="镜像摘要" value={source.image} />}
        {contents && <Code label="文件 SHA-256" value={contents.digest} />}
        {mode === 'export' && complete && !busy && <BundleDownload client={client} items={rows.flatMap(v => v.op ? [v.op] : [])} />}
        {rows.map((row, i) => <div key={i} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{row.label}</strong>{pulling && row.op && <Code label="清单摘要" value={row.op.manifest}/>}<div>{row.status}</div></div>
          {row.op && <Button disabled={busy} onClick={() => {close();open(row.op!.id)}}>操作详情</Button>}
        </div>)}
      </> : distributing ? <>
        {pulling ? <>
          <div className={s.note}>使用与来源相同的仓库和平台。每个目标均以自己的仓库权限重新核验清单摘要。</div>
          <Code label="源仓库" value={host.registry}/>
          <label className={s.field}>镜像标签（每行一个）
            <Input.TextArea rows={4} aria-label="镜像标签" disabled={busy} value={refs} placeholder={'v1.0\nv1.1'} onChange={e=>edit(e.target.value)}/>
          </label>
          {!!refs.trim() && !valid && <Alert type="warning" title="每行填写 1 到 128 个字符的标签，无需仓库前缀。"/>}
        </> : existing ? <>
          <Code label="镜像包" value={existing.packageId}/>
          <Code label="镜像摘要" value={existing.image}/>
          <div className={s.note}>将已有归档导入所选同平台服务器。保留目标已有标签，不会启动容器。</div>
        </> : <>
        <div className={s.note}>支持 docker save 生成的 .tar 和 .tar.gz 文件。可先核验归档清单，再选择要导入的镜像。原归档标签不会覆盖已有镜像。</div>
        <Checkbox disabled={busy || !!contents || /\.(tgz|gz)$/i.test(file?.name ?? '')} checked={multiple}
          onChange={e => { bundle(e.target.checked); clear(); save(undefined) }}>多镜像或 gzip 归档 · 最大 2 GiB</Checkbox>
        <label className={s.field}>镜像归档<input type="file" aria-label="镜像归档" style={{maxWidth:'100%'}} disabled={busy}
          onChange={e => {
            const file = e.target.files?.[0]
            clear(); save(undefined); inspect(undefined); pick([]); attach(file)
            if (/\.(tgz|gz)$/i.test(file?.name ?? '')) bundle(true)
          }} /></label>
        {multiple && file && file.size > bundleLimit && <Alert type="error" title="多镜像或压缩归档不得超过 2 GiB。" />}
        {contents && <BundleContents value={contents} checked={packages} change={pick} busy={busy} />}
        </>}
        <strong>目标服务器 · 已选 {selected.length} 台</strong>
        {!locations.length && <Alert type="warning" title="没有同项目、同平台并有镜像权限的可用服务器。"/>}
        {locations.length>1 && <Checkbox checked={selected.length===locations.length} disabled={busy}
          onChange={e=>select(e.target.checked?locations.map(v=>v.targetId):[])}>选择全部可用服务器</Checkbox>}
        {locations.map(v => <Checkbox key={v.targetId} checked={picked.includes(v.targetId)} disabled={busy} onChange={() => toggle(v.targetId)}>
          {v.name} · {stage(v)}</Checkbox>)}
      </> : <>
        <Select aria-label="批量镜像操作" value={mode} disabled={busy} onChange={v => { change(v); select([]); retain(0); clear() }}
          options={[{value:'export',label:'导出为独立镜像包'},{value:'remove',label:'回收未使用镜像'},{value:'protect_image',label:'启用保留保护'},{value:'unprotect_image',label:'解除保留保护'}]} />
        <div className={s.muted}>{mode === 'remove' ? '仅可选择无保护、无容器引用且至多有一个标签的镜像。删除后无法撤销。' :
          mode==='export' ? '每项独立核验。完成后可合并下载、分别下载或导入其他服务器。' : '保留保护生效后无法在平台回收所选镜像。'}</div>
        {mode==='remove' && <Select aria-label="保留近期镜像" disabled={busy} value={age} onChange={v=>{retain(v);select([])}}
          options={[0,7,30,90].map(value=>({value,label:value?'保留最近 '+value+' 天内创建的镜像':'不限镜像创建时间'}))}/>}
        <Checkbox disabled={busy || !available.length} checked={!!available.length && available.length===picked.length}
          onChange={e=>select(e.target.checked ? available.map(v=>v.id) : [])}>选择全部可用镜像 · {available.length} 项</Checkbox>
        {images.map(item => {
          const blocked=excluded(item)
          return <Checkbox key={item.id} checked={picked.includes(item.id)} disabled={busy || !!blocked} onChange={() => toggle(item.id)}>
            <span className={s.wrap}>{item.tags[0] || '无标签'} · {short(item.id)}</span>{blocked && <Tag>{blocked}</Tag>}
          </Checkbox>
        })}
      </>}
      {error && <Alert type="error" title={error} description="请核对归档格式、平台和目标授权。" />}
    </div>
  </Modal>
}
