import {
  createContext,
  useContext,
  useLayoutEffect,
  useId,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import {
  Check,
  ChevronDown,
  Copy,
  Search,
  X,
  CircleAlert,
  TriangleAlert,
  SquareTerminal,
} from 'lucide-react'
import { api, Clock, message, when, type Agent } from './api'

export function Modal({
  title,
  children,
  close,
}: {
  title: string
  children: ReactNode
  close: () => void
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  useLayoutEffect(() => {
    const d = ref.current!
    const origin = document.activeElement
    d.showModal()
    return () => {
      d.close()
      if (origin instanceof HTMLElement && origin.isConnected) origin.focus({ preventScroll: true })
    }
  }, [])
  return (
    <dialog
      ref={ref}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault()
        close()
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) close()
      }}
    >
      <div className="dialog-body">
        <div className="spread">
          <h2 id={id}>{title}</h2>
          <button className="icon" onClick={close} aria-label="Kapat">
            <X />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  )
}

export const VisibleError = createContext<string | undefined>(undefined)
export function ErrorNote({ text, retry }: { text?: string; retry?: () => void }) {
  const visible = useContext(VisibleError)
  if (!text || text === visible) return null
  return (
    <p role="alert" className="error-note">
      <CircleAlert size={16} />
      {text}
      {retry && (
        <button className="link" onClick={retry}>
          Yeniden dene
        </button>
      )}
    </p>
  )
}
export function Status({ agent }: { agent: Agent }) {
  if (agent.removedAt)
    return (
      <span className="status" title={when(agent.removedAt)}>
        Kaldırıldı
      </span>
    )
  return (
    <span
      title={agent.lastSeen ? when(agent.lastSeen) : 'İlk bağlantı bekleniyor'}
      className={'status ' + (agent.online ? 'online' : agent.lastSeen ? '' : 'waiting')}
    >
      <i />
      {agent.online ? 'Çevrimiçi' : agent.lastSeen ? 'Çevrimdışı' : 'Bekliyor'}
    </span>
  )
}
export function Level({ value }: { value: string }) {
  const names: Record<string, string> = {
    critical: 'Kritik',
    error: 'Hata',
    warning: 'Uyarı',
    info: 'Bilgi',
    custom: 'Kural',
  }
  return <span className={'level ' + value}>{names[value] ?? value}</span>
}
export function FaultIcon({ level }: { level: string }) {
  return level === 'critical' ? (
    <TriangleAlert size={18} className="danger" />
  ) : (
    <CircleAlert size={18} className={level === 'custom' ? 'accent' : 'warning-text'} />
  )
}
export function Filter({
  name,
  value,
  onChange,
  children,
}: {
  name: string
  value: string | number
  onChange: (s: string) => void
  children: ReactNode
}) {
  return (
    <label className="select">
      <select aria-label={name} value={value} onChange={(e) => onChange(e.target.value)}>
        {children}
      </select>
      <ChevronDown size={14} />
    </label>
  )
}
export function SearchBox({
  value,
  set,
  hint,
}: {
  value: string
  set: (s: string) => void
  hint: string
}) {
  return (
    <label className="search">
      <Search size={16} />
      <input
        type="search"
        placeholder={hint}
        aria-label={hint}
        value={value}
        onChange={(e) => set(e.target.value)}
      />
    </label>
  )
}
export function CopyButton({ text }: { text: string }) {
  const [status, setStatus] = useState('')
  return (
    <button
      className="secondary"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text)
          setStatus('Kopyalandı')
        } catch {
          setStatus('Elle seçip kopyalayın')
        }
      }}
    >
      {status === 'Kopyalandı' ? <Check /> : <Copy />}
      {status || 'Kopyala'}
    </button>
  )
}

export function Enrollment({ agent, close, demo }: { agent?: Agent; close: () => void; demo: boolean }) {
  const { reload } = useContext(Clock)
  const [name, setName] = useState('')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function save() {
    setBusy(true)
    try {
      const { token } = await api<{ token: string }>(
        agent ? 'agents/' + agent.id + '/rotate' : 'agents',
        'POST',
        agent ? {} : { name },
      )
      setToken(token)
      reload()
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title={token ? 'Ajan anahtarı' : agent ? 'Anahtarı yenile' : 'Linux ajanı ekle'}
      close={close}
    >
      {demo && (
        <p className="notice">
          Demo verileri geçicidir. Gerçek kurulum için sunucuyu normal modda açın.
        </p>
      )}
      {token ? (
        <>
          <p>
            <b>{agent?.name || name}</b> için bu anahtar yalnızca bir kez gösterilir. Kurulum betiği
            istediğinde yapıştırın.
          </p>
          <pre className="secret">{token}</pre>
          <CopyButton text={token} />
          <p className="with-icon">
            <SquareTerminal /> Linux paketinin içinde çalıştırın
          </p>
          <pre>sudo ./install-agent.sh</pre>
          <p>
            Merkez adresi olarak{' '}
            {location.protocol === 'https:' ? (
              <code>{location.origin}</code>
            ) : (
              'uzak makinelerde sunucunun HTTPS adresini'
            )}{' '}
            kullanın. Ajan ilk bağlantıda listede çevrimiçi görünür.
          </p>
          <div className="end">
            <button className="primary" onClick={close}>
              Tamam
            </button>
          </div>
        </>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void save()
          }}
        >
          {agent ? (
            <p>
              <b>{agent.name}</b> için eski anahtar geçersiz olur. Yeni anahtarı makineye tanımlayana
              kadar aktarım durur. Geçmiş kayıtlar korunur. Otomatik yenileme için Ajanı yönet → SSH ile
              anahtarı yenile seçeneğini kullanın.
            </p>
          ) : (
            <>
              <p>
                Makineye bir ad verin. Kurulumda kullanacağınız benzersiz anahtar bir kez gösterilecek.
              </p>
              <label className="field">
                Ajan adı
                <input
                  required
                  maxLength={64}
                  placeholder="ör. api-prod-01"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
            </>
          )}
          <ErrorNote text={error} />
          <div className="end">
            <button type="button" className="secondary" onClick={close}>
              Vazgeç
            </button>
            <button className="primary" disabled={busy || (!agent && !name.trim())}>
              {agent ? 'Anahtarı yenile' : 'Anahtar oluştur'}
            </button>
          </div>
        </form>
      )}
    </Modal>
  )
}
