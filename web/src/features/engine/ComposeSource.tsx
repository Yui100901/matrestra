import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import { useQuery } from '../../patterns/useQuery'
import { composeExample, composeLimit, imageToken } from './composePlan'
import { browseProblem, composeSources } from './composeRepository'
import type { Manifest } from './dockerPresets'
import s from '../../patterns/Fields.module.css'

const stackExample = [
  'name: demo', 'services:', '  api:', '    image: ' + imageToken, '    ports: ["8080:80"]',
  '    volumes: ["data:/data"]', '  worker:', '    image: ' + imageToken, '    depends_on: [api]', 'volumes:', '  data: {}',
].join('\n')
type Props = { managed?: boolean; client: Client; projectId: string; busy: boolean; value: Manifest; change: (value: Manifest) => void }

export default function ComposeSource({ managed, client, projectId, busy, value, change }: Props) {
  const [before, remember] = useState<Manifest>()
  const [error, report] = useState('')
  const current = useRef(0)
  useEffect(() => () => { current.current++ }, [])
  const apply = (manifest: Manifest) => {
    current.current++
    change(manifest)
    report('')
    remember(undefined)
  }
  async function read(file: File) {
    const index = ++current.current
    change({ content: '', source: '' })
    if (file.size > composeLimit) return report('文件超过 32 KiB。')
    try {
      const content = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
      if (index === current.current) apply({ content, source: '本地文件 · ' + file.name })
    } catch {
      if (index === current.current) report('请检查文件是否可读且采用 UTF-8 编码。')
    }
  }
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong>Compose 清单</strong>
      <Button size="small" disabled={busy} onClick={() => {
        if (before) apply(before)
        else {
          apply({ source: '', content: '' })
          remember(value)
        }
      }}>{before ? '返回原清单' : '从锁定仓库选取'}</Button>
      {!before && <>
        <Button size="small" disabled={busy} onClick={() => apply({ content: managed ? stackExample : composeExample, source: '' })}>填入示例</Button>
        <input aria-label="读取 Compose 文件" type="file" accept=".yaml,.yml,.json" disabled={busy} onChange={e => {
          const file = e.target.files?.[0]
          if (file) void read(file)
          e.target.value = ''
        }} />
      </>}
    </div>
    {before ? <Repository client={client} projectId={projectId} busy={busy} apply={apply} /> : <>
      {value.source && <div className={s.note}>来源 · {value.source}</div>}
      <Input.TextArea aria-label="Compose 清单" spellCheck={false} className={s.wrap} autoSize={{ minRows: 5, maxRows: 12 }}
        value={value.content} disabled={busy} onChange={e => apply({ content: e.target.value, source: '' })} />
      {error && <Alert type="warning" title={error} />}
    </>}
    <div className={s.muted}>用 {imageToken} 引用所选镜像，也可使用目标机的 sha256 镜像 ID 或绑定私库的完整路径@sha256:摘要。按 depends_on 顺序启动。{managed ? "清单固定后仅在执行时解析项目和环境变量。" : "仅保存展开的步骤，运行时不再读取文件。"}</div>
    <details><summary>支持的 Compose 配置</summary>
      {managed ? <p>请指定顶层 name 和最多 16 个服务。支持 depends_on 及健康依赖、容器名、只读根目录、栈内桥接或 none 网络、TCP/UDP 端口、命名卷及环境变量引用。示例为 {'APP_NAME: $' + '{PROJECT_NAME}'}。端口默认只监听本机，公开时需显式填写 0.0.0.0。卷会在首次发布时创建并保留。暂不支持宿主目录、特权模式或自定义命令。</p> :
      <p>最多 16 个服务，支持 name、services、image、container_name、platform 和 depends_on。兼容 $VEYOPS_IMAGE 与 $VEYOPS_IMAGE_名称，镜像组需逐项指定摘要。固定隔离网络、只读根文件系统、移除全部能力、禁止提权与自动重启。禁止端口映射、挂载、命令、环境变量及其他未支持的字段。</p>}
    </details>
  </div>
}

