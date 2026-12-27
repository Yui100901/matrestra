import { useState } from 'react'
import { Alert, Button } from 'antd'
import { PageHeader, Panel } from '../../ui'
import type { Account, ResourceDocument, ResourcePin } from '../../api/generated'
import type { Client } from '../../api/client'
import { Review } from '../../patterns/Review'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { downloadFile } from '../../patterns/file'
import { DocumentEditor, PinEditor, reference } from './DocumentForms'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; account: Account; resource: string; close: () => void }
type Mode = 'list' | 'new' | 'pin' | ResourceDocument

export default function Documents({ client, account, resource, close }: Props) {
  const result = useQuery(client, 'resourceDocuments', { resource })
  const members = useRead(client, 'members', account.permissions.includes('iam.members'))
  const [mode, show] = useState<Mode>('list')
  const [notice, notify] = useState('')
  const [archive, ask] = useState<ResourceDocument>()
  const [replacement, compare] = useState<ResourcePin>()
  const [remove, unlink] = useState<ResourcePin>()
  const action = useAction()
  const data = result.data
  const groups = new Map<string, ResourceDocument[]>()
  for (const v of data?.versions ?? []) {
    const versions = groups.get(v.id) ?? []
    versions.push(v)
    groups.set(v.id, versions)
  }
  function open(next: Mode) { notify(''); action.clear(); show(next) }
  function cancel() {
    if (replacement && action.error) result.reload()
    compare(undefined); ask(undefined); unlink(undefined); action.clear()
  }
  function done(message: string) {
    cancel()
    show('list')
    notify(message)
    result.reload()
  }
  function confirm() {
    if (!data) return
    void action.run(async () => {
      if (replacement?.document && replacement.latest) {
        await client.call('resourceRepin', {
          ...reference(replacement.document), destination: resource, revision: data.item.revision,
          pin: replacement.id, next: replacement.latest.version,
        })
        done('已切换到「' + replacement.latest.title + '」第 ' + replacement.latest.version + ' 版，原文档保留')
      } else if (archive) {
        await client.call('resourceArchiveDocument', reference(archive))
        done('已归档「' + archive.title + '」，历史版本仍可查看')
      } else if (remove) {
        await client.call('resourceUnpin', { destination: resource, revision: data.item.revision, id: remove.id })
        done('已解除引用，原文档保留')
      }
    })
  }
  function version(v: ResourceDocument, pin: string | null = '') {
    const author = v.memberId === account.member.id ? account.member : members.data?.find(m => m.id === v.memberId)
    return <div className={s.row} key={v.version}>
      <div className={s.grow}>
        <strong>{v.title} · 第 {v.version} 版{v.archived && ' · 已归档'}</strong>
        <div>{v.change}</div>
        <div className={s.muted}>{author?.displayName || v.memberId} · {new Date(v.at).toLocaleString()}</div>
        {v.note && <div style={{ whiteSpace: 'pre-wrap' }}>{v.note}</div>}
        {v.file && <div className={s.code}>{v.file} · {v.size} 字节</div>}
      </div>
      {v.file && pin !== null && <Button disabled={action.busy} onClick={() => void action.run(async () => {
        const file = await client.call('resourceFile', { ...reference(v), pin })
        downloadFile(file.file, file.content)
      })}>下载附件</Button>}
    </div>
  }
  const form = data && { client, item: data.item, back: () => open('list'), done }
  return <div className={s.stack}>
    <PageHeader title="文档与附件" />
    <Panel title={mode === 'list' ? '文档与版本' : mode === 'new' ? '新增文档' : mode === 'pin' ? '引用文档' : '发布新版本'}>
      <div className={s.stack} style={{ overflowWrap: 'anywhere' }}>
        {result.error ? <Alert type="error" title={result.error} action={<Button onClick={result.reload}>重新加载</Button>} /> :
          !data ? <span>正在读取文档…</span> : <div>{data.item.name} · {resource}</div>}
        {notice && <Alert type="success" title={notice} />}
        {data && mode === 'list' && <>
          <div className={s.actions}>
            {data.editable && <>
              <Button type="primary" onClick={() => open('new')}>新增文档</Button>
              <Button onClick={() => open('pin')}>引用其他资源文档</Button>
            </>}
            <Button disabled={action.busy} onClick={() => { open('list'); result.reload() }}>刷新文档</Button>
            <Button onClick={close}>关闭文档</Button>
          </div>
          {action.error && !archive && !remove && !replacement && <Alert type="error" title={action.error} />}
          {!groups.size && !data.pins.length && <span>该资源还没有可见的说明、附件或引用。</span>}
          {Array.from(groups, ([id, history]) => {
            const first = history[0]!
            return <section className={s.note} key={id}>
              {version(first)}
              {history.length > 1 && <details><summary>查看历史版本（{history.length - 1}）</summary>
                {history.slice(1).map(v => version(v))}</details>}
              {!first.archived && data.editable && <div className={s.actions}>
                <Button onClick={() => open(first)}>发布新版本</Button>
                <Button onClick={() => { action.clear(); ask(first) }}>归档文档</Button>
              </div>}
            </section>
          })}
          {data.pins.map(p => <section className={s.note} key={p.id}>
            {p.document ? <><div>引用自 {p.from} · {p.document.resource}</div>{version(p.document, p.id)}</> :
              <span>已无法查看原文档，只可解除引用。</span>}
            {p.document && p.latest && <div className={s.stack}>
              <span>当前引用第 {p.document.version} 版，来源已有第 {p.latest.version} 版</span>
              <details><summary>查看新版说明</summary>{version(p.latest, null)}</details>
              {data.editable && (data.pins.some(other => other.document?.resource === p.latest?.resource &&
                other.document?.id === p.latest?.id && other.document?.version === p.latest?.version)
                ? <span>本资源已单独引用新版。</span>
                : <div><Button disabled={action.busy} onClick={() => { action.clear(); compare(p) }}>核对并切换版本</Button></div>)}
            </div>}
            {data.editable && <Button onClick={() => { action.clear(); unlink(p) }}>解除引用</Button>}
          </section>)}
        </>}
        {form && mode === 'pin' && <PinEditor {...form} />}
        {form && (mode === 'new' || typeof mode === 'object') && <DocumentEditor {...form} prior={mode === 'new' ? undefined : mode} />}
        {replacement?.document && replacement.latest && data?.editable && <Review open title="切换文档引用" action="确认切换"
          danger="仅切换当前资源的这一条引用。其他资源和来源的历史文档保持不变。"
          error={action.error} close={cancel} disabled={action.busy || !!action.error} confirm={confirm}>
          <div className={s.wrap}>目标 {data.item.name} · {resource}</div>
          <div className={s.wrap}>来源 {replacement.from} · {replacement.document.resource}</div>
          <strong>当前引用</strong>{version(replacement.document, null)}
          <strong>切换后</strong>{version(replacement.latest, null)}
          {action.error && <span>请取消并重新核对最新文档。</span>}
        </Review>}
        {(archive || remove) && <Review open title={archive ? '归档文档' : '解除引用'} action={archive ? '确认归档' : '确认解除'}
          danger={archive ? '归档后不能发布新版本。任一版本仍被引用时，归档会被阻止。' : '只移除本资源的引用，保留原文档。'}
          error={action.error} close={cancel} disabled={action.busy} confirm={confirm}>
          <span>{archive?.title || remove?.document?.title || '不可见的引用'}</span>
        </Review>}
      </div>
    </Panel>
  </div>
}
