export type InitialSection = 'repos' | 'products' | 'services' | 'variables'

// Before creating a project we know only that some scope may be eligible.
// The initial page must make this decision again for the saved project ID.
export function initialSections(delivery: boolean, allowed: (point:string)=>boolean) {
  const sections: InitialSection[] = []
  if (delivery && allowed('delivery.read')) {
    if (allowed('delivery.sources')) sections.push('repos')
    if (allowed('delivery.artifacts')) {
      if (allowed('delivery.configure')) sections.push('products')
      if (allowed('delivery.targets')) sections.push('services')
    }
  }
  if (allowed('projects.settings') && allowed('projects.settings_edit')) sections.push('variables')
  return sections
}
