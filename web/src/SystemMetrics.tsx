import { useState, useContext, type PointerEvent } from 'react'
import {
  Cpu,
  MemoryStick,
  HardDrive,
  Gpu,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  ChartNoAxesCombined,
} from 'lucide-react'
import {
  clock,
  Clock,
  api,
  message,
  gpuMaintenance,
  relative,
  when,
  size,
  useQuery,
  type Agent,
  type Metrics,
  type Disk,
  type GPU,
} from './api'
import { GPUHealth } from './GPUHealth'
import { ErrorNote, Filter, Status } from './ui'
import './metrics.css'

const kinds = ['CPU', 'RAM', 'Disk', 'GPU'] as const
type Kind = (typeof kinds)[number]
const icons = { CPU: Cpu, RAM: MemoryStick, Disk: HardDrive, GPU: Gpu }
const format = new Intl.NumberFormat('tr-TR', { maximumFractionDigits: 1 })
const percent = (value: number | null) => (value === null ? '—' : '%' + format.format(value))
const memory = (data: Metrics['memory']) =>
  data ? size(data.used) + ' / ' + size(data.total) : 'Okunamadı'
const ratio = (used: number, total: number) => (total > 0 ? (100 * used) / total : null)
// Match df: blocks reserved for root are excluded from usable capacity.
function diskPercent(d: Disk) {
  const pct = ratio(d.used, d.used + d.available)
  return pct === null ? null : Math.ceil(pct)
}
function busiest<T>(items: T[], value: (item: T) => number | null): T | undefined {
  return items.reduce<T | undefined>(
    (top, item) => (!top || (value(item) ?? -1) > (value(top) ?? -1) ? item : top),
    undefined,
  )
}
const defaultDisk = (m: Metrics) => busiest(m.disks, diskPercent)
const defaultGPU = (m: Metrics) => busiest(m.gpus, (g) => g.percent)
function metric(m: Metrics, kind: Kind, disk?: Disk, gpu?: GPU): number | null {
  switch (kind) {
    case 'CPU':
      return m.cpuPercent
    case 'RAM':
      return m.memory ? ratio(m.memory.used, m.memory.total) : null
    case 'Disk':
      return disk ? diskPercent(disk) : null
    case 'GPU':
      return gpu?.percent ?? null
  }
}
function staleMeasurement(agent: Agent, end: number) {
  return !agent.online || !agent.metrics || end - agent.metrics.at > 35000
}
function timestamp(agent: Agent, end: number) {
  if (!agent.metrics) return 'Ölçüm yok'
  return staleMeasurement(agent, end) ? 'Güncel değil' : relative(agent.metrics.at, end)
}
function Meter({ value, kind }: { value: number | null; kind: Kind }) {
  const high = kind === 'Disk' && value !== null && value >= 90
  return (
    <span className={'reading' + (high ? ' pressure' : '')}>
      <span className="reading-bar" aria-hidden>
        <span style={{ width: (value ?? 0) + '%' }} />
      </span>
      <b>{percent(value)}</b>
      {high && <span className="sr-only"> Yüksek disk doluluğu</span>}
    </span>
  )
}

export function MetricList({ agents, end }: { agents: Agent[]; end: number }) {
  return (
    <>
      <div className="labels metric-row" aria-hidden>
        <span>Ajan adı</span>
        <span>Durum</span>
        {kinds.map((kind) => (
          <span key={kind}>{kind}</span>
        ))}
        <span>Son ölçüm</span>
      </div>
      {agents.map((a) => {
        const m = a.metrics
        const disk = m && defaultDisk(m)
        const gpu = m && defaultGPU(m)
        return (
          <a key={a.id} className="metric-row data-row" href={'#agents/' + a.id}>
            <span className="cut">
              <b>{a.name}</b>
              <small>{a.ip || '—'}</small>
            </span>
            <Status agent={a} />
            {kinds.map((kind) => (
              <span key={kind} className="metric-cell">
                <small aria-hidden>{kind}</small>
                <span className="sr-only">{kind}</span>
                <Meter
                  kind={kind}
                  value={m ? metric(m, kind, disk ?? undefined, gpu ?? undefined) : null}
                />
                {kind === 'GPU' && gpuMaintenance(m) && (
                  <span className="gpu-hint warning-text">Bakım</span>
                )}
              </span>
            ))}
            <span className="metric-age" title={m ? when(m.at) : undefined}>
              {timestamp(a, end)}
            </span>
            <ChevronRight size={16} />
          </a>
        )
      })}
      <p className="metric-legend">
        Birden fazla disk veya GPU varsa en yüksek kullanım gösterilir. Ayrıntılar için ajanı seçin.
      </p>
    </>
  )
}

