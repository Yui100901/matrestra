import { ProjectLink } from './ProjectLink'
import Capacity, { capacityMessage } from './Capacity'
import NextStep from '../../patterns/NextStep'
import { DeliveryCheck, DeliveryLink, ServerSetup } from './Prerequisites'
import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select, Tag } from 'antd'
import type { BuildHost, BuildPage, BuildProfile, BuildResult, Project, ProjectDetail, ProjectUse } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { copyProfile, productIssues, productLabel } from '../../api/productPorts'
import ProductEditor from './ProductEditor'
import { newRequestId } from '../../api/requestId'
import { useAction } from '../../patterns/useAction'
import { LoadState, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { machines, version } from './machines'
import { VariableContext } from './VariableContext'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { success: '成功', failed: '失败', timeout: '超时', review: '尚未确认' }
const blank = (machine: ProjectUse): BuildProfile => ({
  id: '', revision: 0, name: '', script: '', timeout: 300, projectId: machine.projectId, machine,
})

const productErrors: Record<string, string> = {
  product_full: '构建机临时盘或配额不足。请在构建机释放空间，核对脚本副作用后再运行。',
  product_capture: '构建机无法收集输出。请检查产物相对路径、类型、链接和读取权限后再运行。',
  product_stream: '产物传输中断或校验不一致，未登记本次产物。请检查连接并核对构建结果后重试。',
  product_store: '平台写入产物失败。请检查平台数据盘空间与写入权限后重试。',
  product_access: '接收期间权限或目标版本有变化。请核对授权与配置后重试。',
}

function BuildRecord({ v }: { v: BuildResult }) {
  return <div className={s.row}>
    <div className={s.grow}>
      <Tag>{labels[v.status] ?? v.status}</Tag><strong>{v.step} · 第 {v.iteration} 次</strong>　{new Date(v.startedAt).toLocaleString()}
      <div>运行 <CopyableID value={v.runId} label="复制运行编号" /> · 任务 <CopyableID value={v.id} label="复制任务编号" /></div>
      <div>配置 <CopyableID value={v.profileId} label="复制配置编号" /> v{v.profileRevision} · {v.source} · 退出码 {v.exit}</div>
      {v.progress && <div>产物接收 · 已校验 {v.progress.completed} / {v.progress.total} 项 · {v.progress.received.toLocaleString('zh-CN')} 字节（含清单） · {v.progress.product}</div>}
      {v.failure && <Alert type="error" title={productErrors[v.failure] ?? '未能完成产物登记，请核对构建记录。'} />}
      {v.capacity && <Alert type="info" title="历史构建记录" description={capacityMessage(v.capacity)} />}
      {v.artifacts?.map((id, i) => <div key={id}>{v.productNames?.[i] ?? (i ? '次产物' : '主产物')} <CopyableID value={id} label="复制产物编号" /></div>)}
      {v.repository && <div>仓库锁 <CopyableID value={v.repository} label="复制仓库锁定编号" /></div>}
      {v.status === 'review' && <span>执行中或回执未确认，核对实际副作用后再操作。</span>}
      {v.output && <div className={s.code}>输出 {v.output}</div>}
      {v.log && <details><summary>构建日志</summary><pre className={s.wrap}>{v.log}</pre></details>}
    </div>
  </div>
}

export default function Builds({ client, project, task = '' }: { client: Client, project: Project, task?: string }) {
  const { replaceQuery } = useNavigation()
  const exact = useQuery(client, 'deliveryBuildDetail', { projectId: project.id, id: task }, !!task)
  const [page, set] = useState<BuildPage>()
  const [detail, inspect] = useState<ProjectDetail>()
  const [draft, edit] = useState<BuildProfile>()
  const [proposal, confirm] = useState<{ profile: BuildProfile, host: BuildHost }>()
  const review = proposal?.profile
  const [failure, fail] = useState('')
  const [revision, refresh] = useState(0)
  const { busy, run, error, clear } = useAction()
  const [requestId, renew] = useState(newRequestId)
  useDraft(!!draft)
  useEffect(() => {
    let active = true
    const ref = { id: project.id }
    void Promise.all([client.call('deliveryBuilds', ref), client.call('projectDetail', ref)]).then(([p, d]) => {
      if (active) { set(p); inspect(d); fail('') }
    }, err => { if (active) { set(undefined); fail(reason(err)) } })
    return () => { active = false }
  }, [client, project.id, revision])
  const record = exact.data
  const requested = task && <Panel title="指定构建" extra={<div className={s.actions}>
    <Button onClick={exact.reload}>重新读取</Button>
    <Button onClick={() => replaceQuery(q => { q.delete('build'); q.set('panel', 'builds') })}>关闭构建详情</Button>
  </div>}>
    {exact.error ? <Alert type="error" title={exact.error} /> : !record ? <LoadState state="loading" /> :
      record.projectId === project.id && record.id === task ? <BuildRecord v={record} /> :
        <Alert type="warning" title="构建记录与当前请求不一致。" />}
  </Panel>
  if (failure || !page || !detail) return <div className={s.stack}>
    {requested}
    {failure ? <Alert type="error" title={failure} /> : <LoadState state="loading" />}
  </div>
  const options = machines(detail)
  const products = draft?.products ?? []
  const issues = productIssues(products)
  const original = page.profiles.find(p => p.id === draft?.id)
  const first = options[0]
  const machine = options.find(o => o.value === draft?.machine.reference)
  const before = page.profiles.find(p => p.id === review?.id)
  const save = async (profile: BuildProfile, token?: string) => {
    await client.call('deliveryBuildApply', { profile, token, requestId: profile.id ? undefined : requestId })
    edit(undefined)
    refresh(v => v + 1)
  }
  return <div className={s.stack}>
    {requested}
    <Panel title="Shell 构建" extra={<div className={s.actions}>
      {!draft && page.canConfigure && <ProjectLink project={project.id} panel="hosts" label="设置构建主机" />}
      {!draft && page.canConfigure && first && <Button onClick={() => { clear(); renew(newRequestId()); edit(blank(first.use)) }}>新建构建配置</Button>}
      <Button disabled={!!draft} onClick={() => { refresh(revision + 1); if (task) exact.reload() }}>刷新构建</Button>
    </div>}>
      <div className={s.stack}>
        <Capacity key={draft ? 'draft-' + draft.id : 'preview'} client={client} projectId={project.id}
          declared={draft ? products : undefined} />
        {!page.canConfigure && !page.profiles.length && <NextStep kind="readonly" message="需要项目构建配置权限才能新建配置，请联系项目管理员。"
          action={<DeliveryCheck project={project.id} check="build_hosts" />} />}
        {page.canConfigure && !first && <ServerSetup detail={detail} purpose="构建" />}
        {page.canConfigure && first && !draft && !page.profiles.length && <NextStep kind="empty"
          message="新建构建配置并声明产物路径。请确认服务器已加入构建主机策略，需要代码时先锁定仓库提交。"
          action={<><DeliveryLink project={project.id} panel="repos" /><DeliveryCheck project={project.id} check="build_hosts" /></>} />}
        {!draft && page.profiles.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}><strong>{v.name}</strong> · {v.timeout} 秒
            {v.retrySafe && <Tag>允许安全重试</Tag>}
            <div>{options.find(o => o.value === v.machine.reference)?.label ?? '引用需复核'}</div>
            <div className={s.code}>{version(v)}</div>
            {v.products?.length ? <details>
              <summary>{v.products.length} 项产物 · {v.products.map(p => p.name).slice(0, 3).join('、')}{v.products.length > 3 && '…'}</summary>
              {v.products.map(p => <div key={p.name} className={s.code}>{productLabel(p)}</div>)}
            </details> : <span className={s.muted}>不导出产物</span>}
          </div>
          {page.canConfigure && <div className={s.actions}>
            <ProjectLink project={project.id} panel="chains" extra={{ profileId: v.id }} label="创建构建链" />
            <Button onClick={() => { clear(); edit(v) }}>编辑配置</Button>
            <Button onClick={() => { clear(); renew(newRequestId()); edit(copyProfile(v)) }}>复制配置</Button>
          </div>}
        </div>)}
        {draft && <div className={s.stack}>
          <div className={s.fields}>
            <label className={s.field}>配置名<Input aria-label="构建配置名" maxLength={100} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
            <div className={s.field}>项目服务器<Select aria-label="构建机" options={options} value={machine?.value} onChange={id => {
              const option = options.find(v => v.value === id)
              if (option) edit({ ...draft, machine: option.use })
            }} /></div>
            <div className={s.field}>超时秒数<InputNumber aria-label="构建超时" precision={0} min={1} max={1800} value={draft.timeout} onChange={timeout => edit({ ...draft, timeout: timeout ?? 300 })} /></div>
          </div>
          {machine && <VariableContext client={client} machine={machine.use} />}
          {!draft.script && !products.length && <div className={s.actions}>
            <Button onClick={() => edit({ ...draft, name: draft.name || '示例静态站点',
              script: "mkdir -p dist\nprintf '%s\\n' '<h1>Matrestra</h1>' > dist/index.html",
              products: [{ name: 'site', kind: 'directory', path: 'dist' }] })}>填入静态站点示例</Button>
            <span className={s.muted}>生成一个网页并导出 dist 目录，可用于首次测试部署。</span>
          </div>}
          <label className={s.field}>构建脚本
            <Input.TextArea rows={8} aria-label="构建脚本" spellCheck={false} value={draft.script} maxLength={32768}
              placeholder="填写已核验的构建命令，例如 ./build.sh" onChange={e => edit({ ...draft, script: e.target.value })} />
          </label>
          <Checkbox checked={!!draft.retrySafe} onChange={e => edit({ ...draft, retrySafe: e.target.checked })}>
            已核实脚本可安全重复执行，允许执行图为退出码 75 启用重试
          </Checkbox>
          {draft.retrySafe && <Alert type="warning" title="仅用于无外部副作用的构建。请勿用于发布、数据写入或凭据作业。执行图中还需单独启用。" />}
          <ProductEditor products={products} previous={original?.products} issues={issues}
            update={products => edit({ ...draft, products })} />
          <div className={s.note}>保存配置不会运行脚本。构建只使用已授权主机和非特权账号。工作目录、只读参数清单和输出路径见《项目 Shell 构建》部署说明。请勿写入明文凭据。</div>
          <div className={s.actions}>
            {error && <Alert type="error" title={error} />}
            <Button type="primary" loading={busy} disabled={!draft.name.trim() || !draft.script.trim() || !machine || issues.some(v => v.name || v.path)}
              onClick={() => {
                if (!machine || issues.some(v => v.name || v.path)) return
                const profile = { ...draft, machine: machine.use }
                if (profile.id) void run(async () => confirm({ profile, host: await client.call('deliveryBuildPreview', profile) }))
                else void run(() => save(profile))
              }}>{draft.id ? '预览配置变更' : '保存构建配置'}</Button>
            <Button disabled={busy} onClick={() => edit(undefined)}>取消</Button>
          </div>
        </div>}
      </div>
    </Panel>
    {page.canBuild && <Panel title="最近构建">
      {!page.recent.length && <><span className={s.muted}>暂无构建记录</span>
        {!!page.profiles.length && <NextStep kind="empty" message="使用项目向导创建执行图草稿，核对并发布后启动构建。"
          action={<DeliveryLink project={project.id} panel="wizard" />} />}</>}
      {page.recent.filter(v => v.id !== task).map(v => <BuildRecord key={v.id} v={v} />)}
    </Panel>}
    {proposal && review && before && <Sensitive client={client} title="确认构建配置变更" danger="固定旧修订的执行图将无法继续派发此构建。请核对新配置后另行更新和发布执行图。本次保存不会运行脚本。"
      acknowledge={() => client.call('deliveryBuildReview', { profile: review })}
      unchanged={async () => JSON.stringify(await client.call('deliveryBuildPreview', review)) === JSON.stringify(proposal.host)}
      submit={token => save(review, token)} close={() => confirm(undefined)}>
      <div className={s.code}>项目 {project.name} · 配置 {version(before)}</div>
      <strong>原配置 · {before.name} · {before.timeout} 秒 · {before.retrySafe ? '允许重试' : '不重试'}</strong>
      <div className={s.code}>节点 {before.machine.target} · 引用 {before.machine.reference}</div>
      {before.products?.map(p => <div className={s.code} key={p.name}>{p.name} · {p.kind} · {p.path}</div>)}
      {before.script === review.script ? <span>脚本未变</span> : <pre className={s.wrap}>{before.script}</pre>}
      <strong>新配置 · {review.name} · {machine?.label} · {review.timeout} 秒 · {review.retrySafe ? '允许重试' : '不重试'}</strong>
      <div className={s.code}>SSH 账号 {proposal.host.user} · 主机 {proposal.host.fingerprint} · 连接修订 {proposal.host.revision} · 凭据 v{proposal.host.credentialVersion}</div>
      {review.retrySafe && <Alert type="warning" title="允许执行图在退出码 75 后分别等待 1、2、4 秒，最多重试 3 次。" />}
      <div className={s.code}>节点 {review.machine.target} · 引用 {review.machine.reference} · 修订 {review.revision + 1}</div>
      {review.products?.map(p => <div className={s.code} key={p.name}>{p.name} · {p.kind} · {p.path}</div>)}
      <pre className={s.wrap}>{review.script}</pre>
    </Sensitive>}
  </div>
}
