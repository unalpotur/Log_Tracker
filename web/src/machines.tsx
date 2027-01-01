import { Rollout } from './Rollout'
import { useContext, useState, useEffect, useRef } from 'react'
import {
  ArrowRight,
  ChevronRight,
  Server,
  Settings2,
  ScrollText,
  SquareTerminal,
  Check,
  Plus,
  CircleAlert,
  Radio,
  HeartPulse,
  HardDrive,
} from 'lucide-react'
import {
  api,
  Clock,
  RoleContext,
  clock,
  relative,
  num,
  size,
  useQuery,
  when,
  message,
  alarmSource,
  type Overview,
  type Agent,
  type Source,
  type Alarm,
} from './api'
import { ErrorNote, SearchBox, Status, Filter, FaultIcon } from './ui'
import { AlarmDetail } from './history'
import { RuleEditor } from './RuleEditor'
import { KubeDetails, KubeSource, KubeLastLog } from './Kubernetes'
import { KubeInventory, type KubeRowView } from './KubeInventory'
import { DockerSettings, DockerSource } from './DockerSettings'
import { MetricList, SystemMetrics } from './SystemMetrics'

type AgentProps = { data: Overview; add: () => void }
type Period = { hours: string; setHours: (s: string) => void }
const ranges: Record<string, string> = {
  '1': 'Son 1 saat',
  '6': 'Son 6 saat',
  '24': 'Son 24 saat',
  '168': 'Son 7 gün',
}

function Volume({ data, hours, setHours }: { data: Overview } & Period) {
  const [hover, point] = useState<number>()
  const [metric, select] = useState<'total' | 'errors' | 'warnings'>('total')
  const bins = data.buckets
  const values = bins.map((b) => b[metric])
  const max = Math.max(...values)
  const unit = 10 ** Math.max(0, Math.floor(Math.log10(Math.max(1, max / 4))))
  const step = (Math.floor(max / 4 / unit) + 1) * unit
  const x = (i: number) => ((i + 0.5) * 100) / bins.length
  const y = (n: number) => 100 - (100 * n) / (4 * step)
  const at = (f: number) => data.start + f * (data.end - data.start)
  const points = values.map((n, i) => x(i) + ',' + y(n)).join(' ')
  const marks = [0, 0.25, 0.5, 0.75, 1]
  const color = { total: 'var(--accent)', errors: 'var(--danger)', warnings: 'var(--warning)' }[metric]
  return (
    <section className="panel volume">
      <div className="panel-head spread">
        <h2>Log hacmi</h2>
        <Filter name="Grafik zaman aralığı" value={hours} onChange={setHours}>
          {Object.entries(ranges).map(([v, name]) => (
            <option key={v} value={v}>
              {name}
            </option>
          ))}
        </Filter>
      </div>
      <div className="tabs">
        {(['total', 'errors', 'warnings'] as const).map((m, i) => (
          <button key={m} aria-pressed={metric === m} onClick={() => select(m)}>
            {['Tümü', 'Hatalar', 'Uyarılar'][i]} <span>{num(bins.reduce((s, b) => s + b[m], 0))}</span>
          </button>
        ))}
      </div>
      <div className="plot" style={{ color }}>
        {marks.map((f) => (
          <div className="gridline" key={f} style={{ top: f * 100 + '%' }}>
            <span>{num(4 * step * (1 - f))}</span>
          </div>
        ))}
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="fade" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="currentColor" stopOpacity=".24" />
              <stop offset="1" stopColor="currentColor" stopOpacity=".015" />
            </linearGradient>
          </defs>
          {max > 0 && (
            <polygon
              points={x(0) + ',100 ' + points + ' ' + x(bins.length - 1) + ',100'}
              fill="url(#fade)"
            />
          )}
          <polyline
            points={points}
            vectorEffect="non-scaling-stroke"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinejoin="round"
            fill="none"
          />
        </svg>
        <div
          className="hover-layer"
          role="slider"
          tabIndex={0}
          aria-label="Zaman dilimindeki log sayısı"
          aria-valuemin={1}
          aria-valuemax={bins.length}
          aria-valuenow={(hover ?? 0) + 1}
          aria-valuetext={
            when(at((hover ?? 0) / bins.length)) + ' · ' + num(values[hover ?? 0]) + ' log'
          }
          onPointerMove={(e) => {
            const b = e.currentTarget.getBoundingClientRect()
            point(
              Math.max(
                0,
                Math.min(bins.length - 1, Math.floor(((e.clientX - b.left) * bins.length) / b.width)),
              ),
            )
          }}
          onPointerLeave={() => point(undefined)}
          onFocus={() => point(hover ?? 0)}
          onBlur={() => point(undefined)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
              e.preventDefault()
              point(
                Math.max(0, Math.min(bins.length - 1, (hover ?? 0) + (e.key === 'ArrowLeft' ? -1 : 1))),
              )
            }
          }}
        >
          {hover !== undefined && (
            <div className="marker" style={{ left: x(hover) + '%' }}>
              <i style={{ top: y(values[hover]) + '%' }} />
              <span className={hover >= bins.length / 2 ? 'flip' : ''}>
                {clock(at(hover / bins.length))} – {clock(at((hover + 1) / bins.length))} ·{' '}
                {num(values[hover])}
              </span>
            </div>
          )}
        </div>
        <div className="xaxis">
          {marks.map((f) => (
            <span key={f}>
              {hours === '168'
                ? new Date(at(f)).toLocaleDateString('tr-TR', { month: 'short', day: 'numeric' })
                : clock(at(f))}
            </span>
          ))}
        </div>
      </div>
    </section>
  )
}

