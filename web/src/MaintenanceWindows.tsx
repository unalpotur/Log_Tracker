import { useContext, useEffect, useRef, useState, type FormEvent } from 'react'
import { BellOff, CalendarClock, CalendarPlus, ChevronRight } from 'lucide-react'
import { api, Clock, message, useQuery, when, type Agent, type Source } from './api'
import { ErrorNote, Modal } from './ui'
import './windows.css'

type WindowPlan = {
  id: number
  agentId: number
  agent: string
  sourceId: number
  source: string
  kind: string
  starts: number
  ends: number
  note: string
  createdBy: string
  stopped?: number
  stoppedBy?: string
}
type Schedule = { now: number; windows: WindowPlan[]; history: WindowPlan[] }
const endpoint = 'maintenance-windows'
const target = (v: WindowPlan) => (v.sourceId ? v.agent + ' / ' + v.source : v.agent + ' · Tüm ajan')
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
function localTime(at: number) {
  const d = new Date(at)
  return new Date(at - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

type FormProps = {
  agents: Agent[]
  now: number
  stop?: WindowPlan
  close: () => void
  saved: (notice: string) => void
}

function WindowForm({ agents, now, stop, close, saved }: FormProps) {
  const [agent, setAgent] = useState('')
  const [source, setSource] = useState('')
  const [later, setLater] = useState(false)
  const [time, setTime] = useState(() => localTime(now + 3600000))
  const [minutes, setMinutes] = useState('60')
  const [note, setNote] = useState('')
  const [error, report] = useState('')
  const [busy, wait] = useState(false)
  const alert = useRef<HTMLDivElement>(null)
  const { data: sources, error: loadError } = useQuery<Source[]>(
    agent ? 'agents/' + agent + '/sources' : '',
    false,
  )
  const tracked = sources?.filter((s) => s.tracked)
  const future = stop && stop.starts > now
  const action = stop
    ? future
      ? 'Planı iptal et'
      : 'Bakımı bitir'
    : later
      ? 'Planı kaydet'
      : 'Bakımı başlat'
  const starts = later ? new Date(time).getTime() : now
  const validTime = Number.isFinite(starts) && (!later || localTime(starts) === time)
  useEffect(() => {
    if (error) alert.current?.focus()
  }, [error])
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy) return
    report('')
    if (!stop && later && (!validTime || starts <= now)) {
      report('Geçerli bir ileri tarih ve saat seçin.')
      return
    }
    wait(true)
    try {
      if (stop) {
        await api(endpoint + '/' + stop.id, 'DELETE')
        saved(future ? 'Bakım planı iptal edildi.' : 'Bakım sona erdi.')
      } else {
        const result = await api<{ ends: number }>(endpoint, 'POST', {
          agentId: Number(agent),
          sourceId: Number(source),
          starts: later ? starts : 0,
          durationMinutes: Number(minutes),
          note: note.trim(),
        })
        saved(
          (later ? 'Bakım planlandı.' : 'Bakım başladı.') + ' Bitiş zamanı ' + when(result.ends) + '.',
        )
      }
    } catch (err) {
      report(message(err))
    } finally {
      wait(false)
    }
  }
  return (
    <Modal
      title={stop ? action : 'Bakım planla'}
      close={() => {
        if (!busy) close()
      }}
    >
      <form className="window-form" onSubmit={submit}>
        {error && (
          <div ref={alert} tabIndex={-1}>
            <ErrorNote text={error} />
          </div>
        )}
        {stop ? (
          <>
            <strong>{target(stop)}</strong>
            <p>
              {future
                ? 'Bu plan iptal edilirse bildirimler belirlenen saatte duraklatılmayacak.'
                : 'Bakımı şimdi bitirirseniz bekletilen bildirimler yeniden gönderime açılacak. Kaynakların sessize alma ayarları korunur.'}
            </p>
          </>
        ) : (
          <>
            <label className="field">
              Ajan
              <select
                className="notify-select"
                required
                value={agent}
                onChange={(e) => {
                  setAgent(e.target.value)
                  setSource('')
                }}
              >
                <option value="" disabled>
                  Ajan seçin
                </option>
                {agents.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                    {a.group ? ' · ' + a.group : ''}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              Kapsam
              <select
                className="notify-select"
                required
                disabled={!agent}
                value={source}
                onChange={(e) => setSource(e.target.value)}
              >
                <option value="" disabled>
                  {!agent
                    ? 'Önce ajan seçin'
                    : !sources && !loadError
                      ? 'Kaynaklar yükleniyor…'
                      : 'Bakım kapsamını seçin'}
                </option>
                <option value="0">Tüm ajan ve kaynakları</option>
                {tracked?.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ·{' '}
                    {s.kind === 'kubernetes'
                      ? 'Kubernetes'
                      : s.kind === 'file'
                        ? 'Dosya'
                        : s.kind === 'service'
                          ? 'systemd'
                          : 'Docker'}{' '}
                    #{s.id}
                  </option>
                ))}
              </select>
            </label>
            <ErrorNote text={loadError} />
            {sources && tracked?.length === 0 && (
              <p className="notify-hint">Bu ajanda takip edilen kaynak yok.</p>
            )}
            <div className="notify-pair">
              <label className="field">
                Başlangıç
                <select
                  className="notify-select"
                  value={later ? 'later' : 'now'}
                  onChange={(e) => setLater(e.target.value === 'later')}
                >
                  <option value="now">Hemen</option>
                  <option value="later">İleri tarih</option>
                </select>
              </label>
              <label className="field">
                Süre (dakika)
                <input
                  type="number"
                  min={1}
                  max={10080}
                  required
                  value={minutes}
                  onChange={(e) => setMinutes(e.target.value)}
                />
              </label>
            </div>
            {later && (
              <label className="field">
                Tarih ve saat · {timeZone}
                <input
                  type="datetime-local"
                  required
                  min={localTime(now)}
                  max={localTime(now + 365 * 86400000)}
                  value={time}
                  onChange={(e) => setTime(e.target.value)}
                />
              </label>
            )}
            <p className="notify-hint">
              {validTime && Number(minutes) >= 1 && Number(minutes) <= 10080
                ? 'Bitiş ' + when(starts + Number(minutes) * 60000)
                : '1 dakika ile 7 gün arasında bir süre seçin.'}
            </p>
            <label className="field">
              Bakım notu (isteğe bağlı)
              <input
                type="text"
                maxLength={120}
                autoComplete="off"
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder="Örn. Sürücü güncellemesi"
              />
            </label>
            <p className="notice">
              {source === '0'
                ? 'Ajan bağlantısı, GPU ve tüm kaynakların bildirimleri bekletilir. '
                : 'Seçilen hedefin bildirimleri bekletilir. '}
              Loglar ve alarmlar kaydedilir. Bakım sırasında açılıp kapanan alarmlar için mesaj
              gönderilmez.
            </p>
          </>
        )}
        <div className="spread">
          <button className="link" type="button" disabled={busy} onClick={close}>
            Vazgeç
          </button>
          <button className="primary" disabled={busy || (!stop && (!agent || !source))}>
            {busy ? 'Kaydediliyor…' : action}
          </button>
        </div>
      </form>
    </Modal>
  )
}

