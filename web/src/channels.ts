import { Mail, Send, Webhook } from 'lucide-react'
import { healthKinds } from './api'

export const kinds = {
  telegram: {
    name: 'Telegram',
    icon: Send,
    detail: 'Bot üzerinden bir sohbete veya gruba gönderin.',
  },
  email: { name: 'E-posta', icon: Mail, detail: 'SMTP ile ekip adresine gönderin.' },
  webhook: { name: 'Webhook', icon: Webhook, detail: 'Bir HTTPS adresine JSON gönderin.' },
}
export type Kind = keyof typeof kinds
export type Channel = {
  id?: string
  name?: string
  adding?: boolean
  kind: Kind
  configured: boolean
  routing: RoutingPolicy
  destination?: string
  config: {
    enabled: boolean
    signed?: boolean
    chat?: string
    host?: string
    port?: number
    mode?: 'starttls' | 'tls'
    username?: string
    from?: string
    to?: string
  }
}

export const routeTypes = {
  error: 'Log hatası',
  critical: 'Kritik log',
  custom: 'Özel kural',
  ...healthKinds,
}
export type RouteType = keyof typeof routeTypes
export type RouteRule = {
  scope: 'all' | 'group' | 'agent' | 'source'
  groupId?: number
  agentId?: number
  sourceId?: number
  types: RouteType[]
}
export type RoutingPolicy = {
  version: number
  mode: 'all' | 'filtered'
  rules: RouteRule[]
}
