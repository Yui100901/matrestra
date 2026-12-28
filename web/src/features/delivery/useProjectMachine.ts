import { useEffect, useState } from 'react'
import type { ProjectDetail, ProjectUse } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { machines } from './machines'

export type ServerAssignment = Pick<ProjectUse, 'target' | 'targetRevision' | 'environment'>
type Choice = ServerAssignment & Partial<Pick<ProjectUse, 'reference' | 'capability'>>

// The only prior choice that can be inferred is a single existing reference
// in the current scope. Never switch to a different target after a refresh.
export function useProjectMachine(detail: ProjectDetail | undefined, initial?: ProjectUse) {
  const { params } = useNavigation()
  const [choice, choose] = useState<Choice | null | undefined>(initial)
  const [changed, touch] = useState(false)
  const environment = params.get('environment')
  const options = detail ? machines(detail) : []
  const matches = options.filter(({ use }) => choice
    ? use.target === choice.target && use.targetRevision === choice.targetRevision &&
      use.environment === choice.environment && (!choice.reference ||
        use.reference === choice.reference && use.capability === choice.capability)
    : choice === undefined && (!environment || use.environment === environment))
  const selected = matches.length === 1 ? matches[0] : undefined
  useEffect(() => {
    if (!detail) return
    if (choice === undefined) choose(selected?.use ?? null)
    else if (choice && !choice.reference && selected) choose(selected.use)
  }, [detail, choice, selected])
  function bind(value: Choice) {
    choose(value)
    touch(true)
  }
  function select(id: string) {
    const result = options.find(v => v.value === id)
    if (result) bind(result.use)
  }
  return { options, selected, bind, select, changed, unavailable: !!detail && !!choice && !selected }
}
