import { KubeOrigin } from './Kubernetes'
import { useContext, useState, useEffect } from 'react'
import {
  ArrowRight,
  Check,
  ChevronLeft,
  ChevronRight,
  HeartPulse,
  ShieldCheck,
  ScrollText,
  SquareTerminal,
} from 'lucide-react'
import {
  Clock,
  RoleContext,
  api,
  useQuery,
  when,
  clock,
  message,
  useDebounce,
  num,
  alarmSource,
  healthKinds,
  type Overview,
  type Alarm,
  type Log,
  type Source,
  type Page,
} from './api'
import { Modal, Level, Filter, SearchBox, ErrorNote, CopyButton } from './ui'
import { LiveFeed } from './LiveFeed'
import { Analysis } from './Analysis'

type AlarmProps = { alarm: Alarm; close: () => void; asOf: number }

function duration(ms: number) {
  const seconds = Math.max(0, Math.floor(ms / 1000))
  if (seconds < 60) return seconds + ' sn'
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return minutes + ' dk ' + (seconds % 60) + ' sn'
  return num(Math.floor(minutes / 60)) + ' sa ' + (minutes % 60) + ' dk'
}

function healthState(alarm: Alarm) {
  if (alarm.resolution === 'monitoring_stopped') return 'İzleme durduruldu'
  return alarm.resolved ? 'Düzeldi' : 'Açık'
}

function agentCategory(category: string) {
  return category === 'disk_full' || category === 'agent_offline' || category === 'gpu_driver'
}

function PauseNote({ alarm }: { alarm: Alarm }) {
  if (!alarm.pauseUntil) return null
  return (
    <p className="notice">
      Planlı bakım nedeniyle dış bildirimler {when(alarm.pauseUntil)} tarihine kadar bekletiliyor.
    </p>
  )
}

function HealthDetail({ alarm, close, asOf }: AlarmProps) {
  // The incident can recover and disappear from the open list while it is being read.
  const { data, error } = useQuery<Page<Alarm>>('alarms?state=all&id=' + alarm.id)
  const current = data?.rows[0] ?? alarm
  const agentOnly = agentCategory(current.category)
  const gpu = current.category === 'gpu_driver'
  return (
    <Modal title="Sağlık alarmı" close={close}>
      <div className="inline">
        <Level value={current.level} />
        <b>{[current.agent, current.source].filter(Boolean).join(' · ')}</b>
      </div>
      <PauseNote alarm={current} />
      <div className="health-summary">
        <HeartPulse size={19} aria-hidden="true" />
        <div>
          <b>{current.message}</b>
          <p>
            {current.category === 'kubernetes'
              ? 'Ajan bu koşulu Kubernetes envanterinde tespit etti.'
              : current.category === 'disk_full'
                ? 'Disk kullanımı, ayarlanan süre boyunca doluluk eşiğine ulaştı.'
                : gpu
                  ? 'Ajan, NVIDIA sürücüsü ile diskteki modül veya NVML kütüphanesi arasında sürüm farkı tespit etti.'
                  : agentOnly
                    ? 'Merkez 60 saniye boyunca ajandan veri alamadı.'
                    : 'Ajan iki ardışık kontrolde kesinti bildirdi.'}
          </p>
        </div>
      </div>
      <dl>
        <div>
          <dt>Durum</dt>
          <dd>
            <span role="status" aria-atomic="true">
              {healthState(current)}
            </span>
          </dd>
        </div>
        <div>
          <dt>İlk tespit</dt>
          <dd>{when(current.first)}</dd>
        </div>
        {current.resolved && (
          <div>
            <dt>Kapanış</dt>
            <dd>{when(current.resolved)}</dd>
          </div>
        )}
        <div>
          <dt>Alarm süresi</dt>
          <dd>{duration((current.resolved ?? asOf) - current.first)}</dd>
        </div>
      </dl>
      {!current.resolved && (
        <p>
          {current.category === 'kubernetes'
            ? 'Sonraki envanterde bu koşul düzeldiğinde alarm kapanır.'
            : current.category === 'disk_full'
              ? 'Eşiği aşan bölümlerin tamamında kullanım kapanış eşiğinin altına düştüğünde alarm kapanır.'
              : gpu
                ? 'Güncelleme sonrası bakım saatinde yeniden başlatmayı planlayın. Sürüm farkı giderilip GPU ölçümü geldiğinde alarm otomatik kapanır.'
                : agentOnly
                  ? 'Ajan yeniden bağlandığında alarm otomatik kapanır.'
                  : 'Ajan kaynağın yeniden çalıştığını doğruladığında alarm otomatik kapanır.'}
        </p>
      )}
      <ErrorNote text={error} />
      <Analysis key={current.id + '-' + current.resolution} path={'alarms/' + current.id} />
      <div className="spread wrap">
        <a className="link" href={'#agents/' + current.agentId}>
          Ajanı gör <ArrowRight />
        </a>
        {!agentOnly && (
          <a
            className="link"
            href={
              '#logs?agent=' + current.agentId + '&source=' + current.sourceId + '&at=' + current.first
            }
          >
            İlgili loglar <ArrowRight />
          </a>
        )}
      </div>
    </Modal>
  )
}

