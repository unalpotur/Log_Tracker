import { useContext, useRef, useState } from 'react'
import {
  Bell,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  CircleDashed,
  CircleHelp,
  CirclePause,
  CircleX,
  Cpu,
  ListFilter,
  LogIn,
  RotateCcw,
  Server,
  ShieldCheck,
  ShieldX,
  UsersRound,
} from 'lucide-react'
import {
  Clock,
  clock,
  nextDay,
  roles,
  sinceDate,
  useDebounce,
  useQuery,
  when,
  type Page,
  type Role,
} from './api'
import { ErrorNote, Filter, Modal, SearchBox } from './ui'
import './audit.css'

const categories = {
  session: ['Oturum', LogIn],
  access: ['Erişim', UsersRound],
  agent: ['Ajanlar', Server],
  monitoring: ['Takip ve alarm', ListFilter],
  notification: ['Bildirimler', Bell],
  protection: ['Veri koruma', ShieldCheck],
  analysis: ['Analiz', Cpu],
} as const

const actions: Record<string, string> = {
  'session.login': 'Oturum açma',
  'session.logout': 'Oturumu kapatma',
  'session.mfa': 'İki adımlı doğrulama',
  'session.password': 'Parola değiştirme',
  'access.denied': 'Yetkisiz erişim',
  'access.user_create': 'Kullanıcı oluşturma',
  'access.user_update': 'Kullanıcı düzenleme',
  'access.user_delete': 'Kullanıcı silme',
  'access.group_create': 'Grup oluşturma',
  'access.group_update': 'Grup düzenleme',
  'access.group_delete': 'Grup silme',
  'agent.create': 'Ajan kaydı',
  'agent.install': 'Ajan kurulumu',
  'agent.rotate': 'Anahtar yenileme',
  'agent.disk': 'Disk alarmı',
  'agent.maintenance': 'Ajan bakımı',
  'agent.update': 'Ajan güncelleme',
  'agent.repair': 'Ajan onarımı',
  'agent.remove': 'Ajan kaldırma',
  'agent.retire': 'Merkezden çıkarma',
  'agent.nvidia_on': 'GPU erişimini açma',
  'agent.nvidia_off': 'GPU erişimini kapatma',
  'agent.docker_on': 'Docker erişimini açma',
  'agent.kube_on': 'Kubernetes erişimini açma',
  'agent.kube_off': 'Kubernetes erişimini kapatma',
  'agent.docker_off': 'Docker erişimini kapatma',
  'monitoring.source': 'Kaynak ayarları',
  'monitoring.resolve': 'Alarm çözme',
  'notification.window_create': 'Bakım planlama',
  'notification.window_stop': 'Bakım planını sonlandırma',
  'notification.save': 'Kanal ayarları',
  'notification.routing': 'Bildirim yönlendirme',
  'notification.delete': 'Kanal silme',
  'notification.test': 'Denemeyi sıraya alma',
  'protection.history': 'Geçmiş saklama süreleri',
  'protection.purge': 'Ajan arşivi silme',
  'protection.cleanup': 'Arşiv temizliği',
  'protection.masking': 'Maskeleme ayarları',
  'protection.retention': 'Saklama ayarları',
  'analysis.settings': 'Yerel model ayarları',
}

const outcomes = {
  success: ['Başarılı', CircleCheck, 'accent'],
  rejected: ['Reddedildi', ShieldX, 'warning-text'],
  failed: ['Başarısız', CircleX, 'danger'],
  running: ['Sürüyor', CircleDashed, ''],
  pending: ['Doğrulanamadı', CircleHelp, 'warning-text'],
  interrupted: ['Yarıda kaldı', CirclePause, 'warning-text'],
} as const

type EventRow = {
  id: number
  at: number
  finished?: number
  actorId: number | null
  username: string
  role: Role | ''
  ip: string
  action: string
  outcome: keyof typeof outcomes
  target: string
  targetId?: number
  detail: string
  status?: number
}

function Result({ row }: { row: EventRow }) {
  const [name, Icon, color] = outcomes[row.outcome]
  return (
    <span className={'audit-result ' + color}>
      <Icon size={15} />
      {name}
    </span>
  )
}

