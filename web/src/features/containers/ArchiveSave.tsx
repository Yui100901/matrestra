import { useState } from 'react'
import { Alert, Button, Input, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerOperation } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { Code, Hosts, target } from './Common'
import s from '../../patterns/Fields.module.css'

export default function ArchiveSave({client, item, hosts, open}: {
  client: Client; item: ContainerOperation; hosts: ContainerHost[]; open: (id: string) => void
}) {
  const [visible, show] = useState(false)
  const [directory, edit] = useState('')
  const [id, choose] = useState('')
  const {run,error,busy,clear} = useAction()
  const options = hosts.filter(h => h.canWriteArchive && h.projectId === item.projectId &&
    h.platform === item.host.platform && (item.host.stage !== 'production' || h.stage === 'production'))
  if (!options.length) return null
  const host = options.find(h => h.targetId === (id || item.host.targetId)) ?? (!id ? options[0] : undefined)
  const invalid = !!directory && !directory.split('/').every(part => /^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$/.test(part))
  function submit() {
    if (invalid || !host) return
    void run(async () => {
      const plan = await client.call('containerPreview', {target:target(host), kind:'archive', packageId:item.packageId,
        name:directory, containerId:'', reason:'导出镜像到受控服务器目录'})
      show(false)
      open(plan.id)
    })
  }
  return <>
    <Button onClick={() => show(true)}>保存到服务器目录</Button>
    <Modal open={visible} title="保存镜像归档" okText="预览目标路径" okButtonProps={{disabled:invalid || !host}}
      confirmLoading={busy} onCancel={() => {if (!busy) {show(false);clear()}}} onOk={submit}>
      <div className={s.stack}>
        <Hosts label="保存到服务器" hosts={options} host={host} choose={choose} />
        <label className={s.field}>运维文件根目录下的相对目录
          <Input value={directory} placeholder="例如 images/releases，留空保存在根目录" maxLength={160}
            disabled={busy} onChange={e => {edit(e.target.value.trim());clear()}} />
        </label>
        {invalid && <Alert type="warning" title="请填写相对目录，不能使用绝对路径、点目录和上级目录。" />}
        <span>目标目录须已存在。会生成独立的 .tar 文件，不覆盖已有文件，也不会加载到 Docker。</span>
        <Code label="镜像包摘要" value={item.digest} />
        {error && <Alert type="error" title={error} />}
      </div>
    </Modal>
  </>
}
