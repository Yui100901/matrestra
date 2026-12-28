import HostCheck from './HostCheck'
import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import { CodeOutlined, CopyOutlined, PlusOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { BuildHost, BuildProfile, DeliveryOptions, Project, ProjectService, ProjectUse } from '../../api/generated'
import { copyProfile, productIssues, productLabel, wholeWorkspace, workspaceDefaults, workspaceExclusions } from '../../api/productPorts'
import { newRequestId } from '../../api/requestId'
import EditorModal from '../../patterns/EditorModal'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { useProjectMachine } from './useProjectMachine'
import ProductEditor from './ProductEditor'
import ProjectBuildSources from './ProjectBuildSources'
import ProjectServerPicker from './ProjectServerPicker'
import { VariableContext } from './VariableContext'
import s from '../../patterns/Fields.module.css'

type Draft = Omit<BuildProfile, 'machine'> & { machine?: ProjectUse }
type Props = { client: Client; project: Project; defaults?: DeliveryOptions; services: ProjectService[]; profile?: BuildProfile; bind: (value: BuildProfile) => void }

export default function ProjectChainsProfile(props: Props) {
  const { project, profile } = props
  const [initial, open] = useState<Draft>()
  return <>
    <Button size="small" disabled={!props.defaults} icon={<PlusOutlined />} onClick={() => open({
      id: '', revision: 0, name: project.name + ' 构建', projectId: project.id, script: '', timeout: props.defaults!.buildTimeout,
    })}>新建构建配置</Button>
    {profile && <>
      <Button size="small" icon={<CodeOutlined />} onClick={() => open(profile)}>编辑构建配置</Button>
      <Button size="small" icon={<CopyOutlined />} onClick={() => open(copyProfile(profile))}>复制配置</Button>
    </>}
    {initial && <ProfileEditor {...props} initial={initial} close={() => open(undefined)} />}
  </>
}

function ProfileEditor({ client, project, services, initial, bind, close, defaults }: Props & { initial: Draft; close: () => void }) {
  const detail = useQuery(client, 'projectDetail', { id: project.id })
  const definitions = useQuery(client, 'deliveryProductDefinitions', { id: project.id })
  const [requestId] = useState(newRequestId)
  const [draft, edit] = useState(initial)
  const [preview, confirm] = useState<{ profile: BuildProfile; host: BuildHost }>()
  const { run, error, clear, busy } = useAction()
  const { options, selected, bind: assign, select, unavailable, changed } = useProjectMachine(detail.data, initial.machine)
  const initialExcludes = initial.excludePaths?.join('\n') ?? ''
  const [excludeText, setExcludeText] = useState(initialExcludes)
  const dirty = draft !== initial || changed || excludeText !== initialExcludes
  const discard = useDraft(dirty)
  const products = draft.products ?? []
  const issues = productIssues(products)
  const whole = wholeWorkspace(products)
  const excludes = workspaceExclusions(whole ? excludeText : '')
  const available = definitions.data?.items.filter(v => v.product.kind === 'directory' || v.product.kind === 'file').map(({ product, description }) => ({
    value: product.name, label: [productLabel(product), description].filter(Boolean).join(' · '),
    disabled: products.some(v => v.name === product.name),
  }))
  const valid = !excludes.error && !!selected && !!draft.name.trim() && !!draft.script.trim() && !issues.some(v => v.name || v.path)
  async function save(profile: BuildProfile, token?: string) {
    const saved = await client.call('deliveryBuildApply', { profile, token, requestId: profile.id ? undefined : requestId })
    bind(saved)
    close()
  }
  return <EditorModal title={draft.id ? '编辑构建节点 · 更新共享配置' : '配置构建节点'} width={820}
    confirmLoading={busy} onCancel={() => { if (!busy && !preview) !dirty ? close() : discard(close, '放弃未保存的构建配置？') }}
    okText={draft.id ? '预览配置变更' : '保存并绑定'} okButtonProps={{ disabled: !valid || !!preview }}
    onOk={() => {
      if (!valid || !selected) return
      const profile = { ...draft, name: draft.name.trim(), machine: selected.use,
        excludePaths: excludes.paths.length ? excludes.paths : undefined }
      void run(async () => {
        if (profile.id) confirm({ profile, host: await client.call('deliveryBuildPreview', profile) })
        else await save(profile)
      })
    }}>
    <div className={s.stack}>
      {draft.id && <Alert type="warning" showIcon title="保存会更新共享配置。其他执行链需要重新绑定新修订。如需单独修改，请使用复制配置。" />}
      <div className={s.fields}>
        <label className={s.field}>配置名<Input aria-label="构建配置名" maxLength={100} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <div className={s.field}>构建服务器
          <Select aria-label="构建机" showSearch={{ optionFilterProp: 'label' }} options={options} value={selected?.value}
            placeholder="选择项目服务器" loading={!detail.data && !detail.error} onChange={id => { clear(); select(id) }} />
        </div>
        <div className={s.field}>超时秒数<InputNumber aria-label="构建超时" precision={0} min={1} max={1800} value={draft.timeout}
          onChange={timeout => edit({ ...draft, timeout: timeout ?? initial.timeout })} /></div>
      </div>
      <div className={s.actions}>
        {defaults && <span className={s.wrap}>工作目录　{defaults.workspaceRoot} · 按项目和本次运行隔离</span>}
        <ProjectServerPicker client={client} project={project} onBound={value => { clear(); assign(value); detail.reload() }} />
        <Button size="small" onClick={detail.reload}>刷新服务器</Button>
        {detail.data && !options.length && <span>先关联一台允许自动化的服务器。</span>}
        {unavailable && <span role="alert">原服务器不可用或配置已变化，请重新选择。</span>}
      </div>
      {detail.error && <Alert type="error" title={detail.error} />}
      {selected && <HostCheck client={client} machine={selected.use} />}
      {selected && <VariableContext client={client} machine={selected.use} />}
      <ProjectBuildSources client={client} services={services} projectId={project.id} script={draft.script} change={script => edit({ ...draft, script })} />
      <details>
        <summary>脚本可用变量</summary>
        <dl className={s.stack}>
          <div><dt>本次运行</dt><dd><code>$MATRESTRA_PROJECT_ID</code> 项目编号，<code>$MATRESTRA_RUN_ID</code> 运行编号</dd></div>
          <div><dt>目录和文件</dt><dd><code>$MATRESTRA_WORKSPACE</code> 工作目录，<code>$MATRESTRA_MANIFEST</code> 输入清单，<code>$MATRESTRA_OUTPUT</code> 步骤返回值文件</dd></div>
          <div><dt>执行链参数</dt><dd>例如入口参数 REGION 可用 <code>"$MATRESTRA_PARAM_REGION"</code> 读取。凭据不会转为普通变量。</dd></div>
          <div><dt>应用变量</dt><dd>直接使用 <code>"$APP_PORT"</code> 等原名。同名时依次优先使用执行链绑定的集合、环境、项目、全局变量。</dd></div>
        </dl>
      </details>
      <label className={s.field}>构建脚本
        <Input.TextArea rows={7} aria-label="构建脚本" spellCheck={false} value={draft.script} maxLength={32768}
          placeholder="填写工作目录内的构建命令，例如 ./build.sh。不要填入明文凭据。" onChange={e => edit({ ...draft, script: e.target.value })} />
      </label>
      <div className={s.actions}>
        {!draft.script && !products.length && <Button onClick={() => edit({ ...draft,
          script: "mkdir -p dist\nprintf '%s\\n' '<h1>Matrestra</h1>' > dist/index.html",
          products: [{ name: 'site', kind: 'directory', path: 'dist' }] })}>填入静态站点示例</Button>}
        <Checkbox checked={!!draft.retrySafe} onChange={e => edit({ ...draft, retrySafe: e.target.checked })}>
          脚本可安全重复执行，允许节点对退出码 75 启用重试
        </Checkbox>
      </div>
      {draft.retrySafe && <Alert type="warning" title="仅用于无外部副作用的构建。还需在节点中启用重试。" />}
      <div className={s.field}>从项目产物添加
        <Select aria-label="选择项目登记产物" disabled={whole} placeholder="选择已登记的名称和路径，或在下方手动填写" showSearch={{ optionFilterProp: 'label' }}
          options={available ?? []} value={null} loading={!definitions.data && !definitions.error} onChange={(name: string) => {
            const item = definitions.data?.items.find(v => v.product.name === name && (v.product.kind === 'directory' || v.product.kind === 'file'))
            if (item) edit({ ...draft, products: [...products, { ...item.product }] })
          }} />
        <div className={s.actions}>
          <Button size="small" onClick={definitions.reload}>刷新登记产物</Button>
          <span className={s.muted}>{definitions.error || '添加后按当前配置保存，项目登记变更不会自动覆盖构建路径。'}</span>
        </div>
      </div>
      <ProductEditor products={products} previous={initial.products} issues={issues} update={products => {
        if (!wholeWorkspace(products)) setExcludeText('')
        edit({ ...draft, products })
      }} />
      {whole && <div className={s.stack}>
        <Alert type="warning" showIcon title="归档工作目录会包含源码。请检查并排除其他凭据、私钥和临时文件。" description={workspaceDefaults} />
        <label className={s.field}>排除路径
          <Input.TextArea rows={3} aria-label="排除路径" value={excludeText} onChange={e => setExcludeText(e.target.value)}
            status={excludes.error ? 'error' : undefined} aria-invalid={!!excludes.error} spellCheck={false} placeholder={'node_modules\ncache/build.log'} />
          <span className={s.muted}>每行一个工作区根目录下的相对路径，区分大小写。目录会连同子项一起排除。留空时仅自动排除。</span>
        </label>
        {excludes.error && <span role="alert">{excludes.error}</span>}
      </div>}
      {error && <Alert type="error" title={error} />}
      <span className={s.muted}>保存后绑定到当前节点。仅在执行链运行到此步骤时执行脚本。</span>
    </div>
    {preview && <Sensitive client={client} title="确认构建配置变更"
      danger="旧修订会失效。当前节点将绑定到新修订，保存并重新发布执行链后生效。"
      acknowledge={() => client.call('deliveryBuildReview', { profile: preview.profile })}
      unchanged={async () => JSON.stringify(await client.call('deliveryBuildPreview', preview.profile)) === JSON.stringify(preview.host)}
      submit={token => save(preview.profile, token)} close={() => confirm(undefined)}>
      <strong>{project.name} · {selected?.label}</strong>
      <div className={s.code}>SSH 账号 {preview.host.user} · 指纹 {preview.host.fingerprint} · 连接修订 {preview.host.revision} · 凭据 v{preview.host.credentialVersion}</div>
      {[initial, preview.profile].map((p, i) => <div key={i} className={s.note}>
        <strong>{i ? '新配置' : '原配置'} · {p.name} · {p.timeout} 秒 · {p.retrySafe ? '允许重试' : '不重试'}</strong>
        <div className={s.code}>节点 {p.machine?.target} · 引用 {p.machine?.reference}</div>
        {p.products?.map(item => <div key={item.name}>{productLabel(item)}</div>)}
        {wholeWorkspace(p.products) && <div className={s.wrap}>{workspaceDefaults} 额外排除 {p.excludePaths?.join('、') || '无'}</div>}
        <pre className={s.wrap}>{p.script}</pre>
      </div>)}
    </Sensitive>}
  </EditorModal>
}