function targetLabel(row: EventRow) {
  return [row.target, row.targetId && '#' + row.targetId].filter(Boolean).join(' · ') || '—'
}

const reasons: Record<number, string> = {
  400: 'Gönderilen bilgileri kontrol edin.',
  401: 'Kimlik doğrulanamadı.',
  403: 'İşleme izin verilmedi.',
  404: 'Hedef bulunamadı veya erişim kapsamı dışında.',
  409: 'İşlem mevcut durumla çakıştı.',
  415: 'İstek biçimi desteklenmiyor.',
  429: 'İstek sınırı aşıldı.',
  500: 'Merkez işlemi tamamlayamadı.',
  503: 'Gerekli hizmete ulaşılamadı.',
}

function AuditDetail({ row, close }: { row: EventRow; close: () => void }) {
  return (
    <Modal title={'İşlem ayrıntısı · #' + row.id} close={close}>
      <dl className="audit-detail">
        <div>
          <dt>İşlem</dt>
          <dd>{actions[row.action] || row.action}</dd>
        </div>
        <div>
          <dt>Sonuç</dt>
          <dd>
            <Result row={row} />
          </dd>
        </div>
        <div>
          <dt>Zaman</dt>
          <dd>{when(row.at)}</dd>
        </div>
        {!!row.finished && (
          <div>
            <dt>Bitiş</dt>
            <dd>{when(row.finished)}</dd>
          </div>
        )}
        <div>
          <dt>Kullanıcı</dt>
          <dd>
            {row.username || 'Doğrulanmadı'}
            {row.role && ' · ' + roles[row.role]}
            {!!row.actorId && ' · #' + row.actorId}
          </dd>
        </div>
        <div>
          <dt>Bağlantı IP’si</dt>
          <dd>
            <code>{row.ip || '—'}</code>
          </dd>
        </div>
        {!!(row.target || row.targetId) && (
          <div>
            <dt>Hedef</dt>
            <dd>{targetLabel(row)}</dd>
          </div>
        )}
      </dl>
      {row.detail && <p className="audit-note">{row.detail}</p>}
      {row.status && (
        <p>
          HTTP {row.status} · {reasons[row.status] || 'İşlem tamamlanamadı.'}
        </p>
      )}
      {row.outcome === 'interrupted' && (
        <p>Merkez yeniden başladı. Hedef makinedeki son durumu kontrol edin.</p>
      )}
      {row.outcome === 'pending' && (
        <p>Sonuç ajan tarafından doğrulanamadı. Hedef makinedeki servisi kontrol edin.</p>
      )}
    </Modal>
  )
}