export function MaintenanceWindows({ agents }: { agents: Agent[] }) {
  const { reload } = useContext(Clock)
  const { data, error } = useQuery<Schedule>(endpoint)
  const [editing, edit] = useState<WindowPlan | 'new'>()
  const [notice, info] = useState('')
  const available = agents.filter((a) => !a.removedAt)
  function open(v: WindowPlan | 'new') {
    info('')
    edit(v)
  }
  function row(v: WindowPlan, history: boolean) {
    const future = v.starts > (data?.now ?? 0)
    const cancelled = !!v.stopped && v.stopped < v.starts
    const label = history
      ? cancelled
        ? 'İptal edildi'
        : v.stopped
          ? 'Erken bitti'
          : 'Tamamlandı'
      : future
        ? 'Planlandı'
        : 'Bakımda'
    const Icon = future || history ? CalendarClock : BellOff
    const action = future ? 'İptal et' : 'Bitir'
    return (
      <li key={v.id} className="window-row">
        <div>
          <bdi>{target(v)}</bdi>
          <small>
            {[
              v.kind === 'kubernetes'
                ? 'Kubernetes'
                : v.kind === 'docker'
                  ? 'Docker'
                  : v.kind === 'file'
                    ? 'Dosya'
                    : v.kind
                      ? 'systemd'
                      : '',
              v.note,
            ]
              .filter(Boolean)
              .join(' · ')}
          </small>
        </div>
        <div>
          {when(v.starts)}
          <small>Planlanan bitiş {when(v.ends)}</small>
        </div>
        <div>
          <span className={'with-icon ' + (history ? 'muted' : future ? 'accent' : 'warning-text')}>
            <Icon size={16} />
            {label}
          </span>
          <small>{v.createdBy} tarafından planlandı</small>
        </div>
        {history ? (
          <small>{v.stopped && v.stoppedBy + ' · ' + when(v.stopped)}</small>
        ) : (
          <button className="secondary" onClick={() => open(v)} aria-label={target(v) + ' · ' + action}>
            {action}
          </button>
        )}
      </li>
    )
  }
  return (
    <section className="panel window-list" aria-labelledby="windows-title">
      <div className="channel-head spread">
        <div>
          <h2 id="windows-title">Planlı bakım</h2>
          <p>Bir ajanın veya takip edilen kaynağın bildirimlerini geçici olarak bekletin.</p>
        </div>
        <button
          className="secondary"
          onClick={() => open('new')}
          disabled={!data || !!error || !available.length}
        >
          <CalendarPlus />
          Bakım planla
        </button>
      </div>
      <ErrorNote text={error} retry={reload} />
      <p role="status" className="window-feedback accent">
        {notice}
      </p>
      {!available.length && (
        <p className="window-feedback muted">Bakım planlamak için önce bir ajan ekleyin.</p>
      )}
      {!!data?.windows.length && <ul>{data.windows.map((v) => row(v, false))}</ul>}
      {!!data?.history.length && (
        <details>
          <summary>
            <ChevronRight size={16} />
            Bakım geçmişi ({data.history.length})
          </summary>
          <ul>{data.history.map((v) => row(v, true))}</ul>
        </details>
      )}
      {editing && data && (
        <WindowForm
          agents={available}
          now={data.now}
          stop={editing === 'new' ? undefined : editing}
          close={() => edit(undefined)}
          saved={(msg) => {
            edit(undefined)
            info(msg)
            reload()
          }}
        />
      )}
    </section>
  )
}
