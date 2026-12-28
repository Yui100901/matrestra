import { Suspense } from 'react'
import { Button } from 'antd'
import { features } from '@features'
import type { Client } from '../../api/client'
import type { Account, NodeGroup, Server } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { LoadState } from '../../ui'
import { has } from '../inventory/labels'

export default function ServerProjectsButton({ client, account, subject }: {
  client: Client; account: Account; subject: NodeGroup | Server
}) {
  const { links, params, replaceQuery } = useNavigation()
  const Lookup = features.find(f => f.id === 'projects')?.ServerProjects
  if (!Lookup || !links.some(v => v.id === 'projects') || !has(account, 'projects.read') || !has(account, 'catalog.read')) return null
  const source = 'members' in subject ? { groupId: subject.id } : { serverId: subject.id }
  const visible = params.getAll('projectsOf').length === 1 && params.get('projectsOf') === subject.id
  return <>
    <Button onClick={() => replaceQuery(q => q.set('projectsOf', subject.id))}>项目与部署</Button>
    {visible && <Suspense fallback={<LoadState state="loading" />}>
      <Lookup key={subject.id + '@' + subject.revision} client={client} source={{ ...source, revision: subject.revision, offset: 0 }}
        name={subject.name} close={() => replaceQuery(q => q.delete('projectsOf'))} />
    </Suspense>}
  </>
}
