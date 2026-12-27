import { useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { useEffect, useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { ArtifactEntry, ArtifactPage, Project } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'

const stamp = (n: number) => new Date(n).toLocaleString()
const labels: Record<string, string> = { file: '文件', directory: '目录', receive: '登记', verify: '复核', send: '发送前', deployed: '部署后' }

const retention: Record<string, string> = {
  age: '原件尚在 30 天保留期内', held: '原件已有部署、发布或迁移记录引用', plan: '有效的测试部署计划正在使用原件',
  release: '有效的生产发布预览正在使用原件', graph: '执行图、规则或运行记录仍在引用原件',
}

export default function Artifacts({ client, project, id }: { client: Client, project: Project, id: string }) {
  const { replaceQuery } = useNavigation()
  const [page, set] = useState<ArtifactPage>()
  const [offset, move] = useState(0)
  const [selected, choose] = useState<ArtifactEntry>()
  const [review, confirm] = useState<ArtifactEntry>()
  const [failure, fail] = useState('')
  const [revision, refresh] = useState(0)
  const { busy, run, error } = useAction()
  const projectId = project.id
  useEffect(() => {
    let active = true
    set(undefined); choose(undefined)
    void client.call('deliveryArtifacts', { projectId, offset, ...(id && { id }) }).then(p => {
      if (!active) return
      if (id && (p.items.length !== 1 || p.items[0]?.id !== id || p.items[0]?.projectId !== projectId)) {
        fail('当前产物不可用，请重新选择产物。')
        return
      }
      set(p); fail('')
    }, err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, projectId, offset, revision, id])
  const reload = () => { move(0); refresh(v => v + 1) }
  const ref = review && { projectId, id: review.id }
  return <div className={s.stack}>
    {id && <div className={s.actions}><strong>指定产物</strong>
      <Button onClick={() => replaceQuery(p => p.delete('artifact'))}>全部产物</Button>
    </div>}
    <Panel title="历史产物" extra={<Button disabled={busy} onClick={reload}>刷新台账</Button>}>
      {(failure || error) && <Alert type="error" title={failure || error} />}
      {!page && !failure && <LoadState state="loading" />}
      {page && <>
        {!page.items.length && !offset && <div className={s.stack}><span className={s.muted}>暂无已登记的产物</span>
          <NextStep kind="empty" message="产物由构建任务自动登记。先在构建配置中声明产物路径，再通过项目向导编排并运行构建流程。"
            action={<><DeliveryLink project={project.id} panel="builds" /><DeliveryLink project={project.id} panel="wizard" /></>} />
        </div>}
        {page.items.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <strong>{v.product.name}</strong>　<Tag>{labels[v.product.kind]}</Tag>{v.platform}
            <div className={s.code}>{v.product.path}</div>
            <div>{v.bytes} 字节 · {stamp(v.createdAt)}</div>
            <div>产物 <CopyableID value={v.id} label="复制产物编号" /></div>
            <div>SHA-256 <CopyableID value={v.digest} label="复制产物摘要" /></div>
          </div>
          <Button disabled={busy} onClick={() => void run(async () => {
            choose(undefined)
            choose(await client.call('deliveryVerify', { projectId, id: v.id }))
          })}>核验原件</Button>
        </div>)}
        {(offset > 0 || page.more) && <div className={s.actions}>
          <Button disabled={!offset || busy} onClick={() => move(offset - 50)}>上一页</Button>
          <Button disabled={!page.more || busy} onClick={() => move(offset + 50)}>下一页</Button>
        </div>}
      </>}
    </Panel>
    {selected && <Panel title={selected.product.name + ' · 验证记录'}>
      <div className={s.stack}>
        <Alert type={selected.valid ? 'success' : 'error'} title={selected.valid ? '原件与登记摘要一致' : '原件异常，已阻止部署和清理'} />
        <div className={s.note}>
          <div className={s.code}>位置 {selected.location} · {selected.product.path} · {selected.entries} 项</div>
          <div>运行 <CopyableID value={selected.runId} label="复制运行编号" /> · 构建 <CopyableID value={selected.buildId} label="复制构建编号" /></div>
          <div>图 <CopyableID value={selected.graphId} label="复制执行图编号" /> v{selected.version} · 步骤 {selected.step}</div>
          <div>输入摘要 <CopyableID value={selected.inputDigest} label="复制输入摘要" /></div>
          {selected.pins.map(p => <div key={p.alias}>{p.alias} · {p.ref} · <CopyableID value={p.commit} label="复制提交编号" /></div>)}
        </div>
        {selected.checks.map(c => <div className={s.row} key={c.id}>
          <Tag>{c.valid ? '通过' : '异常'}</Tag>{labels[c.action] ?? c.action} · {stamp(c.at)} · {c.actor}
        </div>)}
        {selected.retained && <span>{retention[selected.retention ?? ''] ?? '原件仍受保护'}，禁止清理。</span>}
        {page?.canPrune && !selected.retained && selected.valid && <Button danger onClick={() => confirm(selected)}>清理原件</Button>}
      </div>
    </Panel>}
    {review && ref && <Sensitive client={client} title="确认清理原件" danger="永久删除以下原件，无法再用它部署或恢复。保留核验和审计记录。"
      acknowledge={() => client.call('deliveryPruneReview', { ref })}
      submit={async token => {
        await client.call('deliveryPrune', { ref, token })
        choose(undefined)
        if (id) replaceQuery(p => p.delete('artifact'))
        reload()
      }} close={() => confirm(undefined)}>
      <div className={s.note}>
        <strong>{project.name} · {review.product.name} · {review.product.path}</strong> · {review.bytes} 字节 · {stamp(review.createdAt)}
        <div className={s.code}>位置 {review.location} · 构建 {review.buildId}</div>
        <div className={s.code}>原件 {review.id} · SHA-256 {review.digest}</div>
      </div>
    </Sensitive>}
  </div>
}
