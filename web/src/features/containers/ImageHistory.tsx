import { useState } from 'react'
import { Alert, Button, Modal, Select, Tag } from 'antd'
import { HistoryOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerImage, ImageBuildOrigin } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { Code, stamp, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; host: ContainerHost; image: ContainerImage; canImage?: boolean }

function Pages({ offset, more, move }: { offset: number; more: boolean; move: (value: number) => void }) {
  if (!offset && !more) return null
  return <div className={s.actions}>
    <Button disabled={!offset} onClick={() => move(offset - 50)}>上一页</Button>
    <Button disabled={!more} onClick={() => move(offset + 50)}>下一页</Button>
  </div>
}

function Origin({ client, host, origin: v, canImage }: Props & { origin: ImageBuildOrigin }) {
  const result = useQuery(client, 'deliveryArtifacts', { projectId: host.projectId, id: v.artifactId, offset: 0 })
  const a = result.data?.items.find(item => item.projectId === host.projectId && item.id === v.artifactId &&
    'sha256:' + item.digest === v.digest && item.platform === v.platform)
  return <div className={s.stack}>
    <div className={s.note}>
      <strong>镜像构建 · {v.host} · {v.platform}</strong> · {stamp(v.createdAt)}
      <Code label="构建记录" value={v.operationId} />
      <Code label="镜像构建运行" value={v.runId} />
      <div className={s.actions}>
        <PageLink to="engine" newTab params={{ graph: v.graph.id, version: String(v.graph.version), run: v.runId }} label={'查看镜像构建运行 · v' + v.graph.version} />
        <PageLink to="images" newTab params={{ project: host.projectId, view: 'records', operation: v.operationId }} label="查看构建记录" />
      </div>
    </div>
    <div>
      <strong>原始产物</strong>
      <Code label="产物编号" value={v.artifactId} />
      <Code label="构建时摘要" value={v.digest} />
      {result.error && <Alert type="error" title={result.error} action={<Button onClick={result.reload}>重新读取产物</Button>} />}
      {result.data && !a && <Alert type="warning" title="当前产物无法核对原始摘要和平台，请查看构建记录。" />}
      {a && <>
        <div className={s.actions}>
          <strong>{a.product.name || a.product.path}</strong><Tag>{a.platform}</Tag>
          <span>{stamp(a.createdAt)} · {a.bytes.toLocaleString()} 字节</span>
        </div>
        <Code label="产物路径" value={a.product.path} />
        <Code label="构建输入摘要" value={a.inputDigest} />
        {(a.pins ?? []).map(p => <div key={p.alias} className={s.row}>
          <div className={s.grow}>
            <strong>{p.alias}</strong> · {p.ref} · {p.directory || '.'}
            <Code label="来源提交" value={p.commit} />
          </div>
        </div>)}
        <div className={s.actions}>
          <PageLink to="projects" newTab params={{ project: host.projectId, tab: 'delivery', panel: 'artifacts', artifact: a.id }} label="查看产物登记" />
          {a.graphId && a.runId && <PageLink to="engine" newTab params={{ graph: a.graphId, run: a.runId, version: String(a.version) }}
            label={'查看产物来源运行 · v' + a.version} />}
        </div>
        {canImage && a.product.kind === 'directory' && host.stage === 'test' && !host.disabledImages && host.platform === a.platform &&
          <div className={s.note}>
            使用原目录产物和 Dockerfile 配置，在执行链中核对服务器与参数后再构建。
            <div><PageLink to="projects" params={{ project: host.projectId, tab: 'delivery', panel: 'chains', recipe: 'BUILD_IMAGE',
              docker: host.targetId, artifact: a.id, buildRecord: v.operationId }} label="从原目录重建镜像" /></div>
          </div>}
        {canImage && a.product.kind !== 'directory' && a.executable && host.stage === 'test' && !host.disabledImages && host.platform === a.platform &&
          <div className={s.note}>
            当前配方以 scratch 为基础，将可执行产物复制到 /app，以 /app 为入口，使用 /app health 检查健康状态。
            在项目执行图中确认原产物与目标服务器后再运行构建。
            <div><PageLink to="projects" params={{ project: host.projectId, tab: 'delivery', panel: 'chains', recipe: 'BUILD_IMAGE',
              docker: host.targetId, artifact: a.id }} label="从原产物重建" /></div>
          </div>}
      </>}
    </div>
  </div>
}

function Origins(props: Props) {
  const { host, client, image } = props
  const [offset, move] = useState(0)
  const [id, choose] = useState('')
  const { data, error, reload } = useQuery(client, 'imageBuildOrigins', { target: target(host), image: image.id, offset })
  const current = data?.items.find(v => v.operationId === id) ?? data?.items[0]
  return <section className={s.stack}>
    <div className={s.actions}><strong className={s.grow}>项目构建来源</strong><Button onClick={reload}>刷新来源</Button></div>
    {error && <Alert type="error" title={error} />}
    {data && !data.items.length && <span className={s.muted}>未找到当前有权查看的同摘要构建记录。外部镜像的源码和构建参数需从原构建系统核对。</span>}
    {data && current && <>
      {data.items.length > 1 && <Select aria-label="选择历史构建版本" value={current.operationId} onChange={choose}
        options={data.items.map(v => ({ value: v.operationId, label: stamp(v.createdAt) + ' · ' + v.host + ' · v' + v.graph.version + ' · ' + v.artifactId }))} />}
      <Origin {...props} origin={current} />
    </>}
    {data && <Pages offset={offset} more={data.more} move={n => { move(n); choose('') }} />}
  </section>
}

function Layers({ host, client, image }: Props) {
  const [offset, move] = useState(0)
  const { data, error, reload } = useQuery(client, 'imageHistory', { target: target(host), image: image.id, offset })
  return <section className={s.stack}>
    <div className={s.actions}><strong className={s.grow}>镜像构建历史</strong><Button onClick={reload}>刷新历史</Button></div>
    {error && <Alert type="error" title={error} />}
    {!data && !error && <span className={s.muted}>正在读取镜像历史…</span>}
    {data && !data.layers.length && <span className={s.muted}>Docker 没有返回构建历史。</span>}
    {data && <div>{data.layers.map((v, i) => <div key={offset + i} className={s.row}>
      <Tag>{offset + i + 1}</Tag>
      <div className={s.grow}>
        <div>{v.createdAt ? stamp(v.createdAt) : '时间未知'} · {v.bytes == null ? '大小未知' : v.bytes.toLocaleString() + ' 字节'}</div>
        {v.id ? <Code label="历史镜像 ID" value={v.id} /> : <span className={s.muted}>无历史镜像 ID</span>}
      </div>
    </div>)}</div>}
    {data && <Pages offset={offset} more={data.more} move={move} />}
  </section>
}

export default function ImageHistory(props: Props) {
  const [open, show] = useState(false)
  const title = props.host.projectId ? '构建历史与来源' : '构建历史'
  return <>
    <Button icon={<HistoryOutlined aria-hidden />} onClick={() => show(true)}>{title}</Button>
    {open && <Modal open title={title} width={740} onCancel={() => show(false)}
      footer={<Button onClick={() => show(false)}>关闭</Button>}>
      <div className={s.stack}>
        <div><strong>{props.host.name} · {props.image.platform}</strong><Code label="镜像 ID" value={props.image.id} /></div>
        {!!props.host.projectId && <Origins {...props} />}
        <Layers {...props} />
      </div>
    </Modal>}
  </>
}