export function Audit() {
  const { reload } = useContext(Clock)
  const [q, search] = useState('')
  const query = useDebounce(q.trim())
  const [category, setCategory] = useState('')
  const [outcome, setOutcome] = useState('')
  const [dates, showDates] = useState(false)
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [stack, setStack] = useState<number[]>([])
  const [selected, show] = useState<EventRow>()
  const list = useRef<HTMLElement>(null)
  const invalid = !!from && !!to && from > to
  const params = new URLSearchParams()
  if (query) params.set('q', query)
  if (category) params.set('category', category)
  if (outcome) params.set('outcome', outcome)
  if (from) params.set('from', String(sinceDate(from)))
  if (to) params.set('to', String(nextDay(to)))
  if (stack.length) params.set('before', String(stack.at(-1)))
  const { data, error } = useQuery<Page<EventRow>>(invalid ? '' : 'audit?' + params, !selected)
  const rows = data?.rows
  const filtered = !!(q || category || outcome || dates)
  function resetDates() {
    showDates(false)
    setFrom('')
    setTo('')
    setStack([])
  }
  function reset() {
    resetDates()
    search('')
    setCategory('')
    setOutcome('')
  }
  function goTo(next: number[]) {
    setStack(next)
    list.current?.focus({ preventScroll: true })
    window.scrollTo(0, 0)
  }
  return (
    <>
      <section className="panel audit" aria-label="Panel işlemleri" ref={list} tabIndex={-1}>
        <div className="audit-filters">
          <SearchBox
            value={q}
            set={(v) => {
              search(v)
              setStack([])
            }}
            hint="Kullanıcı, hedef veya IP ara"
          />
          <Filter
            name="İşlem türü"
            value={category}
            onChange={(v) => {
              setCategory(v)
              setStack([])
            }}
          >
            <option value="">Tüm işlemler</option>
            {Object.entries(categories).map(([key, [name]]) => (
              <option key={key} value={key}>
                {name}
              </option>
            ))}
          </Filter>
          <Filter
            name="Sonuç"
            value={outcome}
            onChange={(v) => {
              setOutcome(v)
              setStack([])
            }}
          >
            <option value="">Tüm sonuçlar</option>
            {Object.entries(outcomes).map(([key, [name]]) => (
              <option key={key} value={key}>
                {name}
              </option>
            ))}
          </Filter>
          <button
            className="secondary"
            aria-expanded={dates}
            onClick={() => (dates ? resetDates() : showDates(true))}
          >
            <CalendarDays />
            Tarih aralığı
          </button>
          <button className="link" onClick={reset} disabled={!filtered}>
            <RotateCcw size={15} />
            Sıfırla
          </button>
        </div>
        {dates && (
          <div className="dates audit-dates">
            <label>
              Başlangıç
              <input
                type="date"
                value={from}
                onChange={(e) => {
                  setFrom(e.target.value)
                  setStack([])
                }}
              />
            </label>
            <label>
              Bitiş
              <input
                type="date"
                value={to}
                onChange={(e) => {
                  setTo(e.target.value)
                  setStack([])
                }}
              />
            </label>
          </div>
        )}
        <ErrorNote
          text={invalid ? 'Başlangıç tarihi bitişten sonra olamaz.' : error}
          retry={error ? reload : undefined}
        />
        {!!rows?.length && (
          <div className="labels audit-row" aria-hidden="true">
            <span>Zaman</span>
            <span>Kullanıcı ve IP</span>
            <span>İşlem</span>
            <span>Hedef ve ayrıntı</span>
            <span>Sonuç</span>
          </div>
        )}
        {rows?.map((row) => {
          const [group, Icon] = categories[row.action.split('.')[0] as keyof typeof categories] || [
            'Diğer',
            ListFilter,
          ]
          return (
            <button
              key={row.id}
              className="data-row audit-row"
              aria-haspopup="dialog"
              onClick={() => show(row)}
            >
              <span className="audit-time">
                {clock(row.at, true)}
                <small>{new Date(row.at).toLocaleDateString('tr-TR', { dateStyle: 'medium' })}</small>
              </span>
              <span className="audit-user">
                <bdi>{row.username || 'Doğrulanmadı'}</bdi>
                <small>
                  <code>{row.ip || '—'}</code>
                </small>
              </span>
              <span className="audit-action">
                <Icon size={17} />
                <span>
                  {actions[row.action] || row.action}
                  <small>{group}</small>
                </span>
              </span>
              <span className="audit-target">
                <bdi>{targetLabel(row)}</bdi>
                {row.detail && <small>{row.detail}</small>}
              </span>
              <Result row={row} />
              <ChevronRight className="muted" size={16} />
            </button>
          )
        })}
        {!rows?.length && !error && !invalid && (
          <div className="empty" role="status">
            {!rows
              ? 'İşlemler yükleniyor…'
              : filtered
                ? 'Bu filtrelerle eşleşen işlem yok.'
                : 'Henüz kaydedilmiş işlem yok.'}
          </div>
        )}
        {(!!stack.length || data?.more) && (
          <div className="pager spread">
            <button className="link" disabled={!stack.length} onClick={() => goTo(stack.slice(0, -1))}>
              <ChevronLeft />
              Önceki
            </button>
            <span>Sayfa {stack.length + 1}</span>
            <button
              className="link"
              disabled={!data?.more}
              onClick={() => rows?.length && goTo([...stack, rows[rows.length - 1].id])}
            >
              Sonraki
              <ChevronRight />
            </button>
          </div>
        )}
      </section>
      {selected && <AuditDetail row={selected} close={() => show(undefined)} />}
    </>
  )
}
