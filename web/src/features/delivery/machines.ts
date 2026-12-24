import type { ProjectDetail, ProjectUse } from '../../api/generated'

export function machines(detail: ProjectDetail) {
  return detail.references.filter(v => v.resource.owner === 'nodes' && v.resource.kind === 'server'
    && !v.resource.retired && !v.resource.historical && v.purposes.includes('AUTOMATE') && v.fields.includes('summary')).map(v => {
    const name = detail.environments.find(e => e.id === v.environment)?.name
    const use: ProjectUse = { projectId: detail.project.id, environment: v.environment, reference: v.id,
      purpose: 'AUTOMATE', target: v.resource.id, targetRevision: v.resource.revision, capability: v.capability, entry: v.entry, field: 'summary' }
    return { label: [name, v.resource.name, v.entry].join(' · '), value: v.id, use }
  })
}

export const version = (v: { id: string, revision: number }) => v.id + '@' + v.revision