type DiskPolicy = { version: number; enabled: boolean; high: number; clear: number; minutes: number }
function DiskEditor({
  agent,
  policy,
  editable,
}: {
  agent: number
  policy: DiskPolicy
  editable: boolean
}) {
  const [draft, set] = useState(policy)
  const [error, fail] = useState('')
  const [busy, wait] = useState(false)
  const { reload } = useContext(Clock)
  const invalid = draft.clear >= draft.high
  return (
    <details className="disk-policy">
      <summary>
        Disk doluluğu alarmı ·{' '}
        {policy.enabled ? '%' + policy.high + ' ve üzeri · ' + policy.minutes + ' dk' : 'Kapalı'}
      </summary>
      <p>
        Her bölüm ayrı izlenir. Alarm, eşiği aşan tüm bölümler kapanış yüzdesinin altına indiğinde
        kapanır.
      </p>
      {editable && (
        <form
          onSubmit={async (event) => {
            event.preventDefault()
            if (invalid || busy) return
            wait(true)
            fail('')
            try {
              await api('agents/' + agent + '/disk', 'PUT', draft)
              reload()
            } catch (err) {
              fail(message(err))
            } finally {
              wait(false)
            }
          }}
        >
          <label className="inline">
            <input
              type="checkbox"
              checked={draft.enabled}
              onChange={(e) => set({ ...draft, enabled: e.target.checked })}
            />{' '}
            Disk alarmını etkinleştir
          </label>
          <div className="inline wrap">
            {(
              [
                ['high', 'Açılış (%)'],
                ['minutes', 'Süre (dk)'],
                ['clear', 'Kapanış (%)'],
              ] as const
            ).map(([name, label]) => (
              <label key={name}>
                {label}
                <input
                  type="number"
                  required
                  value={draft[name] || ''}
                  min={1}
                  max={name === 'minutes' ? 1440 : 100}
                  onChange={(e) => set({ ...draft, [name]: Number(e.target.value) })}
                />
              </label>
            ))}
            <button
              type="submit"
              className="primary"
              disabled={busy || invalid || JSON.stringify(draft) === JSON.stringify(policy)}
            >
              Disk alarmını kaydet
            </button>
          </div>
          <ErrorNote text={invalid ? 'Kapanış yüzdesi açılıştan düşük olmalı.' : error} />
        </form>
      )}
    </details>
  )
}
type Series = {
  diskPolicy?: DiskPolicy
  start: number
  end: number
  interval: number
  samples: Metrics[]
}
type Point = { at: number; value: number }