function Repository({ client, projectId, busy, apply }: Omit<Props, 'value' | 'change'> & { apply: Props['change'] }) {
  const [offset, move] = useState(0)
  const [key, select] = useState('')
  const [path, visit] = useState({ action: 'tree', path: '', offset: 0 })
  const page = useQuery(client, 'repositories', { id: projectId })
  const enabled = !!page.data?.canCheckout && !!page.data.set.items.length
  const locks = useQuery(client, 'repoHistory', { projectId, offset, forRun: true }, enabled)
  const options = composeSources(projectId, page.data, locks.data?.items ?? [])
  const option = options.find(v => v.value === key)
  const checked = useQuery(client, 'repoHistory', { projectId, id: option?.id, offset: 0, forRun: true }, !!option)
  const item = composeSources(projectId, page.data, checked.data?.items ?? []).find(v => v.value === key && v.query.commit === option?.query.commit)
  const query = { ...(item?.query ?? { projectId, revision: 0, alias: '' }), ...path }
  const browse = useQuery(client, 'repoBrowse', query, !!item, key)
  const data = browse.data
  const error = page.error || locks.error || checked.error || browse.error ||
    (page.data && !enabled ? '请先登记项目仓库并确认检出权限。' : '') ||
    (option && checked.data && !item ? '锁定记录已不可用，请重新选择。' : '') ||
    (data && browseProblem(data, query))
  const dir = path.path.split('/').filter(Boolean)
  const open = (file = '', action = 'tree') => visit({ action, path: file, offset: 0 })
  return <div className={s.stack}>
    <div className={s.actions}>
      <Select className={s.grow} aria-label="Compose 仓库提交" value={option?.value} disabled={busy}
        placeholder="选择本人已锁定的仓库提交" showSearch={{ optionFilterProp: 'label' }}
        options={options.map(({ value, label }) => ({ value, label }))} onChange={value => { select(value); open() }} />
      {(offset > 0 || locks.data?.more) && <>
        <Button size="small" disabled={!offset} onClick={() => { select(''); move(offset - 50) }}>上一批</Button>
        <Button size="small" disabled={!locks.data?.more} onClick={() => { select(''); move(offset + 50) }}>下一批</Button>
      </>}
    </div>
    {locks.data && !options.length && !offset && <span>请在项目仓库中锁定所需版本后重新选择。</span>}
    {item && <div className={s.note}>
      {item.description}
      <div className={s.actions}>
        <Button size="small" onClick={() => open()}>仓库根目录</Button>
        {dir.map((part, i) => i === dir.length - 1 ? <strong key={i}>{part}</strong> :
          <Button key={i} size="small" onClick={() => open(dir.slice(0, i + 1).join('/'))}>{part}</Button>)}
      </div>
      {path.path && <Button size="small" onClick={() => open(dir.slice(0, -1).join('/'))}>返回上级目录</Button>}
    </div>}
    {error ? <Alert type="warning" title={error} /> : item && data ? path.action === 'file' ? <>
      <pre className={s.wrap}>{data.content}</pre>
      <Button type="primary" disabled={busy} onClick={() => apply({ source: item.description + ' · ' + path.path,
        projectId, content: data.content })}>采用此清单</Button>
    </> : <>
      <div className={s.actions}>
        {data.entries.filter(v => v.kind === 'directory' || v.kind === 'file' && /\.(?:ya?ml|json)$/i.test(v.name)).map(v =>
          <Button key={v.name} size="small" disabled={busy || v.kind === 'file' && v.size > composeLimit}
            onClick={() => open([...dir, v.name].join('/'), v.kind === 'directory' ? 'tree' : 'file')}>
            {v.name}{v.kind === 'directory' ? '/' : ''}</Button>)}
      </div>
      <span className={s.muted}>仅显示目录与 YAML / JSON 文件，最大 32 KiB。</span>
      {(path.offset > 0 || data.more) && <div className={s.actions}>
        <Button size="small" disabled={!path.offset} onClick={() => visit({ ...path, offset: path.offset - 50 })}>上一页</Button>
        <Button size="small" disabled={!data.more} onClick={() => visit({ ...path, offset: path.offset + 50 })}>下一页</Button>
      </div>}
    </> : option && <span>正在核验提交并读取仓库…</span>}
  </div>
}
