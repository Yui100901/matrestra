import type { ContainerHost, ContainerImage } from '../../api/generated'
import type { Host, Scan } from './fleet'

export function sharedImageLayers(images: ContainerImage[]) {
  const layers = new Map<string, string[]>()
  for (const img of images) {
    for (const layer of new Set(img.layers ?? [])) {
      const owners = layers.get(layer) ?? []
      owners.push(img.tags[0] || img.id.slice(7, 19))
      layers.set(layer, owners)
    }
  }
  return [...layers].filter(([, owners]) => owners.length > 1)
}

export type ImageLocation = {
  server: Host
  host: ContainerHost
  image: ContainerImage
  manifests: string[]
  containers: string[]
}
export type Difference = { tag: string; platform: string; locations: ImageLocation[] }

// Compare exact tags only on matching platforms. A missing repository
// digest is not evidence of a difference. Shared manifests are compatible
// even if another alias was also pulled on one server.
export function imageDifferences(scans: Scan[]) {
  const tags = new Map<string, Difference>()
  for (const { server, data } of scans) {
    if (!data) continue
    const uses = new Map<string, string[]>()
    for (const container of data.containers) {
      const names = uses.get(container.image) ?? []
      names.push(container.name)
      uses.set(container.image, names)
    }
    for (const image of data.images) {
      if (!image.platform || !image.id) continue
      for (const tag of new Set(image.tags)) {
        const i = tag.lastIndexOf(':')
        if (i <= tag.lastIndexOf('/') || i < 1 || tag.includes('<none>')) continue
        const repo = tag.slice(0, i)
        const key = JSON.stringify([image.platform, tag])
        const group: Difference = tags.get(key) ?? { tag, platform: image.platform, locations: [] }
        const manifests = image.digests.filter(v => v.startsWith(repo + '@sha256:')).map(v => v.slice(repo.length + 1))
        group.locations.push({ server, host: data.host, image, manifests, containers: uses.get(image.id) ?? [] })
        tags.set(key, group)
      }
    }
  }
  return [...tags.values()].filter(({ locations }) => {
    if (new Set(locations.map(v => v.server.id)).size < 2) return false
    if (new Set(locations.map(v => v.image.id)).size > 1) return true
    const known = locations.filter(v => v.manifests.length)
    const first = known[0]
    return !!first && known.length > 1 && !first.manifests.some(id => known.every(v => v.manifests.includes(id)))
  })
}
