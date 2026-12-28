import type { ReactNode } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { emptyArgument } from '../engine/dockerArguments'
import { validBuildPaths, type DockerfileSettings } from '../engine/dockerSteps'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  projectId: string
  record: string
  artifact: string
  host?: ContainerHost
  cancel: () => void
  children: (settings: DockerfileSettings) => ReactNode
}

// The URL carries IDs only. Resolve the exact receipt and its directory again
// under the current principal. Never turn a missing recipe into a scratch build.
export default function DockerfileRebuild({ client, projectId, record, artifact, host, children, cancel }: Props) {
  const source = useQuery(client, 'containerList', { projectId, id: record, offset: 0 })
  const directory = useQuery(client, 'deliveryArtifacts', { projectId, id: artifact, offset: 0 })
  const original = source.data?.items.find(item => item.projectId === projectId && item.id === record &&
    item.state === 'success' && item.kind === 'dockerfile' && item.artifactId === artifact)
  const receipt = original?.dockerfile
  const verified = !!original && directory.data?.items.some(item => item.projectId === projectId && item.id === artifact &&
    item.product.kind === 'directory' && 'sha256:' + item.digest === original?.digest &&
    item.platform === original.host.platform && host?.platform === item.platform)
  // Argument names belong to the receipt. Read their references only from the
  // corresponding immutable graph version, with separate graph permissions.
  const names = receipt?.arguments ?? []
  const progress = useQuery(client, 'graphProgress', { id: original?.runId ?? '' }, !!verified && !!names.length && !!original?.runId)
  const run = progress.data?.run
  const attempt = run?.id === original?.runId && progress.data?.attempts.find(item => item.operation === record)
  const version = useQuery(client, 'graphVersion', { id: run?.graphId ?? '', version: run?.version ?? 0 }, !!attempt)
  const node = attempt && version.data?.release.version === run?.version && version.data?.plan?.draft.nodes.find(n =>
    n.id === attempt.node && n.type === 'containers.dockerfile' && n.version === 1)
  const args = node && node.buildArgs
  const reuse = args && args.length === names.length && args.every((a, i) => a.name === names[i])
  const back = <Button onClick={cancel}>返回执行链</Button>
  if (source.error || directory.error) return <Alert type="error" title={source.error || directory.error} action={back} />
  if (!source.data || !directory.data) return <LoadState state="loading" />
  if (!verified || !receipt || !validBuildPaths(receipt) || !source.data.canImage) {
    return <Alert type="warning" title="无法核对原构建、目录摘要或目标服务器。请返回镜像管理重新选择。" action={back} />
  }
  if (names.length && original?.runId && (!progress.data && !progress.error || attempt && !version.data && !version.error))
    return <LoadState state="loading" />
  const buildArgs = reuse ? args : names.map(name => ({ ...emptyArgument(), name }))
  return <div className={s.stack}>
    <Alert type="info" title="已核对原目录产物和 Dockerfile 路径"
      description="仅创建镜像构建草稿。请核对服务器、基础镜像与构建参数。原执行链的推送和部署步骤不会随之执行。" />
    {!!names.length && !reuse && <Alert type="warning" title="无法读取原执行链的参数绑定，请重新选择来源变量。" />}
    {children({ context: receipt.context, dockerfile: receipt.dockerfile, buildArgs })}
  </div>
}
