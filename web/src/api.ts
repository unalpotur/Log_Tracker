import { createContext, useContext, useEffect, useRef, useState } from 'react'

type Memory = { used: number; total: number }
export type Disk = Memory & { mount: string; available: number }
export type GPU = {
  index: number
  name: string
  percent: number | null
  temperature: number | null
  memory: Memory | null
}
export type Metrics = {
  at: number
  cpuPercent: number | null
  memory: Memory | null
  disks: Disk[]
  gpus: GPU[]
  gpuStatus: 'ok' | 'unsupported' | 'unavailable'
  gpuReason?: keyof typeof gpuIssues
  gpuMaintenance?: boolean
  gpuDriver?: {
    running?: string
    installed?: string
    library?: string
    reader?: 'nvml' | 'nvidia-smi'
  }
}

const gpuIssues = {
  smi_missing: 'NVML ile ölçüm alınamadı ve nvidia-smi bulunamadı.',
  device_hidden:
    'Ajan /dev/nvidiactl aygıtını göremiyor. Makinede nvidia-smi çalışıyorsa Ajanı yönet bölümünden NVIDIA GPU erişimini açın.',
  permission_denied:
    'GPU aygıtına erişim reddedildi. Ajan hesabının ve systemd biriminin izinlerini kontrol edin.',
  version_mismatch: 'NVIDIA sürücüsü ve NVML kütüphanesinin sürümleri uyuşmuyor.',
  driver_unavailable:
    'NVIDIA sürücüsü yanıt vermedi. Makinede nvidia-smi ve çekirdek modülünü kontrol edin.',
  timeout: 'GPU sorgusu iki saniyede yanıt vermedi. Sonraki ölçümde yeniden denenecek.',
  no_device: 'Kullanılabilir bir NVIDIA kartı bulunamadı.',
  invalid_output: 'nvidia-smi çıktısı okunamadı. Kart bilgilerini ve sürücü sürümünü kontrol edin.',
  query_failed: 'GPU sorgusu başarısız oldu. Makinede nvidia-smi çıktısını kontrol edin.',
}
export function gpuMaintenance(m?: Metrics | null) {
  return !!m?.gpuMaintenance || m?.gpuReason === 'version_mismatch'
}

export function gpuDiagnostic(m?: Metrics | null) {
  if (!m || m.gpuStatus === 'ok') return ''
  if (m.gpuReason) return gpuIssues[m.gpuReason]
  return m.gpuStatus === 'unsupported'
    ? gpuIssues.smi_missing
    : 'GPU sürücüsünü ve ajan erişimini kontrol edin. Ayrıntılı tanı için ajanı güncelleyin.'
}