function Trend({ series, kind, disk, gpu }: { series: Series; kind: Kind; disk?: Disk; gpu?: GPU }) {
  const [inspect, point] = useState<number>()
  const points: Point[] = []
  const { start, end, interval } = series
  // Keep earlier samples visible during a temporary driver or mount failure.
  if (!gpu && kind === 'GPU')
    gpu = series.samples.reduce<GPU | undefined>((prev, m) => defaultGPU(m) ?? prev, undefined)
  if (!disk && kind === 'Disk')
    disk = series.samples.reduce<Disk | undefined>((prev, m) => defaultDisk(m) ?? prev, undefined)
  for (const sample of series.samples) {
    const value = metric(
      sample,
      kind,
      sample.disks.find((d) => d.mount === disk?.mount),
      sample.gpus.find((g) => g.index === gpu?.index && g.name === gpu.name),
    )
    if (value !== null) points.push({ at: sample.at, value })
  }
  if (!points.length) return <p className="metric-legend">Bu aralıkta kullanılabilir ölçüm yok.</p>
  const x = (p: Point) => (100 * (p.at - start)) / (end - start)
  const index = inspect === undefined ? points.length - 1 : Math.min(inspect, points.length - 1)
  const current = points[index]
  const peak = Math.max(...points.map((p) => p.value))
  function pick(e: PointerEvent<HTMLDivElement>) {
    const rect = e.currentTarget.getBoundingClientRect()
    const target = start + ((e.clientX - rect.left) / rect.width) * (end - start)
    point(
      points.reduce(
        (best, p, i) => (Math.abs(p.at - target) < Math.abs(points[best].at - target) ? i : best),
        0,
      ),
    )
  }
  const path = points
    .map((p, i) => {
      const gap = i === 0 || Math.floor(p.at / interval) - Math.floor(points[i - 1].at / interval) > 1
      return (gap ? 'M' : 'L') + x(p) + ' ' + (100 - p.value) + (gap ? 'h0' : '')
    })
    .join(' ')
  return (
    <div className="trend">
      {points.length === 1 && (
        <p className="trend-first">Bu aralıkta tek ölçüm var. Yeni ölçümler geldikçe grafik oluşur.</p>
      )}
      <div className="spread wrap">
        <span>
          <b>{percent(current.value)}</b> · {when(current.at)}
        </span>
        <span>
          En yüksek {percent(peak)} · {interval / 60000} dk aralık
        </span>
      </div>
      <div className="trend-axis">
        <div className="trend-ticks" aria-hidden>
          <span>%100</span>
          <span>%50</span>
          <span>%0</span>
        </div>
        <div
          className="trend-chart"
          role="slider"
          aria-label={kind + ' ölçüm geçmişi'}
          tabIndex={0}
          aria-valuemin={1}
          aria-valuemax={points.length}
          aria-valuenow={index + 1}
          aria-valuetext={when(current.at) + ' · ' + percent(current.value)}
          onPointerDown={pick}
          onPointerMove={(e) => {
            if (e.pointerType === 'mouse') pick(e)
          }}
          onPointerLeave={(e) => {
            if (e.pointerType === 'mouse') point(undefined)
          }}
          onBlur={() => point(undefined)}
          onKeyDown={(e) => {
            const keys: Record<string, number> = {
              Home: 0,
              End: points.length - 1,
              ArrowLeft: index - 1,
              ArrowDown: index - 1,
              ArrowRight: index + 1,
              ArrowUp: index + 1,
            }
            if (Object.hasOwn(keys, e.key)) {
              e.preventDefault()
              point(Math.max(0, Math.min(keys[e.key], points.length - 1)))
            }
          }}
        >
          <svg aria-hidden viewBox="0 0 100 100" preserveAspectRatio="none">
            <path
              d={path}
              fill="none"
              stroke="currentColor"
              vectorEffect="non-scaling-stroke"
              strokeWidth="2"
              strokeLinejoin="round"
              strokeLinecap="round"
            />
          </svg>
          <span className="trend-marker" aria-hidden style={{ left: x(current) + '%' }}>
            <i style={{ bottom: current.value + '%' }} />
          </span>
        </div>
        <div aria-hidden className="spread trend-time">
          {[0, 0.25, 0.5, 0.75, 1].map((t) => (
            <span key={t}>{clock(start + (end - start) * t)}</span>
          ))}
        </div>
      </div>
      <details>
        <summary>Ölçüm tablosu ({points.length})</summary>
        <div className="trend-table" tabIndex={0} role="region" aria-label={kind + ' ölçüm tablosu'}>
          <table>
            <thead>
              <tr>
                <th>Zaman</th>
                <th>{kind} kullanımı</th>
              </tr>
            </thead>
            <tbody>
              {points
                .slice()
                .reverse()
                .map((p) => (
                  <tr key={p.at}>
                    <td>{when(p.at)}</td>
                    <td>{percent(p.value)}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  )
}

function MetricHistory({
  editable,
  agent,
  kind,
  setKind,
  disk,
  gpu,
}: {
  agent: Agent
  kind: Kind
  editable: boolean
  setKind: (kind: Kind) => void
  disk?: Disk
  gpu?: GPU
}) {
  const [hours, range] = useState('1')
  const { data, error } = useQuery<Series>('agents/' + agent.id + '/metrics?hours=' + hours)
  return (
    <div className="metric-history">
      <div className="spread wrap">
        <div className="tabs">
          {kinds.map((k) => (
            <button key={k} aria-pressed={kind === k} onClick={() => setKind(k)}>
              {k}
            </button>
          ))}
        </div>
        <Filter name="Ölçüm aralığı" value={hours} onChange={range}>
          {['1', '6', '24'].map((h) => (
            <option value={h} key={h}>
              Son {h} saat
            </option>
          ))}
        </Filter>
      </div>
      <ErrorNote text={error} />
      {kind === 'Disk' && data?.diskPolicy && (
        <DiskEditor
          agent={agent.id}
          key={agent.id + '-' + data.diskPolicy.version}
          policy={data.diskPolicy}
          editable={editable}
        />
      )}
      {data ? (
        <Trend
          key={[kind, hours, disk?.mount, gpu?.index].join(':')}
          series={data}
          kind={kind}
          disk={disk}
          gpu={gpu}
        />
      ) : (
        !error && <p>Ölçümler yükleniyor…</p>
      )}
    </div>
  )
}

export function SystemMetrics({
  agent,
  end,
  editable = false,
}: {
  agent: Agent
  end: number
  editable?: boolean
}) {
  const [kind, select] = useState<Kind>()
  const m = agent.metrics
  const [mount, setMount] = useState(() => (m ? defaultDisk(m)?.mount : undefined))
  const [device, setDevice] = useState(() => (m ? defaultGPU(m)?.index : undefined))
  if (!m)
    return agent.host ? (
      <p className="metric-empty">
        <ChartNoAxesCombined size={16} />
        Son 24 saatte sistem ölçümü alınmadı. Ajan sürümünü ve bağlantısını kontrol edin.
      </p>
    ) : null
  const disk = m.disks.find((d) => d.mount === mount) ?? defaultDisk(m)
  const gpu = m.gpus.find((g) => g.index === device) ?? defaultGPU(m)
  const hints: Record<Kind, string> = {
    CPU: m.cpuPercent === null ? 'Okunamadı' : 'Tüm çekirdekler',
    RAM: memory(m.memory),
    Disk: disk ? disk.mount + ' · ' + size(disk.available) + ' boş' : 'Okunamadı',
    GPU: gpu
      ? gpu.name + (gpu.temperature !== null ? ' · ' + format.format(gpu.temperature) + ' °C' : '')
      : m.gpuStatus === 'unsupported'
        ? 'nvidia-smi bulunamadı'
        : 'GPU okunamadı',
  }
  const stale = staleMeasurement(agent, end)
  return (
    <section className="panel system-metrics" aria-label="Sistem ölçümleri">
      <div className="spread metric-header">
        <h2>Sistem ölçümleri</h2>
        <span className={stale ? 'warning-text' : 'muted'} title={when(m.at)}>
          {stale ? 'Güncel değil · ' + when(m.at) : 'Son ölçüm · ' + clock(m.at, true)}
        </span>
        <button className="link" aria-expanded={!!kind} onClick={() => select(kind ? undefined : 'CPU')}>
          {kind ? 'Geçmişi gizle' : 'Geçmiş'}
          {kind ? <ChevronUp /> : <ChevronDown />}
        </button>
      </div>
      <div className="readouts">
        {kinds.map((k) => {
          const Icon = icons[k]
          const value = metric(m, k, disk, gpu)
          return (
            <button
              className="readout"
              key={k}
              aria-pressed={kind === k}
              aria-label={k + ' geçmişi, ' + percent(value) + ', ' + hints[k]}
              onClick={() => select(kind === k ? undefined : k)}
            >
              <span className="inline">
                <Icon size={16} />
                {k}
              </span>
              <Meter value={value} kind={k} />
              <span className="readout-hint" title={hints[k]}>
                {hints[k]}
              </span>
            </button>
          )
        })}
      </div>
      <div className="metric-devices inline wrap">
        {disk && (
          <div className="inline wrap">
            {m.disks.length > 1 ? (
              <Filter name="Disk bölümü" value={disk.mount} onChange={setMount}>
                {m.disks.map((d) => (
                  <option key={d.mount} value={d.mount}>
                    {d.mount}
                  </option>
                ))}
              </Filter>
            ) : (
              <span>Disk {disk.mount}</span>
            )}
            <span className={Number(diskPercent(disk)) >= 90 ? 'warning-text' : ''}>
              {Number(diskPercent(disk)) >= 90 ? 'Yüksek doluluk · ' : ''}
              {memory(disk)}
            </span>
          </div>
        )}
        {gpu && (
          <div className="inline wrap">
            {m.gpus.length > 1 ? (
              <Filter
                name="Ekran kartı"
                value={String(gpu.index)}
                onChange={(v) => setDevice(Number(v))}
              >
                {m.gpus.map((g) => (
                  <option key={g.index} value={String(g.index)}>
                    GPU {g.index} · {g.name}
                  </option>
                ))}
              </Filter>
            ) : null}
            <span>GPU belleği · {memory(gpu.memory)}</span>
          </div>
        )}
        <GPUHealth sample={m} agentId={agent.id} />
      </div>
      {kind && (
        <MetricHistory
          editable={editable}
          agent={agent}
          kind={kind}
          setKind={select}
          disk={disk}
          gpu={gpu}
        />
      )}
    </section>
  )
}