export function Dashboard({ data, hours, setHours, add }: AgentProps & Period) {
  const [selected, choose] = useState<Alarm>()
  const active = data.agents.filter((a) => !a.removedAt)
  const online = active.filter((a) => a.online).length
  const tracked = data.agents.reduce((n, a) => n + a.tracked, 0)
  const total = data.buckets.reduce((n, b) => n + b.total, 0)
  return (
    <>
      <section className="stats panel" aria-label="Sistem özeti">
        <a href="#agents">
          <span>Çevrimiçi ajan</span>
          <strong>
            <i className={online ? 'dot' : ''} />
            {online} <small>/ {active.length}</small>
          </strong>
        </a>
        <a href="#agents">
          <span>Takip edilen kaynak</span>
          <strong>{num(tracked)}</strong>
        </a>
        <a href={'#logs?hours=' + hours}>
          <span>
            Toplam log <span className="period">· {ranges[hours].toLocaleLowerCase('tr')}</span>
          </span>
          <strong>{num(total)}</strong>
        </a>
        <a href="#alarms">
          <span>
            Açık alarm
            {data.healthOpen > 0 && (
              <span className="period"> · {num(data.healthOpen)} sağlık alarmı</span>
            )}
          </span>
          <strong>
            {data.open > 0 && <i className="dot bad" />}
            {num(data.open)}
          </strong>
        </a>
      </section>
      {active.length === 0 ? (
        <section className="panel start">
          <Server className="accent" size={28} />
          {data.user.role !== 'admin' ? (
            <>
              <h2>Görüntülenecek etkin ajan yok</h2>
              <p>Yöneticinizden grup üyeliğinizi ve gruptaki ajanları kontrol etmesini isteyin.</p>
            </>
          ) : (
            <>
              <h2>İlk Linux makinenizi bağlayın</h2>
              <p>
                {data.installURL
                  ? 'SSH bilgilerini girin. Kurulum bitince servisleri seçip log takibini başlatabilirsiniz.'
                  : 'Ajan anahtarı oluşturup Linux paketini kurun. Ardından servislerinizi seçebilirsiniz.'}
              </p>
              <button className="primary" onClick={add}>
                Makine bağla <ArrowRight />
              </button>
            </>
          )}
        </section>
      ) : (
        <>
          <div className="insights">
            <Volume data={data} hours={hours} setHours={setHours} />
            <section className="panel recent">
              <div className="panel-head spread">
                <h2>Son alarmlar</h2>
                <a className="link" href="#alarms">
                  Tümünü gör <ArrowRight />
                </a>
              </div>
              {data.alarms.length === 0 && <p className="empty">Açık alarm bulunmuyor.</p>}
              {data.alarms.map((a) => (
                <button key={a.id} className="alarm-row" onClick={() => choose(a)}>
                  {a.category === 'log' ? (
                    <FaultIcon level={a.level} />
                  ) : (
                    <HeartPulse size={18} className="danger" aria-label="Sağlık alarmı" />
                  )}
                  <span className="cut">
                    <b>{a.message}</b>
                    <small>
                      {a.agent} · {alarmSource(a)}
                    </small>
                  </span>
                  <span className="ago" title={when(a.last)}>
                    {relative(a.last, data.end)}
                  </span>
                </button>
              ))}
            </section>
          </div>
          <AgentList data={data} compact add={add} />
          {selected && <AlarmDetail alarm={selected} asOf={data.end} close={() => choose(undefined)} />}
        </>
      )}
    </>
  )
}
export function AgentList({ data, compact, add }: AgentProps & { compact?: boolean }) {
  const [rollout, showRollout] = useState(false)
  const [search, set] = useState('')
  const [metrics, compare] = useState(false)
  const [status, filter] = useState('')
  const agents = data.agents.filter(
    (a) =>
      (a.name + ' ' + a.host + ' ' + a.ip + ' ' + a.group + ' ' + (a.cluster?.name || ''))
        .toLowerCase()
        .includes(search.toLowerCase()) &&
      (status === 'removed'
        ? !!a.removedAt
        : !a.removedAt && (!status || (status === 'up' ? a.online : !a.online))),
  )
  return (
    <section className="panel list">
      {rollout && <Rollout overview={data} close={() => showRollout(false)} />}
      <div className="panel-head spread">
        {compact ? (
          <h2>
            Ajanlar <span className="num">{agents.length}</span>
          </h2>
        ) : (
          <div className="tabs machine-view">
            <button aria-pressed={!metrics} onClick={() => compare(false)}>
              Ajan listesi <span>{agents.length}</span>
            </button>
            <button aria-pressed={metrics} onClick={() => compare(true)}>
              Sistem ölçümleri
            </button>
          </div>
        )}
        <div className="tools">
          {!compact &&
            data.user.role === 'admin' &&
            !data.demo &&
            !!data.installURL &&
            location.protocol === 'https:' && (
              <button className="secondary" onClick={() => showRollout(true)}>
                Ajan sürümleri
              </button>
            )}
          <SearchBox value={search} set={set} hint="Ajan veya IP ara" />
          {!compact && (
            <Filter name="Bağlantı durumu" value={status} onChange={filter}>
              <option value="">Tüm durumlar</option>
              <option value="up">Çevrimiçi</option>
              <option value="down">Bağlı olmayanlar</option>
              <option value="removed">Kaldırılanlar</option>
            </Filter>
          )}
          {compact && (
            <a href="#agents" className="link">
              Tümünü gör <ArrowRight />
            </a>
          )}
        </div>
      </div>
      {metrics && agents.length > 0 && <MetricList agents={agents} end={data.end} />}
      {!metrics && agents.length > 0 && (
        <div className="agent-row labels" aria-hidden="true">
          <span>Ajan adı</span>
          <span>Durum</span>
          <span>IP adresi</span>
          <span>Servis</span>
          <span>Docker</span>
          <span>Takipte</span>
          <span>Açık alarm</span>
          <span>Son bağlantı</span>
        </div>
      )}
      {!metrics &&
        agents.slice(0, compact ? 6 : undefined).map((a) => (
          <a href={'#agents/' + a.id} key={a.id} className="agent-row data-row">
            <span className="machine">
              <Server size={17} />
              <span className="cut">
                <b>{a.name}</b>
                {a.cluster && (
                  <small className="customer-name kube-cluster">
                    Kubernetes · {a.cluster.name} · {a.kubernetes} kaynak
                  </small>
                )}
                {a.group && <small className="customer-name">{a.group}</small>}
                {!!a.pauseUntil && (
                  <small className="window-label" title={when(a.pauseUntil)}>
                    Planlı bakım
                  </small>
                )}
              </span>
              {!!(a.issue || a.issues) && (
                <CircleAlert className="warning-text" aria-label="Kaynak erişim sorunu" size={15} />
              )}
            </span>
            <Status agent={a} />
            <span className="ip">{a.ip || '—'}</span>
            <span>
              {a.host ? a.services : '—'}
              <small> servis</small>
            </span>
            <span>
              {a.host ? a.dockers : '—'}
              <small> Docker</small>
            </span>
            <span>
              {a.tracked}
              <small> takipte</small>
            </span>
            <span className={a.alarms ? 'count-danger' : ''}>
              {a.alarms}
              <small> alarm</small>
            </span>
            <span title={when(a.lastSeen)}>{relative(a.lastSeen, data.end)}</span>
            <ChevronRight size={16} />
          </a>
        ))}
      {!agents.length &&
        (data.agents.length ? (
          <p className="empty">Aramanızla eşleşen ajan yok.</p>
        ) : data.user.role !== 'admin' ? (
          <p className="empty">Grubunuza atanmış ajan yok.</p>
        ) : (
          <button className="link empty" onClick={add}>
            İlk ajanı ekle <Plus />
          </button>
        ))}
    </section>
  )
}

