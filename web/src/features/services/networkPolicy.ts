type Range = { start:number; end:number }
function parse(v:string):Range | string {
  const fields = v.split('/')
  const parts = fields[0]!.split('.')
  const prefix = Number(fields[1] ?? 32)
  if (fields.length>2 || parts.length!==4 || !Number.isInteger(prefix) || prefix>32 || prefix<0 ||
    fields.length===2 && String(prefix)!==fields[1] ||
    parts.some(p=>!/^\d{1,3}$/.test(p) || String(Number(p))!==p || Number(p)>255)) return '请输入有效的 IPv4 地址和前缀长度。'
  const [first, second=0] = parts.map(Number)
  const limit = first===10 ? 8 : first===172 && second>=16 && second<=31 ? 12 : first===192 && second===168 ? 16 : 33
  if (prefix<limit) return '只能放行私有 IPv4 地址及其子网。'
  const ip = parts.reduce((v,n)=>v*256+Number(n),0)
  const size = 2**(32-prefix)
  const start = Math.floor(ip/size)*size
  if (ip!==start) {
    const address = [24,16,8,0].map(bits=>Math.floor(start/2**bits)%256).join('.')
    return '请填写网络地址 '+address+'/'+prefix+'。仅需放行此主机时，请移除斜线和前缀。'
  }
  return { start, end:start+size-1 }
}
export function issue(entries:string[]) {
  if (entries.length>128) return '一次最多保存 128 项。'
  const known:Range[]=[]
  for (const entry of entries) {
    const value=parse(entry)
    if (typeof value==='string') return '第 '+(known.length+1)+' 项，'+value
    const index=known.findIndex(x=>x.start<=value.end && x.end>=value.start)
    if(index>=0) return entry+' 与 '+entries[index]+' 重叠，请合并。'
    known.push(value)
  }
  return ''
}
export function privateHost(target:string) {
  try {
    const host = new URL(target).hostname
    return typeof parse(host)==='string'?'':host
  } catch { return '' }
}
