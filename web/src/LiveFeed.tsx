import { KubeOrigin } from './Kubernetes'
import { memo, useContext, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import { ChevronRight, Pause, Play, WrapText } from 'lucide-react'
import { Clock, num, when, type Agent, type Log, type Source } from './api'
import { Level } from './ui'
import './live.css'

const limit = 100
type Frame = { rows: Log[]; reset: boolean; more: boolean }
type Snapshot = { rows: Log[]; received: number }
type State = 'connecting' | 'connected' | 'retry' | 'catchingUp'
const labels = {
  connecting: 'Bağlanıyor',
  connected: 'Bağlı',
  retry: 'Yeniden bağlanıyor',
  catchingUp: 'Eksik kayıtlar alınıyor',
}

// One subscription per filter. A hidden tab releases its connection. Both
// visibility changes and network failures resume at the last complete frame.
function useStream(query: string, invalid: boolean) {
  const { reload } = useContext(Clock)
  const checkSession = useEffectEvent(() => reload())
  const [state, setState] = useState<State>('connecting')
  const [latest, update] = useState<Snapshot>()
  useEffect(() => {
    if (invalid) return
    let stream: EventSource | undefined
    let cursor = ''
    let timer: ReturnType<typeof setTimeout>
    let delay = 1000
    function disconnect() {
      clearTimeout(timer)
      stream?.close()
      stream = undefined
    }
    function retry() {
      disconnect()
      setState('retry')
      timer = setTimeout(connect, delay)
      delay = Math.min(delay * 2, 10000)
    }
    function watchConnection() {
      clearTimeout(timer)
      timer = setTimeout(retry, 25000)
    }
    function connect() {
      disconnect()
      if (document.hidden) return
      const params = new URLSearchParams(query)
      if (cursor) params.set('after', cursor)
      const source = new EventSource('/api/v1/logs/stream?' + params)
      stream = source
      watchConnection()
      source.onmessage = (event) => {
        if (source !== stream) return
        const frame: Frame = JSON.parse(event.data)
        cursor = event.lastEventId
        delay = 1000
        watchConnection()
        setState(frame.more ? 'catchingUp' : 'connected')
        if (!frame.reset && !frame.rows.length) return
        update((previous) => ({
          rows: frame.reset ? frame.rows : [...(previous?.rows ?? []), ...frame.rows].slice(-limit),
          received: (previous?.received ?? 0) + frame.rows.length,
        }))
      }
      source.addEventListener('signedout', () => {
        if (source !== stream) return
        disconnect()
        window.dispatchEvent(new Event('signedout'))
      })
      source.onerror = () => {
        if (source !== stream) return
        // EventSource does not expose HTTP 401. Recheck via the normal API.
        if (source.readyState === EventSource.CLOSED) checkSession()
        retry()
      }
    }
    function visibility() {
      setState('connecting')
      connect()
    }
    connect()
    document.addEventListener('visibilitychange', visibility)
    return () => {
      document.removeEventListener('visibilitychange', visibility)
      disconnect()
    }
  }, [query, invalid])
  return { state, latest }
}

const stamp = new Intl.DateTimeFormat('tr-TR', {
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  fractionalSecondDigits: 3,
})
const LiveRow = memo(function LiveRow({
  row,
  select,
  last,
}: {
  row: Log
  select: (log: Log) => void
  last: boolean
}) {
  return (
    <button className="live-row" tabIndex={last ? 0 : -1} onClick={() => select(row)}>
      <time title={when(row.time)}>{stamp.format(row.time)}</time>
      <Level value={row.level} />
      <span className="live-origin">
        <span title={row.agent}>{row.agent}</span>
        <span title={row.source}>{row.source}</span>
      </span>
      <span className="log-text">
        <KubeOrigin row={row} />
        {row.message || '—'}
        {row.truncated && '…'}
      </span>
      <ChevronRight size={15} aria-hidden="true" />
    </button>
  )
})

function filterError(filter: URLSearchParams) {
  if (new TextEncoder().encode(filter.get('q') || '').length > 1024)
    return 'Arama metni 1024 baytı geçemez.'
  for (const key of ['agent', 'source']) {
    const id = filter.get(key)
    if (id && (!/^[1-9]\d*$/.test(id) || !Number.isSafeInteger(Number(id))))
      return 'Ajan veya kaynak kimliği geçersiz.'
  }
  const level = filter.get('level')
  if (level && !['info', 'warning', 'error', 'critical'].includes(level)) return 'Log seviyesi geçersiz.'
  return ''
}

function sourceNotice(agent?: Agent, source?: Source) {
  if (source && !source.present) {
    const missing = 'Bu kaynak son envanterde yok.'
    if (source.kind !== 'docker' || !source.tracked) return missing
    if (!source.followReplacements || source.compose?.oneOff)
      return missing + ' Takip bu konteynerin kimliğine sabitlenmiş.'
    return missing + ' ' + (source.issue || 'Aynı ajanda tek bir eşleşme bekleniyor.')
  }
  if (source && !source.tracked) return 'Bu kaynağın takibi kapalı. Arşivdeki son kayıtlar gösteriliyor.'
  if (agent && !agent.online)
    return agent.lastSeen
      ? 'Ajan çevrimdışı. Bağlandığında yeni kayıtlar burada görünecek.'
      : 'Ajanın ilk bağlantısı bekleniyor.'
  return source?.issue
}

type Props = {
  query: string
  paused: boolean
  pause: () => void
  resume: () => void
  select: (log: Log) => void
  agent?: Agent
  source?: Source
}

export function LiveFeed({ query, paused, pause, resume, select, agent, source }: Props) {
  const invalid = filterError(new URLSearchParams(query))
  const { state, latest } = useStream(query, !!invalid)
  const [held, hold] = useState<Snapshot>()
  const [wrap, setWrap] = useState(false)
  const view = useRef<HTMLDivElement>(null)
  const rows = paused && held ? held.rows : latest?.rows
  const pending = paused && latest && held ? latest.received - held.received : 0
  const errors = rows?.filter((r) => r.level === 'critical' || r.level === 'error').length || 0
  const warnings = rows?.filter((r) => r.level === 'warning').length || 0
  const notice = sourceNotice(agent, source)

  // Retain only the frozen view and the newest window, even during a long pause.
  useLayoutEffect(() => {
    if (paused && !held && latest) hold(latest)
    if (!paused && held) hold(undefined)
  }, [paused, held, latest])

  useLayoutEffect(() => {
    const el = view.current
    if (!el || paused) return
    const bottom = () => {
      el.scrollTop = el.scrollHeight
    }
    bottom()
    const resize = new ResizeObserver(bottom)
    resize.observe(el)
    return () => resize.disconnect()
  }, [rows, paused, wrap])

  if (invalid)
    return (
      <p className="error-note" role="alert">
        {invalid}
      </p>
    )
  return (
    <>
      {notice && (
        <p className="notice live-note">
          {notice} {agent && <a href={'#agents/' + agent.id}>Kaynakları gör</a>}
        </p>
      )}
      <div className="live-toolbar">
        <div className="live-summary">
          <span
            className={'live-state ' + (state === 'connected' && paused ? 'paused' : state)}
            role="status"
          >
            <i aria-hidden="true" />
            {state === 'connected' && paused ? 'Duraklatıldı' : labels[state]}
          </span>
          {!!pending ? (
            <span className="accent">
              {num(pending)} yeni kayıt{pending > limit && ' · Son 100 gösterilecek'}
            </span>
          ) : (
            rows && (
              <span className="live-totals">
                <span>
                  {rows.length === limit ? 'Son ' : ''}
                  {rows.length} kayıt
                </span>
                <span className={errors ? 'danger' : ''}>{errors} hata</span>
                <span className={warnings ? 'warning-text' : ''}>{warnings} uyarı</span>
              </span>
            )
          )}
        </div>
        <div className="live-actions">
          <button
            className="icon"
            aria-pressed={wrap}
            title="Satırları sar"
            aria-label="Satırları sar"
            onClick={() => setWrap(!wrap)}
          >
            <WrapText />
          </button>
          <button className="secondary live-pause" onClick={paused ? resume : pause}>
            {paused ? (
              <>
                <Play />
                Devam et
              </>
            ) : (
              <>
                <Pause />
                Duraklat
              </>
            )}
          </button>
        </div>
      </div>
      <div
        className={'live-viewport' + (wrap ? ' wrapped' : '')}
        role="region"
        aria-label="Canlı log kayıtları"
        aria-describedby="live-keys"
        ref={view}
        onKeyDown={(event) => {
          if (!(event.target instanceof HTMLButtonElement)) return
          const keys: Record<string, Element | null> = {
            ArrowUp: event.target.previousElementSibling,
            ArrowDown: event.target.nextElementSibling,
            Home: event.currentTarget.firstElementChild,
            End: event.currentTarget.lastElementChild,
          }
          if (event.key in keys) {
            event.preventDefault()
            const next = keys[event.key]
            if (next instanceof HTMLButtonElement) {
              pause()
              next.focus()
            }
          }
        }}
        onScroll={(e) => {
          const el = e.currentTarget
          if (!paused && el.scrollHeight - el.clientHeight - el.scrollTop > 4) pause()
        }}
      >
        {rows?.length ? (
          rows.map((row, i) => (
            <LiveRow key={row.id} row={row} select={select} last={i === rows.length - 1} />
          ))
        ) : (
          <div className="empty">
            {state === 'retry'
              ? 'Bağlantı kesildi. Yeniden deneniyor…'
              : !rows
                ? 'Akışa bağlanılıyor…'
                : paused
                  ? 'Ekran duraklatıldı.'
                  : 'Bu filtrelere uyan yeni kayıtlar bekleniyor.'}
          </div>
        )}
      </div>
      <span id="live-keys" className="sr-only">
        Kayıtlar arasında yukarı ve aşağı ok tuşlarıyla ilerleyin. Ayrıntı için Enter tuşuna basın.
      </span>
    </>
  )
}
