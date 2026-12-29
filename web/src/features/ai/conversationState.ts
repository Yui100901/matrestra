import type { Destination } from '../../patterns/Navigation'

export type Guides = (links: Destination[], allowed: (point: string) => boolean) =>
  { question: string; answer: string; match: RegExp }[]

export const states: Record<string, string> = {
  draft_ready: '草稿预览', draft_blocked: '草稿需核对',
  restricted: '来源已变化或失去权限，历史内容已隐藏', answered: '已回答', running: '问答进行中，请稍后刷新会话', interrupted: '本轮已中断，未采纳答复',
  timeout: '本轮预算已用完', exhausted: '所有候选模型均不可用', model_denied: '模型拒绝访问，请核对授权',
  model_invalid: '模型响应无效，已停止切换', unconfigured: '请先配置并启用模型',
}

export const requestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