const states: Record<string, string> = {
  running: 'Çalışıyor',
  exited: 'Çıkış yaptı',
  failed: 'Başarısız',
  dead: 'Durduruldu',
  inactive: 'Etkin değil',
  paused: 'Duraklatıldı',
  created: 'Oluşturuldu',
  restarting: 'Başlatılıyor',
  'auto-restart': 'Başlatılıyor',
  stopped: 'Durduruldu',
  active: 'Etkin',
}
function LogQueue({ agent }: { agent: Agent }) {
  const q = agent.queue
  if (!q)
    return agent.lastSeen ? (
      <p className="queue-summary">
        <HardDrive aria-hidden="true" /> Ajan yerel kuyruk bilgisi göndermedi.
      </p>
    ) : null
  const state = q.full ? 'Kuyruk dolu' : q.batches ? 'Aktarım bekliyor' : 'Boş'
  return (
    <section className="queue-summary" aria-label="Yerel log kuyruğu">
      <span className="queue-state">
        <HardDrive aria-hidden="true" /> Yerel log kuyruğu
        <strong role="status" className={q.full ? 'warning-text' : undefined}>
          {agent.online ? state : 'Son durum · ' + state}
        </strong>
      </span>
      {q.batches > 0 && (
        <span>
          {num(q.events)} kayıt · {num(q.batches)} paket
        </span>
      )}
      <span>
        {size(q.bytes)} / {size(q.limit)}
      </span>
      {q.oldest > 0 && <span>En eski paket {when(q.oldest)}</span>}
      <span>Son bildirim {when(q.reportedAt)}</span>
      {!!q.rejected && (
        <p className="notice" role="status">
          {num(q.rejected)} geçersiz kayıt ajanda şifreli olarak ayrıldı. Son kaynak #{q.rejectedSource}.
          Ajan günlüğünü ve kaynak saatini kontrol edin.
        </p>
      )}
      {q.full && (
        <p className="notice">
          Yer açılana kadar yeni paketler bekler. Merkez bağlantısını ve makinenin disk alanını kontrol
          edin.
        </p>
      )}
    </section>
  )
}