export function AlarmDetail(props: AlarmProps) {
  if (props.alarm.category !== 'log') return <HealthDetail {...props} />
  return <LogAlarmDetail {...props} />
}

function LogAlarmDetail({ alarm, close }: AlarmProps) {
  const viewer = useContext(RoleContext) === 'viewer'
  const { reload } = useContext(Clock)
  const [error, setError] = useState('')
  const [busy, wait] = useState(false)
  async function resolve() {
    wait(true)
    try {
      await api('alarms/' + alarm.id + '/resolve', 'POST', {})
      reload()
      close()
    } catch (e) {
      setError(message(e))
    } finally {
      wait(false)
    }
  }
  return (
    <Modal title="Alarm ayrıntısı" close={close}>
      <div className="inline">
        <Level value={alarm.level} />
        <b>
          {alarm.agent} · {alarm.source}
        </b>
      </div>
      <PauseNote alarm={alarm} />
      <pre>{alarm.message}</pre>
      <dl>
        <div>
          <dt>Tekrar sayısı</dt>
          <dd>{num(alarm.count)}</dd>
        </div>
        <div>
          <dt>İlk kayıt</dt>
          <dd>{when(alarm.first)}</dd>
        </div>
        <div>
          <dt>Son kayıt</dt>
          <dd>{when(alarm.last)}</dd>
        </div>
        <div>
          <dt>Durum</dt>
          <dd>{alarm.resolved ? 'Çözüldü · ' + when(alarm.resolved) : 'Açık'}</dd>
        </div>
      </dl>
      <ErrorNote text={error} />
      <Analysis key={alarm.id} path={'alarms/' + alarm.id} />
      <div className="spread wrap">
        <a
          className="link"
          href={'#logs?agent=' + alarm.agentId + '&source=' + alarm.sourceId + '&at=' + alarm.last}
        >
          İlgili loglar <ArrowRight />
        </a>
        {!viewer && !alarm.resolved && (
          <button className="primary" onClick={resolve} disabled={busy}>
            <Check />
            Çözüldü olarak işaretle
          </button>
        )}
      </div>
    </Modal>
  )
}

function LogDetail({ log, close }: { log: Log; close: () => void }) {
  const detail = useQuery<Page<Log>>(log.truncated ? 'logs?id=' + log.id : '', false)
  const full = log.truncated ? detail.data?.rows[0] : log
  return (
    <Modal title="Log ayrıntısı" close={close}>
      <div className="inline">
        <Level value={log.level} />
        <b>{when(log.time)}</b>
      </div>
      <a className="link" href={'#agents/' + log.agentId}>
        {log.agent} · {log.source} <ArrowRight />
      </a>
      {full && <KubeOrigin row={full} full />}
      {full ? (
        <pre>{full.message}</pre>
      ) : detail.error || detail.data ? (
        <ErrorNote text={detail.error || 'Kayıt arşivde bulunamadı.'} />
      ) : (
        <p role="status">Tam mesaj yükleniyor…</p>
      )}
      {log.exclusion && (
        <p className="notice">
          {log.exclusion === 'excluded'
            ? 'Bu kayıt, alındığı sırada bir istisnayla eşleştiği için alarm dışında tutuldu.'
            : 'Bu kayıt, alındığı sırada alarm koşullarını karşılamadı.'}
        </p>
      )}
      {full && <Analysis key={full.id} path={'logs/' + full.id} />}
      {full && <CopyButton text={full.message} />}
    </Modal>
  )
}

