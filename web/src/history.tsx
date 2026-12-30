import { useContext, useState } from 'react'
import { ArrowRight, Check, ChevronLeft, ChevronRight } from 'lucide-react'
import {
  Clock,
  api,
  useQuery,
  when,
  clock,
  message,
  useDebounce,
  num,
  type Overview,
  type Alarm,
  type Log,
  type Source,
  type Page,
} from './api'
import { Modal, Level, Filter, SearchBox, ErrorNote, CopyButton } from './ui'

export function AlarmDetail({ alarm, close }: { alarm: Alarm; close: () => void }) {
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
      <div className="spread wrap">
        <a
          className="link"
          href={'#logs?agent=' + alarm.agentId + '&source=' + alarm.sourceId + '&at=' + alarm.last}
        >
          İlgili loglar <ArrowRight />
        </a>
        {!alarm.resolved && (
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
  return (
    <Modal title="Log ayrıntısı" close={close}>
      <div className="inline">
        <Level value={log.level} />
        <b>{when(log.time)}</b>
      </div>
      <a className="link" href={'#agents/' + log.agentId}>
        {log.agent} · {log.source} <ArrowRight />
      </a>
      <pre>{log.message}</pre>
      <CopyButton text={log.message} />
    </Modal>
  )
}
function sinceDate(date: string) {
  return date ? new Date(date + 'T00:00:00').getTime() : 0
}
function nextDay(date: string) {
  if (!date) return 0
  const d = new Date(sinceDate(date))
  return d.setDate(d.getDate() + 1)
}

export function History({ data, query, alarms }: { data: Overview; query: string; alarms: boolean }) {
  const { reload } = useContext(Clock)
  const params = new URLSearchParams(query)
  const [agent, selectAgent] = useState(params.get('agent') || '')
  const [source, selectSource] = useState(params.get('source') || '')
  const [level, choose] = useState(alarms ? (params.get('state') === 'all' ? 'all' : 'open') : '')
  const at = Number(params.get('at'))
  const [range, period] = useState(at ? 'around' : params.get('hours') || '')
  const [from, start] = useState('')
  const [to, end] = useState('')
  const [q, set] = useState('')
  const term = useDebounce(q)
  const [stack, save] = useState<number[]>([])
  const [selected, show] = useState<Log | Alarm>()
  const [anchor, freeze] = useState(data.end)
  const { data: sources, error: sourceErr } = useQuery<Source[]>(
    agent ? 'agents/' + agent + '/sources' : '',
  )
  const filter = new URLSearchParams({ agent, source, q: term, [alarms ? 'state' : 'level']: level })
  const isCustom = range === 'date'
  const invalid = isCustom && !!from && !!to && from > to
  if (!alarms) {
    const left =
      range === 'around'
        ? at - 300000
        : isCustom
          ? sinceDate(from)
          : Number(range)
            ? (stack.length ? anchor : data.end) - Number(range) * 3600000
            : 0
    const right = range === 'around' ? at + 300001 : isCustom ? nextDay(to) : 0
    if (left) filter.set('from', String(left))
    if (right) filter.set('to', String(right))
  }
  if (stack.length) filter.set('before', String(stack[stack.length - 1]))
  const results = useQuery<Page<Log | Alarm>>(
    invalid ? '' : (alarms ? 'alarms?' : 'logs?') + filter,
    !stack.length,
  )
  const rows = results.data?.rows
  const reset = () => save([])
  return (
    <>
      <section className="panel history">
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
          {agent && (
            <Filter
              name="Kaynak"
              value={source}
              onChange={(s) => {
                selectSource(s)
                reset()
              }}
            >
              <option value="">Tüm kaynaklar</option>
              {sources?.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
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
              <option value="closed">Çözülenler</option>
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
              <Filter
                name="Dönem"
                value={range}
                onChange={(s) => {
                  period(s)
                  reset()
                }}
              >
                <option value="">Tüm zamanlar</option>
                {!!at && <option value="around">Alarmın 5 dk öncesi ve sonrası</option>}
                <option value="1">Son 1 saat</option>
                <option value="6">Son 6 saat</option>
                <option value="24">Son 24 saat</option>
                <option value="168">Son 7 gün</option>
                <option value="date">Tarih seç</option>
              </Filter>
              {isCustom && (
                <div className="dates">
                  <label>
                    Başlangıç
                    <input
                      type="date"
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
                      type="date"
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
        <ErrorNote
          text={invalid ? 'Başlangıç tarihi bitişten sonra olamaz.' : results.error || sourceErr}
          retry={invalid ? undefined : reload}
        />
        {rows?.length ? (
          <>
            <div className={'history-row labels ' + (alarms ? 'alarm-grid' : '')} aria-hidden="true">
              <span>{alarms ? 'Son kayıt' : 'Kayıt zamanı'}</span>
              <span>Seviye</span>
              <span>Ajan / Kaynak</span>
              <span>Mesaj</span>
              {alarms && <span>Tekrar</span>}
            </div>
            {rows.map((row) => {
              const alarm = 'last' in row
              const timestamp = alarm ? row.last : row.time
              return (
                <button
                  key={row.id}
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
                    <small>{row.source}</small>
                  </span>
                  <span className="log-text">{row.message}</span>
                  {alarm && (
                    <span className="repeats">
                      {num(row.count)}×{row.resolved && <small>Çözüldü</small>}
                    </span>
                  )}
                  <ChevronRight size={15} />
                </button>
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
                  save([...stack, rows[rows.length - 1].id])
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
          <AlarmDetail alarm={selected} close={() => show(undefined)} />
        ) : (
          <LogDetail log={selected} close={() => show(undefined)} />
        ))}
    </>
  )
}