export type Agent = {
  queue?: {
    rejected?: number
    rejectedSource?: number
    batches: number
    events: number
    bytes: number
    limit: number
    oldest: number
    full: boolean
    reportedAt: number
  } | null
  pauseUntil?: number
  group: string
  id: number
  removedAt?: number
  dockerEnabled?: boolean | null
  metrics: Metrics | null
  name: string
  host: string
  ip: string
  lastSeen: number
  issue: string
  services: number
  dockers: number
  kubernetes?: number
  cluster?: { name: string; namespaces: string[]; issue?: string; nodeInventory?: boolean } | null
  tracked: number
  issues: number
  alarms: number
  healthOpen: number
  online: boolean
}
export type Policy = {
  threshold: number
  windowMinutes: number
  repeatMinutes: number
  quietMinutes: number
  muted: boolean
}
export type Join = 'all' | 'any'
export type Condition = { type: 'contains' | 'regex' | 'level'; value: string }
export type RuleSet = {
  normalize?: boolean
  multiline?: boolean
  excludeInferred?: boolean
  mode: 'extend' | 'filter'
  join: Join
  groups: { join: Join; conditions: Condition[] }[]
  exclude: Condition[]
}
export type KubeResource = {
  cluster: string
  namespace?: string
  name: string
  kind: 'Node' | 'Deployment' | 'DaemonSet' | 'StatefulSet' | 'Pod' | 'Container'
  uid: string
  pod?: string
  node?: string
  owner?: string
  ownerKind?: string
  ready: number
  desired: number
  restarts: number
  recentRestarts: number
  issues?: string[]
  usage?: {
    local?: boolean
    processGPU?: boolean
    cpuMilli?: number
    memoryBytes?: number
    gpuPercent?: number
    at?: number
    metricsIssue?: string
    gpuIssue?: string
  }
}
export type Source = {
  pauseUntil?: number
  id: number
  kind: 'service' | 'docker' | 'kubernetes' | 'file'
  kube?: KubeResource
  observed?: number
  lastLogAt?: number
  kubePolicy?: { delaySeconds: number; restartLimit: number }
  key: string
  name: string
  detail: string
  state: string
  present: boolean
  tracked: boolean
  issue: string
  since: number
  cursor: number
  rule: string
  rules: RuleSet | null
  compose?: { project: string; service: string; oneOff?: boolean }
  followReplacements?: boolean
  healthEnabled: boolean
  policy: Policy
  alarms: number
}
export type Row = {
  id: number
  level: string
  message: string
  source: string
  kind: string
  sourceId: number
  agent: string
  agentId: number
}
export const healthKinds = {
  agent_offline: 'Ajan bağlantısı',
  gpu_driver: 'GPU sürücüsü',
  disk_full: 'Disk doluluğu',
  service_down: 'Servis durumu',
  container_down: 'Docker durumu',
  kubernetes: 'Kubernetes sağlığı',
}
export type Alarm = Row & {
  pauseUntil?: number
  first: number
  last: number
  count: number
  resolved: number | null
  category: 'log' | keyof typeof healthKinds
  resolution: '' | 'recovered' | 'resolved' | 'monitoring_stopped'
}
export type Log = Row & {
  kube?: {
    cluster: string
    namespace?: string
    workload?: string
    workloadKind?: string
    pod?: string
    podUid?: string
    container?: string
    event?: boolean
  }
  time: number
  exclusion: '' | 'excluded' | 'filtered'
  truncated?: boolean
}
export function alarmSource(row: Alarm | Log) {
  return row.source || ('category' in row && row.category !== 'log' ? healthKinds[row.category] : '')
}
export type Page<T> = { rows: T[]; more: boolean }
export const roles = { admin: 'Yönetici', operator: 'Operatör', viewer: 'İzleyici' }
export type Role = keyof typeof roles
export type User = { id: number; username: string; role: Role }
export const RoleContext = createContext<Role>('viewer')
export type Overview = {
  center?: { diskLow?: boolean; backup?: string } | null
  user: User
  agents: Agent[]
  open: number
  healthOpen: number
  alarms: Alarm[]
  buckets: { total: number; errors: number; warnings: number }[]
  start: number
  end: number
  demo: boolean
  installURL: string
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly field?: string,
  ) {
    super(message)
  }
}

export async function api<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch('/api/v1/' + path, {
    method,
    signal,
    redirect: 'error',
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 401 && path !== 'login') window.dispatchEvent(new Event('signedout'))
  const data = await res.json().catch(() => null)
  if (!res.ok || !data) throw new ApiError(data?.error || 'Merkezi sunucuya ulaşılamadı.', data?.field)
  return data
}

// Other tabs share the same HttpOnly cookie. Drop cached rows and forms
// when this browser signs out or switches accounts.
const sessionChannel =
  'BroadcastChannel' in window ? new BroadcastChannel('logscope-session') : undefined