type HistoryProps = {
  title: string
  data: Overview
  query: string
  alarms: boolean
  live?: { paused: boolean; toggle: () => void }
}

function localDate(raw: string | null) {
  const date = new Date(Number(raw))
  if (!raw || !Number.isFinite(date.getTime()) || date.getTime() < 1) return ''
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

function highlight(text: string, term: string) {
  const q = term.trim()
  if (!q) return text
  const fold = (s: string) => s.replace(/[ıİ]/g, 'i').toLowerCase()
  const i = fold(text).indexOf(fold(q))
  if (i < 0) return text
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  )
}

export function History({ title, data, query, alarms, live }: HistoryProps) {
  const { reload } = useContext(Clock)
  const params = new URLSearchParams(query)
  const [agent, selectAgent] = useState(params.get('agent') || '')
  const [source, selectSource] = useState(
    alarms && agentCategory(params.get('category') || '') ? '' : params.get('source') || '',
  )
  const [level, choose] = useState(alarms ? params.get('state') || 'open' : params.get('level') || '')
  const [severity, setSeverity] = useState(alarms ? params.get('level') || '' : '')
  const [events, setEvents] = useState(!alarms && params.get('events') === '1')
  const [category, chooseCategory] = useState(params.get('category') || '')
  const at = Number(params.get('at'))
  const [range, period] = useState(
    at
      ? 'around'
      : params.has('from') || params.has('to')
        ? 'date'
        : params.get('hours') === 'all'
          ? ''
          : (params.get('hours') ?? '24'),
  )
  const [from, start] = useState(localDate(params.get('from')))
  const [to, end] = useState(localDate(params.get('to')))
  const [q, set] = useState(params.get('q') || '')
  const [paused, pause] = useState(false)
  const term = useDebounce(q)
  const [stack, save] = useState<{ id: number; last?: number }[]>([])
  const [picking, pick] = useState(false)
  const [checklist, check] = useState<number[]>([])
  const [confirm, ask] = useState(false)
  const [busy, wait] = useState(false)
  const [bulkError, fail] = useState('')
  const [done, report] = useState('')
  const [selected, show] = useState<Log | Alarm>()
  const [anchor, freeze] = useState(data.end)
  const { data: sources, error: sourceErr } = useQuery<Source[]>(
    /^[1-9]\d*$/.test(agent) ? 'agents/' + agent + '/sources' : '',
  )
  const filter = new URLSearchParams({
    agent,
    source,
    q: term,
    [alarms ? 'state' : 'level']: level,
  })
  if (events) filter.set('events', '1')
  const shared = new URLSearchParams(filter)
  for (const key of ['agent', 'source', 'q', 'level']) if (!shared.get(key)) shared.delete(key)
  const destination = new URLSearchParams(shared)
  if (q) destination.set('q', q)
  else destination.delete('q')
  const switchView = (live ? '#logs' : '#live') + (destination.size ? '?' + destination : '')
  if (alarms && category) filter.set('category', category)
  if (alarms && severity) filter.set('level', severity)
  const isCustom = !live && !alarms && range === 'date'
  const leftDate = from ? new Date(from).getTime() : 0
  const rightDate = to ? new Date(to).getTime() : 0
  const invalid = isCustom && !!from && !!to && leftDate >= rightDate
  const urlParams = new URLSearchParams(filter)
  for (const [k, v] of [...urlParams]) if (!v || (k === 'state' && v === 'open')) urlParams.delete(k)
  if (!alarms && !live) {
    if (range === 'around') urlParams.set('at', String(at))
    else if (isCustom) {
      urlParams.set('hours', 'date')
      if (leftDate) urlParams.set('from', String(leftDate))
      if (rightDate) urlParams.set('to', String(rightDate))
    } else if (range !== '24') urlParams.set('hours', range || 'all')
  }
  const route = alarms ? '#alarms' : live ? '#live' : '#logs'
  const address = route + (urlParams.size ? '?' + urlParams : '')
  useEffect(() => {
    if (location.hash.split('?')[0] === route && location.hash !== address)
      history.replaceState(history.state, '', address)
  }, [route, address])
  if (!alarms && !live) {
    const left =
      range === 'around'
        ? at - 300000
        : isCustom
          ? leftDate
          : Number(range)
            ? (stack.length ? anchor : data.end) - Number(range) * 3600000
            : 0
    const right = range === 'around' ? at + 300001 : isCustom ? rightDate : 0
    if (left) filter.set('from', String(left))
    if (right) filter.set('to', String(right))
  }
  const cursor = stack.at(-1)
  if (cursor) {
    filter.set('before', String(cursor.id))
    if (cursor.last) filter.set('beforeLast', String(cursor.last))
  }
  const path = live || invalid ? '' : (alarms ? 'alarms?' : 'logs?') + filter
  const results = useQuery<Page<Log | Alarm>>(path, !stack.length, path && !cursor ? address : path)
  const rows = results.data?.rows
  const eligible =
    rows
      ?.filter((row) => 'last' in row && !row.resolved && row.category === 'log')
      .map((row) => row.id) ?? []
  const reset = () => {
    save([])
    check([])
    report('')
    fail('')
    pick(false)
  }
  async function resolveSelected() {
    if (busy) return
    wait(true)
    fail('')
    try {
      const result = await api<{ resolved: number }>('alarms/resolve', 'POST', { ids: checklist })
      reset()
      ask(false)
      report(num(result.resolved) + ' alarm çözüldü.')
      reload()
    } catch (e) {
      fail(message(e))
      reload()
    } finally {
      wait(false)
    }
  }
  return (
    <>
      {!alarms && (
        <div className="spread title-row">
          <h1>{title}</h1>
          {data.user.role === 'admin' && !live && (
            <a className="link protection-link" href="#protection">
              <ShieldCheck /> Veri koruma
            </a>
          )}
          <a className="link log-view-switch" href={switchView}>
            {live ? <ScrollText /> : <SquareTerminal />}
            {live ? 'Arşivde aç' : 'Canlı izle'}
          </a>
        </div>
      )}
      <section className={'panel history' + (live ? ' live-panel' : '')}>
        <div className="tools">
          <SearchBox
            hint={alarms ? 'Alarm metninde ara' : 'Log mesajında ara'}
            value={q}
            set={(s) => {
              set(s)
              reset()
            }}
          />
          <Filter
            name="Ajan"
            value={agent}
            onChange={(s) => {
              selectAgent(s)
              setEvents(false)
              selectSource('')
              reset()
            }}
          >
            <option value="">Tüm ajanlar</option>
            {data.agents.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </Filter>
          {agent && (!alarms || !agentCategory(category)) && (
            <Filter
              name="Kaynak"
              value={source}
              onChange={(s) => {
                selectSource(s)
                setEvents(false)
                reset()
              }}
            >
              <option value="">Tüm kaynaklar</option>
              {sources?.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                  {!s.present && ' (envanterde yok)'}
                </option>
              ))}
            </Filter>
          )}
          {!alarms &&
            (events || data.agents.some((a) => a.cluster && (!agent || a.id === Number(agent)))) && (
              <Filter
                name="Kayıt türü"
                value={events ? '1' : ''}
                onChange={(s) => {
                  setEvents(s === '1')
                  reset()
                }}
              >
                <option value="">Loglar ve olaylar</option>
                <option value="1">Kubernetes olayları</option>
              </Filter>
            )}
          {alarms && (
            <Filter
              name="Alarm türü"
              value={category}
              onChange={(s) => {
                chooseCategory(s)
                if (agentCategory(s)) selectSource('')
                reset()
              }}
            >
              <option value="">Tüm türler</option>
              <option value="health">Sistem sağlığı</option>
              {Object.entries(healthKinds).map(([key, label]) => (
                <option value={key} key={key}>
                  {label}
                </option>
              ))}
              <option value="log">Log alarmları</option>
            </Filter>
          )}
          {alarms && (
            <Filter
              name="Alarm seviyesi"
              value={severity}
              onChange={(s) => {
                setSeverity(s)
                reset()
              }}
            >
              <option value="">Tüm seviyeler</option>
              <option value="critical">Kritik</option>
              <option value="error">Hata</option>
              <option value="custom">Özel</option>
            </Filter>
          )}
          {alarms ? (
            <Filter
              name="Alarm durumu"
              value={level}
              onChange={(s) => {
                choose(s)
                reset()
              }}
            >
              <option value="open">Açık alarmlar</option>
              <option value="closed">Kapananlar</option>
              <option value="all">Tüm alarmlar</option>
            </Filter>
          ) : (
            <>
              <Filter
                name="Log seviyesi"
                value={level}
                onChange={(s) => {
                  choose(s)
                  reset()
                }}
              >
                <option value="">Tüm seviyeler</option>
                <option value="critical">Kritik</option>
                <option value="error">Hata</option>
                <option value="warning">Uyarı</option>
                <option value="info">Bilgi</option>
              </Filter>
              {!live && (
                <Filter
                  name="Dönem"
                  value={range}
                  onChange={(s) => {
                    period(s)
                    reset()
                  }}
                >
                  <option value="">Tüm zamanlar</option>
                  {!!at && <option value="around">Seçilen zamanın 5 dk öncesi ve sonrası</option>}
                  <option value="1">Son 1 saat</option>
                  <option value="6">Son 6 saat</option>
                  <option value="24">Son 24 saat</option>
                  <option value="168">Son 7 gün</option>
                  <option value="date">Tarih seç</option>
                </Filter>
              )}
              {isCustom && (
                <div className="dates">
                  <label>
                    Başlangıç
                    <input
                      type="datetime-local"
                      value={from}
                      onChange={(e) => {
                        start(e.target.value)
                        reset()
                      }}
                    />
                  </label>
                  <label>
                    Bitiş
                    <input
                      type="datetime-local"
                      value={to}
                      onChange={(e) => {
                        end(e.target.value)
                        reset()
                      }}
                    />
                  </label>
                </div>
              )}
            </>
          )}
        </div>
        {alarms &&
          data.user.role !== 'viewer' &&
          level !== 'closed' &&
          (eligible.length > 0 || picking) && (
            <div className="bulk-actions inline wrap">
              <button
                className="link"
                aria-pressed={picking}
                onClick={() => {
                  pick(!picking)
                  check([])
                  report('')
                }}
              >
                {picking ? 'Seçimi iptal et' : 'Alarm seç'}
              </button>
              {picking && (
                <>
                  <button className="link" onClick={() => check(eligible)}>
                    Sayfadaki açık log alarmlarını seç
                  </button>
                  <button
                    className="primary"
                    disabled={!checklist.length}
                    onClick={() => {
                      fail('')
                      ask(true)
                    }}
                  >
                    Seçilenleri çöz ({checklist.length})
                  </button>
                </>
              )}
            </div>
          )}
        {done && (
          <p className="notice" role="status">
            {done}
          </p>
        )}
        {confirm && (
          <Modal
            title="Seçilen alarmları çöz"
            close={() => {
              if (!busy) ask(false)
            }}
          >
            <p>
              {checklist.length} açık log alarmı çözüldü olarak işaretlenecek. Geçmiş kayıtlar korunur.
            </p>
            <ErrorNote text={bulkError} />
            <div className="inline wrap">
              <button className="secondary" disabled={busy} onClick={() => ask(false)}>
                Vazgeç
              </button>
              <button className="primary" disabled={busy} onClick={resolveSelected}>
                Çözümü onayla
              </button>
            </div>
          </Modal>
        )}
        <ErrorNote
          text={invalid ? 'Başlangıç zamanı bitişten önce olmalı.' : results.error || sourceErr}
          retry={invalid ? undefined : reload}
        />
        {live ? (
          <LiveFeed
            key={shared.toString()}
            query={shared.toString()}
            paused={paused || live.paused || !!selected}
            pause={() => pause(true)}
            resume={() => {
              pause(false)
              if (live.paused) live.toggle()
            }}
            select={show}
            agent={data.agents.find((a) => a.id === Number(agent))}
            source={sources?.find((s) => s.id === Number(source))}
          />
        ) : rows?.length ? (
          <>
            <div className={'history-row labels ' + (alarms ? 'alarm-grid' : '')} aria-hidden="true">
              <span>{alarms ? 'Son tespit' : 'Kayıt zamanı'}</span>
              <span>Seviye</span>
              <span>Ajan / Kaynak</span>
              <span>Mesaj</span>
              {alarms && <span>Durum</span>}
            </div>
            {rows.map((row) => {
              const alarm = 'last' in row
              const health = alarm && row.category !== 'log'
              const timestamp = alarm ? row.last : row.time
              const choice = picking && eligible.includes(row.id)
              return (
                <div key={row.id} className={picking ? 'history-choice' : ''}>
                  {choice && (
                    <label>
                      <input
                        type="checkbox"
                        aria-label={'Alarm ' + row.id + ' seç · ' + row.message.slice(0, 64)}
                        checked={checklist.includes(row.id)}
                        onChange={(e) =>
                          check(
                            e.target.checked
                              ? [...checklist, row.id]
                              : checklist.filter((id) => id !== row.id),
                          )
                        }
                      />
                    </label>
                  )}
                  <button
                    className={'history-row data-row ' + (alarms ? 'alarm-grid' : '')}
                    onClick={() => show(row)}
                  >
                    <span title={when(timestamp)} className="time">
                      {clock(timestamp, true)}
                      <small>{new Date(timestamp).toLocaleDateString('tr-TR')}</small>
                    </span>
                    <Level value={row.level} />
                    <span className="cut">
                      <b>{row.agent}</b>
                      <small>{alarmSource(row)}</small>
                    </span>
                    {health ? (
                      <span className="health-message">
                        <HeartPulse size={17} aria-hidden="true" />
                        <span>
                          <span className="sr-only">Sağlık alarmı · </span>
                          {highlight(row.message, term)}
                        </span>
                      </span>
                    ) : (
                      <span className="log-text">
                        {!alarm && <KubeOrigin row={row} />}
                        {highlight(row.message, term)}
                      </span>
                    )}
                    {alarm && (
                      <span className="repeats">
                        {!!row.pauseUntil && (
                          <small className="window-label" title={when(row.pauseUntil)}>
                            Bakımda
                          </small>
                        )}
                        {health ? (
                          <>
                            <span className={row.resolution === 'recovered' ? 'accent' : ''}>
                              {row.resolution === 'monitoring_stopped' ? 'Kapandı' : healthState(row)}
                            </span>
                            <small>{duration((row.resolved ?? data.end) - row.first)}</small>
                          </>
                        ) : (
                          <>
                            {row.resolved ? 'Çözüldü' : 'Açık'}
                            <small>{num(row.count)}×</small>
                          </>
                        )}
                      </span>
                    )}
                    <ChevronRight size={15} />
                  </button>
                </div>
              )
            })}
          </>
        ) : (
          !invalid &&
          !results.error && (
            <div className="empty">
              {!rows
                ? 'Kayıtlar yükleniyor…'
                : alarms
                  ? 'Bu filtrelerde alarm yok.'
                  : 'Bu filtrelerde log kaydı yok.'}
            </div>
          )
        )}
        {(!!stack.length || results.data?.more) && (
          <div className="pager spread">
            <button
              className="link"
              disabled={!stack.length}
              onClick={() => {
                check([])
                pick(false)
                save(stack.slice(0, -1))
                window.scrollTo(0, 0)
              }}
            >
              <ChevronLeft />
              Önceki
            </button>
            <span>Sayfa {stack.length + 1}</span>
            <button
              className="link"
              disabled={!results.data?.more}
              onClick={() => {
                if (rows?.length) {
                  if (!stack.length) freeze(data.end)
                  const tail = rows[rows.length - 1]
                  check([])
                  pick(false)
                  save([...stack, { id: tail.id, last: 'last' in tail ? tail.last : undefined }])
                  window.scrollTo(0, 0)
                }
              }}
            >
              Sonraki
              <ChevronRight />
            </button>
          </div>
        )}
      </section>
      {selected &&
        ('last' in selected ? (
          <AlarmDetail alarm={selected} asOf={data.end} close={() => show(undefined)} />
        ) : (
          <LogDetail log={selected} close={() => show(undefined)} />
        ))}
    </>
  )
}