export function Sources({
  agent,
  end,
  manage,
  initialKube,
}: {
  agent: Agent
  end: number
  manage?: () => void
  initialKube?: boolean
}) {
  const { reload } = useContext(Clock)
  const role = useContext(RoleContext)
  const { data: sources, error } = useQuery<Source[]>(
    agent.removedAt ? '' : 'agents/' + agent.id + '/sources',
  )
  const clusterOnly = !!agent.cluster && !agent.services && !agent.dockers
  const [type, select] = useState(clusterOnly || initialKube ? 'kubernetes' : '')
  const list = useRef<HTMLElement>(null)
  const jump = useRef(initialKube)
  useEffect(() => {
    if (jump.current && sources) {
      jump.current = false
      list.current?.scrollIntoView({ block: 'start', behavior: 'instant' })
    }
  }, [sources])
  const [kubeID, inspect] = useState<number>()
  const kube = sources?.find((s) => s.id === kubeID)
  const hasKube = !!agent.cluster || sources?.some((s) => s.kube)

  const [term, set] = useState('')
  const [edit, show] = useState<Source>()
  const [trackingId, setTrackingId] = useState<number>()
  const docker = sources?.find((s) => s.id === trackingId)
  const [busy, wait] = useState<number>()
  const [failure, report] = useState('')
  const [limit, more] = useState(50)
  if (agent.removedAt)
    return (
      <section className="panel panel-head spread agent-info">
        <p>
          Takip {when(agent.removedAt)} tarihinde sonlandırıldı. Geçmiş kayıtlar saklama politikasına
          tabidir.
        </p>
        <a className="link" href={'#logs?agent=' + agent.id}>
          Logları gör <ArrowRight />
        </a>
      </section>
    )
  const group = (s: Source, t: string) =>
    (!s.kube || s.present || s.tracked) && (t === 'tracking' ? s.tracked : !t || s.kind === t)
  const search = term.trim().toLowerCase()
  const matches = (s: Source) =>
    !search ||
    [
      s.name,
      s.kube?.node,
      s.kube?.uid,
      s.kube?.owner,
      s.detail,
      s.key,
      s.compose?.project,
      s.compose?.service,
    ]
      .join(' ')
      .toLowerCase()
      .includes(search)
  const grouped = type === 'kubernetes' && hasKube
  const filtered = sources?.filter((s) => group(s, type) && (grouped || matches(s)))
  async function save(id: number, tracked: boolean) {
    wait(id)
    report('')
    try {
      await api('sources/' + id, 'PATCH', { tracked })
      reload()
    } catch (e) {
      report(message(e))
    } finally {
      wait(undefined)
    }
  }
  const renderRow = (s: Source, view?: KubeRowView) => (
    <div
      key={s.id}
      className={
        s.kube
          ? 'source-row data-row kube-row' + (view?.nested ? ' kube-child' : '')
          : 'source-row data-row'
      }
    >
      {s.kube ? (
        <KubeSource source={s} view={view} open={() => inspect(s.id)} />
      ) : s.kind === 'docker' ? (
        <DockerSource source={s} open={() => setTrackingId(s.id)} />
      ) : (
        <div className="machine">
          <Settings2 />
          <div className="cut">
            <b>{s.name}</b>
            <small title={s.detail}>
              {s.kind === 'file' ? 'Dosya' : 'systemd'} · {s.detail || s.key}
            </small>
          </div>
        </div>
      )}
      <span className={'status ' + (s.present && s.state === 'running' ? 'online' : '')}>
        <i />
        {s.present
          ? s.kind === 'file'
            ? s.state === 'running'
              ? 'Okunabilir'
              : 'Okunamıyor'
            : s.kind === 'service' && s.state === 'exited'
              ? 'Tamamlandı'
              : s.kube
                ? (
                    {
                      running: 'Hazır',
                      NotReady: 'Hazır değil',
                      unknown: 'Bilinmiyor',
                      completed: 'Tamamlandı',
                      Pending: 'Bekliyor',
                      ReplicaUnavailable: 'Replika eksik',
                      NodeNotReady: 'Hazır değil',
                      ImagePullBackOff: 'İmaj hatası',
                      CrashLoopBackOff: 'Çökme döngüsü',
                      Failed: 'Başarısız',
                    } as Record<string, string>
                  )[s.state] || s.state
                : states[s.state] || s.state
          : s.kind === 'docker' && agent.dockerEnabled === false
            ? 'Erişim kapalı'
            : 'Bulunamadı'}
      </span>
      <a
        className={s.alarms ? 'count-danger' : ''}
        href={'#alarms?agent=' + agent.id + '&source=' + s.id}
      >
        {s.alarms} <small>alarm</small>
        {!!s.pauseUntil && !agent.pauseUntil && (
          <small className="window-label" title={'Bakım bitişi ' + when(s.pauseUntil)}>
            Bakımda
          </small>
        )}
      </a>
      {view ? (
        <KubeLastLog source={s} related={view.related} agent={agent.id} end={end} />
      ) : (
        <span title={s.since ? 'Takip başlangıcı ' + when(s.since) : undefined}>
          {!s.tracked ? '—' : s.cursor > s.since ? when(s.cursor) : 'Bekliyor'}
        </span>
      )}
      <div className="actions">
        {s.tracked && (
          <a
            className="icon"
            href={'#live?agent=' + agent.id + '&source=' + s.id}
            aria-label={s.name + ' canlı logları'}
            title="Canlı izle"
          >
            <SquareTerminal />
          </a>
        )}
        {(!view || s.tracked || !!s.lastLogAt || !!s.since) && (
          <a
            className="icon"
            href={'#logs?agent=' + agent.id + '&source=' + s.id}
            aria-label={s.name + ' logları'}
            title="Logları gör"
          >
            <ScrollText />
          </a>
        )}
        {role === 'viewer' ? (
          <span className={s.tracked ? 'accent' : 'muted'}>{s.tracked ? 'Takipte' : 'Takip dışı'}</span>
        ) : (
          <>
            <button
              className={
                'icon ' +
                (s.rule ||
                s.rules ||
                s.policy.threshold > 1 ||
                s.policy.quietMinutes ||
                s.policy.repeatMinutes ||
                !s.healthEnabled ||
                s.policy.muted
                  ? 'accent'
                  : '')
              }
              aria-label={s.name + ' alarm kuralı'}
              title={
                (s.rules && 'Gelişmiş alarm kuralı') ||
                s.rule ||
                (s.policy.threshold > 1
                  ? s.policy.windowMinutes + ' dk içinde ' + s.policy.threshold + ' hata'
                  : 'Alarm kuralı')
              }
              onClick={() => {
                report('')
                show(s)
              }}
            >
              <Radio />
            </button>
            <button
              className={'secondary follow ' + (s.tracked ? 'tracked' : '')}
              disabled={busy === s.id || (!s.present && !s.tracked)}
              onClick={() => save(s.id, !s.tracked)}
            >
              {s.tracked ? <Check /> : <Plus />}
              {s.tracked ? 'Takibi bırak' : 'Takip et'}
            </button>
          </>
        )}
      </div>
      {s.issue && <p className="notice">{s.issue}</p>}
    </div>
  )
  return (
    <>
      <div className="spread agent-info">
        <p>
          {agent.group && agent.group + ' · '}
          {agent.host || 'İlk bağlantı bekleniyor'} · {agent.ip || '—'} · Son bağlantı{' '}
          {when(agent.lastSeen)}
        </p>
        <a className="link" href={'#logs?agent=' + agent.id}>
          Logları gör <ArrowRight />
        </a>
      </div>
      <LogQueue agent={agent} />
      {!!agent.pauseUntil && (
        <p className="notice">
          Planlı bakım nedeniyle bu ajanın bildirimleri {when(agent.pauseUntil)} tarihine kadar
          bekletiliyor.{' '}
          {role === 'admin' && (
            <a className="accent" href="#notifications">
              Bakım planlarını gör
            </a>
          )}
        </p>
      )}
      {agent.issue && <p className="notice">{agent.issue}</p>}
      {agent.dockerEnabled === false && sources?.some((s) => s.kind === 'docker' && s.tracked) && (
        <p className="notice">
          Docker erişimi kapalı. Konteyner takibi duraklatıldı.{' '}
          {role === 'admin' && 'Ajanı yönet bölümünden erişimi yeniden açabilirsiniz.'}
        </p>
      )}
      {!!agent.issues && (
        <p className="notice">
          {agent.issues} takip edilen kaynağa erişilemiyor. Ayrıntılar kaynak satırında gösteriliyor.
        </p>
      )}
      {!agent.online && agent.lastSeen > 0 && (
        <p className="notice">
          Son bilinen envanter gösteriliyor. Değişiklikler ajan bağlandığında uygulanacak.
        </p>
      )}
      {agent.healthOpen > 0 && (
        <a className="link health-link" href={'#alarms?agent=' + agent.id + '&category=health'}>
          <HeartPulse /> {num(agent.healthOpen)} açık sağlık alarmı <ArrowRight />
        </a>
      )}
      {!clusterOnly && <SystemMetrics editable={role === 'admin'} agent={agent} end={end} />}
      <section className="panel list sources kube-panel" ref={list}>
        <div className="panel-head spread">
          <div className="tabs">
            {[
              ...(clusterOnly
                ? []
                : [
                    ['', 'Tümü'],
                    ['service', 'Servisler'],
                    ['docker', 'Docker'],
                  ]),
              ...(sources?.some((s) => s.kind === 'file') ? [['file', 'Dosyalar']] : []),
              ['kubernetes', 'Kubernetes'],
              ['tracking', 'Takipte'],
            ].map(([key, label]) => (
              <button
                key={key}
                aria-pressed={key === type}
                onClick={() => {
                  select(key)
                  more(50)
                  if (key === 'kubernetes' || type === 'kubernetes') {
                    history.replaceState(
                      null,
                      '',
                      '#agents/' + agent.id + (key === 'kubernetes' ? '?tab=kubernetes' : ''),
                    )
                  }
                }}
              >
                {label} <span>{sources?.filter((s) => group(s, key)).length ?? '—'}</span>
              </button>
            ))}
          </div>
          <SearchBox hint="Kaynak ara" value={term} set={set} />
        </div>
        {type === 'kubernetes' && hasKube && !agent.cluster && (
          <p className="notice">
            Kubernetes bağlantısı kapalı. Önceki takipler ve arşiv korunuyor.{' '}
            {manage && (
              <button className="link" onClick={manage}>
                Kubernetes erişimini yönet <ArrowRight />
              </button>
            )}
          </p>
        )}
        <ErrorNote text={error || (!edit ? failure : '')} retry={reload} />
        {grouped && filtered ? (
          <KubeInventory
            agent={agent}
            sources={filtered}
            matches={matches}
            searching={!!search}
            viewer={role === 'viewer'}
            render={renderRow}
          />
        ) : filtered?.length ? (
          <>
            <div className="source-row labels" aria-hidden="true">
              <span>Kaynak</span>
              <span>Durum</span>
              <span>Açık alarm</span>
              <span>Son okuma</span>
              <span>İşlemler</span>
            </div>
            {filtered.slice(0, limit).map((s) => renderRow(s))}
            {filtered.length > limit && (
              <button className="link empty" onClick={() => more((n) => n + 50)}>
                Daha fazla göster ({limit} / {filtered.length})
              </button>
            )}
          </>
        ) : (
          <p className="empty">
            {!filtered ? (
              'Envanter yükleniyor…'
            ) : !agent.host ? (
              'Ajan ilk kez bağlandığında kaynaklar burada görünecek.'
            ) : type === 'kubernetes' && !hasKube ? (
              <>
                Bu ajan Kubernetes envanteri göndermiyor.{' '}
                {manage ? (
                  <button className="link" onClick={manage}>
                    Kubernetes erişimini yönet <ArrowRight />
                  </button>
                ) : (
                  'Namespace erişimi için yöneticiye başvurun.'
                )}
              </>
            ) : (
              'Eşleşen kaynak bulunamadı.'
            )}
          </p>
        )}
      </section>
      {kube?.kube && <KubeDetails source={kube} agent={agent} close={() => inspect(undefined)} />}
      {edit && <RuleEditor source={edit} close={() => show(undefined)} />}
      {docker && (
        <DockerSettings key={docker.id} source={docker} close={() => setTrackingId(undefined)} />
      )}
    </>
  )
}