if (sessionChannel) sessionChannel.onmessage = () => location.reload()
export function sessionChanged() {
  sessionChannel?.postMessage('changed')
}
export const Clock = createContext({
  tick: 0,
  manual: 0,
  reload: () => {},
  poll: () => {},
  countStale: (_change: (count: number) => number) => {},
})
export function useQuery<T>(path: string, live = true, key = path) {
  const { tick, manual, countStale } = useContext(Clock)
  const [snapshot, setSnapshot] = useState<{ path: string; data?: T; error?: string }>({ path: '' })
  const active = useRef<AbortController | null>(null)
  const refresh = live ? tick : 0
  const last = useRef(0)
  const [stale, setStale] = useState(false)
  useEffect(() => {
    if (!stale) return
    countStale((n) => n + 1)
    return () => countStale((n) => n - 1)
  }, [stale, countStale])
  useEffect(() => {
    last.current = 0
    setStale(false)
  }, [key])
  // Only a filter change or an explicit refresh supersedes an active request.
  // Rolling time windows can change the path on every polling tick.
  useEffect(
    () => () => {
      active.current?.abort()
      active.current = null
    },
    [key, manual],
  )
  useEffect(() => {
    if (!path || active.current) return
    const control = new AbortController()
    active.current = control
    function fail(error: string) {
      setSnapshot((old) => ({
        path: key,
        error,
        data: old.path === key ? old.data : undefined,
      }))
    }
    const elapsed = live && last.current ? Date.now() - last.current : 0
    // Data is already old after a hidden tab or a pause. Give the first reply
    // two seconds so that the warning does not flash on every return.
    const warning = window.setTimeout(() => setStale(true), Math.max(2000, 30000 - elapsed))
    const deadline = window.setTimeout(() => {
      control.abort()
      fail('Merkez 45 saniye içinde yanıt vermedi. Yeniden deneyin.')
    }, 45000)
    function finish() {
      clearTimeout(warning)
      clearTimeout(deadline)
      if (active.current === control) active.current = null
    }
    control.signal.addEventListener('abort', finish, { once: true })
    api<T>(path, 'GET', undefined, control.signal)
      .then((data) => {
        if (control.signal.aborted) return
        last.current = Date.now()
        setStale(false)
        setSnapshot({ path: key, data })
      })
      .catch((e) => {
        if (!control.signal.aborted) fail(message(e))
      })
      .finally(finish)
  }, [key, path, refresh, manual, live])
  return key === snapshot.path || path.startsWith('overview?')
    ? snapshot
    : { path: key, data: undefined, error: undefined }
}

export function message(e: unknown) {
  return e instanceof Error && !(e instanceof TypeError)
    ? e.message
    : 'Sunucuya bağlanılamadı. Bağlantıyı kontrol edin.'
}
export const num = (n: number) => n.toLocaleString('tr-TR')
const unitFormat = new Intl.NumberFormat('tr-TR', { maximumFractionDigits: 1 })
export function size(bytes: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  const unit = Math.min(units.length - 1, Math.floor(Math.log2(Math.max(bytes, 1)) / 10))
  return unitFormat.format(bytes / 1024 ** unit) + ' ' + units[unit]
}
export const when = (ms: number) =>
  ms ? new Date(ms).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'medium' }) : '—'
export const clock = (ms: number, seconds = false) =>
  new Date(ms).toLocaleTimeString('tr-TR', {
    hour: '2-digit',
    minute: '2-digit',
    second: seconds ? '2-digit' : undefined,
  })
export function relative(ms: number, reference: number) {
  if (!ms) return '—'
  const sec = Math.max(0, Math.floor((reference - ms) / 1000))
  if (sec < 5) return 'Şimdi'
  if (sec < 60) return sec + ' sn önce'
  if (sec < 3600) return Math.floor(sec / 60) + ' dk önce'
  if (sec < 86400) return Math.floor(sec / 3600) + ' sa önce'
  return Math.floor(sec / 86400) + ' gün önce'
}
export function useDebounce(value: string) {
  const [current, change] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => change(value), 240)
    return () => clearTimeout(timer)
  }, [value])
  return current
}

export function sinceDate(date: string) {
  return date ? new Date(date + 'T00:00:00').getTime() : 0
}
export function nextDay(date: string) {
  if (!date) return 0
  const d = new Date(sinceDate(date))
  return d.setDate(d.getDate() + 1)
}
