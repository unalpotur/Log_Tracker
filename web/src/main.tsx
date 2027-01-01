import { useCallback, useContext, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  PanelsTopLeft,
  Server,
  ScrollText,
  SquareTerminal,
  Bell,
  LogOut,
  Pause,
  Play,
  RefreshCw,
  Plus,
  CircleHelp,
  ArrowLeft,
  KeyRound,
  Wrench,
  ListFilter,
  Send,
  Cpu,
  UsersRound,
  CircleUserRound,
  History as HistoryIcon,
} from 'lucide-react'
import '@fontsource-variable/public-sans'
import './styles.css'
import './data.css'
import {
  api,
  Clock,
  clock,
  message,
  useQuery,
  RoleContext,
  roles,
  sessionChanged,
  type Overview,
} from './api'
import { Enrollment, ErrorNote, Modal, Status, VisibleError } from './ui'
import { AgentList, Dashboard, Sources } from './machines'
import { Install } from './Install'
import { Maintenance } from './Maintenance'
import { History } from './history'
import { Notifications } from './notifications'
import { backupLabels, Protection } from './Protection'
import { Access, Account } from './Access'
import { Audit } from './Audit'
import { AnalysisSettings } from './AnalysisSettings'

const links = [
  { url: 'overview', title: 'Genel bakış', short: 'Özet', icon: PanelsTopLeft },
  { url: 'agents', title: 'Ajanlar', short: 'Ajanlar', icon: Server },
  { url: 'logs', title: 'Log arşivi', short: 'Loglar', icon: ScrollText },
  { url: 'live', title: 'Canlı loglar', short: 'Canlı', icon: SquareTerminal },
  { url: 'alarms', title: 'Alarmlar', short: 'Alarmlar', icon: Bell },
  { url: 'notifications', title: 'Bildirimler', short: 'Bildirim', icon: Send },
]

function Login({ onSuccess }: { onSuccess: () => void }) {
  const [username, setUsername] = useState('admin')
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit() {
    setBusy(true)
    try {
      await api('login', 'POST', { username, password, code })
      sessionChanged()
      onSuccess()
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <main className="login">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <div className="brand">
          <img src="/mark.svg" width="32" alt="" /> Logscope
        </div>
        <h1>Oturum açın</h1>
        <label className="field">
          Kullanıcı adı
          <input
            required
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            value={username}
            onFocus={(e) => e.currentTarget.select()}
            onChange={(e) => setUsername(e.target.value)}
          />
        </label>
        <label className="field">
          Parola
          <input
            required
            autoComplete="current-password"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <label className="field">
          Doğrulama kodu (açıksa)
          <input
            autoComplete="one-time-code"
            type="text"
            spellCheck={false}
            autoCapitalize="none"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="Uygulama veya kurtarma kodu"
          />
        </label>
        <ErrorNote text={error} />
        <button className="primary" disabled={busy}>
          Giriş yap
        </button>
      </form>
    </main>
  )
}

function Workspace({ paused, toggle, stale }: { paused: boolean; toggle: () => void; stale: boolean }) {
  const [route, routeTo] = useState(location.hash.slice(1))
  const [navigation, navigate] = useState(0)
  const [hours, setHours] = useState('24')
  const [dialog, open] = useState<'add' | 'manage' | 'key' | 'help' | 'account' | ''>(
    location.hash === '#install' ? 'add' : '',
  )
  const { reload } = useContext(Clock)
  const { data, error } = useQuery<Overview>('overview?hours=' + hours)
  const [path, query] = route.split('?')
  const [screen, id] = path.split('/')
  const admin = data?.user.role === 'admin'
  const restricted =
    (!admin &&
      ['notifications', 'protection', 'analysis', 'install', 'access', 'audit'].includes(screen)) ||
    (data?.demo && ['access', 'audit'].includes(screen))
  const real = data && !data.demo
  useEffect(() => {
    if (!real || !paused) return
    let pending: AbortController | undefined
    const check = () => {
      if (document.hidden || pending) return
      pending = new AbortController()
      const deadline = window.setTimeout(() => pending?.abort(), 45000)
      void api('session', 'GET', undefined, pending.signal)
        .catch(() => {})
        .finally(() => {
          clearTimeout(deadline)
          pending = undefined
        })
    }
    const timer = setInterval(check, 5000)
    document.addEventListener('visibilitychange', check)
    return () => {
      clearInterval(timer)
      pending?.abort()
      document.removeEventListener('visibilitychange', check)
    }
  }, [real, paused])
  const agent = screen === 'agents' && id ? data?.agents.find((a) => a.id === Number(id)) : undefined
  const logView = screen === 'live' || screen === 'logs'
  const current = restricted
    ? { url: 'denied', title: 'Erişim kısıtlı' }
    : screen === 'audit'
      ? { url: 'audit', title: 'Denetim günlüğü' }
      : screen === 'access'
        ? { url: 'access', title: 'Erişim yönetimi' }
        : screen === 'analysis'
          ? { url: 'analysis', title: 'Analiz ayarları' }
          : screen === 'protection'
            ? { url: 'protection', title: 'Veri koruma' }
            : links.find((l) => l.url === screen) || links[0]
  useEffect(() => {
    const change = () => {
      routeTo(location.hash.slice(1))
      // replaceState can leave the initial route string unchanged on Back.
      navigate((n) => n + 1)
      open(location.hash === '#install' ? 'add' : '')
      window.scrollTo(0, 0)
      document.querySelector<HTMLElement>('#main')?.focus({ preventScroll: true })
    }
    window.addEventListener('hashchange', change)
    return () => window.removeEventListener('hashchange', change)
  }, [])
  useEffect(() => {
    document.title = (agent?.name || current.title) + ' · Logscope'
  }, [agent?.name, current.title])
  function closeInstall() {
    if (location.hash === '#install') {
      history.replaceState(null, '', '#overview')
      routeTo('overview')
    }
    open('')
  }
  const [logoutError, setLogoutError] = useState('')
  async function logout() {
    try {
      await api('logout', 'POST', {})
      sessionChanged()
      window.dispatchEvent(new Event('signedout'))
    } catch (e) {
      setLogoutError(message(e))
    }
  }
  return (
    <>
      <a
        href="#main"
        className="skip"
        onClick={(e) => {
          e.preventDefault()
          document.getElementById('main')?.focus()
        }}
      >
        İçeriğe geç
      </a>
      <header className="top">
        <a className="brand" href="#overview">
          <img src="/mark.svg" width={31} alt="" />
          Logscope
        </a>
        {!real && <span className="scope">Merkezi izleme</span>}
        {data?.demo && <span className="demo">Demo</span>}
        <div className="actions">
          <span className="stamp">
            {paused
              ? 'Güncelleme duraklatıldı'
              : data
                ? (screen === 'live' ? 'Envanter ' : 'Son güncelleme ') + clock(data.end, true)
                : 'Bağlanıyor'}
          </span>
          {screen !== 'live' && (
            <button
              className="icon"
              aria-label={paused ? 'Otomatik güncellemeyi başlat' : 'Otomatik güncellemeyi duraklat'}
              title={paused ? 'Güncellemeyi başlat' : 'Güncellemeyi duraklat'}
              onClick={toggle}
            >
              {paused ? <Play /> : <Pause />}
            </button>
          )}
          <button className="icon" aria-label="Yenile" title="Yenile" onClick={reload}>
            <RefreshCw />
          </button>
          {real ? (
            <button
              className="icon account-switch"
              title={data.user.username + ' · ' + roles[data.user.role]}
              aria-label={data.user.username + ' · ' + roles[data.user.role] + ' · Hesabım'}
              onClick={() => open('account')}
            >
              <CircleUserRound />
              <span>
                {data.user.username} · {roles[data.user.role]}
              </span>
            </button>
          ) : (
            <button className="icon mobile-help" aria-label="Yardım" onClick={() => open('help')}>
              <CircleHelp />
            </button>
          )}
          {data && !data.demo && (
            <button className="icon" title="Çıkış yap" aria-label="Çıkış yap" onClick={logout}>
              <LogOut />
            </button>
          )}
        </div>
      </header>
      {stale && !error && (
        <div className="stale-note" role="status">
          Son 30 saniyede güncelleme alınamadı. Veriler güncel olmayabilir.
        </div>
      )}
      <nav className="rail" aria-label="Ana menü">
        {links
          .filter((l) => admin || l.url !== 'notifications')
          .map(({ url, title, short, icon: Icon }) => (
            <a
              key={url}
              title={title}
              href={'#' + url}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
                if (url === screen && (logView || screen === 'alarms')) {
                  e.preventDefault()
                  window.scrollTo(0, 0)
                  document.getElementById('main')?.focus({ preventScroll: true })
                }
              }}
              aria-label={title.split(' ')[0] === short ? title : short + ' · ' + title}
              aria-current={
                url === current.url
                  ? 'page'
                  : (screen === 'protection' && url === 'logs') ||
                      (screen === 'analysis' && url === 'alarms')
                    ? 'location'
                    : undefined
              }
            >
              <Icon size={19} aria-hidden />
              {url === 'alarms' && !!data?.open && <i className="unread" />}
              <span>{short}</span>
            </a>
          ))}
        <button className="icon help" aria-label="Yardım" title="Yardım" onClick={() => open('help')}>
          <CircleHelp />
        </button>
      </nav>
      <main tabIndex={-1} id="main" className={screen === 'live' ? 'live-screen' : undefined}>
        <ErrorNote text={error || logoutError} retry={reload} />
        {data ? (
          <VisibleError.Provider value={error || logoutError}>
            <RoleContext.Provider key={data.user.id} value={data.user.role}>
              <span className="sr-only" aria-live="polite" aria-atomic="true">
                {data.open} açık alarm, {data.healthOpen} sağlık alarmı
              </span>
              {!logView && (
                <div className={'spread title-row' + (agent ? ' agent-title' : '')}>
                  <div className="inline title">
                    {current.url === 'audit' && (
                      <a href="#access" className="icon" aria-label="Erişim yönetimine dön">
                        <ArrowLeft />
                      </a>
                    )}
                    {screen === 'access' && (
                      <a href="#overview" className="icon" aria-label="Genel bakışa dön">
                        <ArrowLeft />
                      </a>
                    )}
                    {screen === 'analysis' && (
                      <a href="#alarms" className="icon" aria-label="Alarmlara dön">
                        <ArrowLeft />
                      </a>
                    )}
                    {screen === 'protection' && (
                      <a href="#logs" className="icon" aria-label="Log arşivine dön">
                        <ArrowLeft />
                      </a>
                    )}
                    {id && screen === 'agents' && (
                      <a href="#agents" className="icon" aria-label="Ajanlara dön">
                        <ArrowLeft />
                      </a>
                    )}
                    <h1>{agent?.name || current.title}</h1>
                    {agent && <Status agent={agent} />}
                  </div>
                  {admin &&
                    (agent ? (
                      <div className="inline">
                        {!agent.removedAt && (
                          <button
                            className="secondary"
                            onClick={() => open('key')}
                            aria-label="Anahtarı yenile"
                          >
                            <KeyRound />
                            <span className="wide-label">Anahtarı yenile</span>
                          </button>
                        )}
                        <button className="secondary" onClick={() => open('manage')}>
                          <Wrench />
                          {agent.removedAt ? 'İşlem geçmişi' : 'Ajanı yönet'}
                        </button>
                      </div>
                    ) : current.url === 'access' ? (
                      <a
                        className="secondary audit-link"
                        href="#audit"
                        title="Denetim günlüğü"
                        aria-label="Denetim günlüğü"
                      >
                        <HistoryIcon />
                        <span className="wide-label">Denetim günlüğü</span>
                      </a>
                    ) : ['overview', 'agents'].includes(current.url) ? (
                      <div className="inline admin-tools">
                        {real && (
                          <a
                            className="secondary"
                            href="#access"
                            aria-label="Erişim yönetimi"
                            title="Erişim yönetimi"
                          >
                            <UsersRound />
                            <span className="wide-label">Erişim yönetimi</span>
                          </a>
                        )}
                        <button className="primary" onClick={() => open('add')}>
                          <Plus />
                          Ajan kur
                        </button>
                      </div>
                    ) : screen === 'alarms' || screen === 'notifications' ? (
                      <div className="inline">
                        {screen === 'alarms' && (
                          <a
                            className="secondary"
                            href="#analysis"
                            aria-label="Analiz ayarları"
                            title="Analiz ayarları"
                          >
                            <Cpu /> <span className="wide-label">Analiz ayarları</span>
                          </a>
                        )}
                        {screen === 'alarms' && (
                          <a className="secondary" href="#notifications">
                            <Send /> Bildirimler
                          </a>
                        )}
                        <a className="secondary" href="#agents" aria-label="Kaynaklar">
                          <ListFilter />
                          <span className="wide-label">Kaynaklar</span>
                        </a>
                      </div>
                    ) : null)}
                </div>
              )}
              {['overview', 'alarms'].includes(current.url) && data.center && (
                <div role="status">
                  {data.center.diskLow && (
                    <p className="notice">
                      Merkez diskinde %10 veya daha az boş alan kaldı.{' '}
                      <a className="accent" href="#protection">
                        Disk durumunu incele
                      </a>
                    </p>
                  )}
                  {data.center.backup &&
                    !['running', 'inactive', 'verified'].includes(data.center.backup) && (
                      <p className="notice">
                        {backupLabels[data.center.backup]}.{' '}
                        <a className="accent" href="#protection">
                          Yedekleri incele
                        </a>
                      </p>
                    )}
                </div>
              )}
              {restricted && (
                <p className="notice">
                  Bu sayfa yalnızca yönetici oturumuna açık.{' '}
                  <a className="accent" href="#overview">
                    Genel bakışa dön
                  </a>
                </p>
              )}
              {current.url === 'access' && <Access overview={data} />}
              {current.url === 'audit' && <Audit />}
              {current.url === 'overview' && (
                <Dashboard data={data} hours={hours} setHours={setHours} add={() => open('add')} />
              )}
              {screen === 'agents' &&
                (!id ? (
                  <AgentList data={data} add={() => open('add')} />
                ) : agent ? (
                  <Sources
                    key={route}
                    initialKube={new URLSearchParams(query).get('tab') === 'kubernetes'}
                    agent={agent}
                    end={data.end}
                    manage={admin && !data.demo ? () => open('manage') : undefined}
                  />
                ) : (
                  <p>Ajan bulunamadı.</p>
                ))}
              {(logView || screen === 'alarms') && (
                <History
                  key={navigation}
                  data={data}
                  query={query}
                  title={current.title}
                  alarms={screen === 'alarms'}
                  live={screen === 'live' ? { paused, toggle } : undefined}
                />
              )}
              {admin && screen === 'notifications' && (
                <Notifications demo={data.demo} url={data.installURL} agents={data.agents} />
              )}
              {admin && screen === 'protection' && <Protection demo={data.demo} />}
              {admin && screen === 'analysis' && <AnalysisSettings />}
              {dialog === 'account' && real && (
                <Account user={data.user} close={() => open('')} help={() => open('help')} />
              )}
              {admin && dialog === 'add' && (
                <Install
                  demo={data.demo}
                  url={data.installURL}
                  agents={data.agents}
                  close={closeInstall}
                />
              )}
              {admin && dialog === 'manage' && agent && (
                <Maintenance
                  key={'maintenance-' + agent.id}
                  agent={agent}
                  demo={data.demo}
                  url={data.installURL}
                  close={() => open('')}
                />
              )}
              {admin && dialog === 'key' && agent && !agent.removedAt && (
                <Enrollment agent={agent} close={() => open('')} demo={data.demo} />
              )}
            </RoleContext.Provider>
          </VisibleError.Provider>
        ) : !error ? (
          <div className="loading" role="status">
            Veriler yükleniyor…
          </div>
        ) : null}
      </main>
      {dialog === 'help' && (
        <Modal title="Logscope kullanımı" close={() => open('')}>
          {admin ? (
            <>
              <h3>Linux ajanını bağlayın</h3>
              <p>
                HTTPS panelinde Ajan kur seçeneğini açın. IP adresini ve SSH kullanıcı adını girin.
                Parola veya özel anahtar seçin. Kurulumu onaylamadan önce SSH parmak izini doğrulayın.
                Elle kurulum için ajan anahtarı oluşturup makinede <code>sudo ./install-agent.sh</code>{' '}
                çalıştırabilirsiniz.
              </p>
              <h3>Kaynağı seçin</h3>
              <p>
                Ajan adına tıklayın. Servis, Docker veya Kubernetes kaynağının yanındaki Takip et
                düğmesiyle log aktarımını ve sağlık takibini başlatın. Takibi bırak düğmesi kaynağı
                çalışır durumda bırakır.
              </p>
            </>
          ) : (
            <>
              <h3>{data && roles[data.user.role]} erişimi</h3>
              <p>
                Yalnızca müşteri gruplarınıza atanmış ajanları görebilirsiniz.{' '}
                {data?.user.role === 'operator'
                  ? 'Kaynak takibini ve alarm kurallarını değiştirebilir, kayıtları analiz edebilir ve log alarmlarını çözebilirsiniz.'
                  : 'Ajanlar, ölçümler, loglar ve alarmlar salt okunur.'}
              </p>
            </>
          )}
          <h3>Canlı logları izleyin</h3>
          <p>
            Canlı loglar ekranında en yeni kayıtlar altta görünür. Yukarı kaydırın veya Duraklat ile
            görüntüyü sabitleyin. Devam et ile son kayıtlara dönün. Eski kayıtlar için Arşivde aç
            seçeneğini kullanın.
          </p>
          {admin && (
            <>
              <h3>Arşivi yönetin</h3>
              <p>
                Log arşivinden Veri koruma ekranını açın. Eski logları silmeden önce etkilenecek kayıt
                sayısını kontrol edin. Maskeleme yalnızca yeni loglara uygulanır.
              </p>
              <h3>Alarmı inceleyin</h3>
              <p>
                Kaynağın alarm kuralından hata eşiğini, tekrar ve otomatik kapanma sürelerini ayarlayın.
                Koşullar bölümünde metin, regex ve seviyeyi birleştirin. Hariç tutulan kayıtlar arşivde
                kalır. Kritik kayıtlar hemen alarm açar. Kuralı dene bölümünde örnek bir mesajla sonucu
                kontrol edin. Bildirimler ekranında bir kanal bağlayıp deneme gönderebilirsiniz.
              </p>
              <h3>Hatanın nedenini araştırın</h3>
              <p>
                Alarmı veya log satırını açıp Analiz et düğmesine basın. Olası nedeni ve önerilen
                adımları kayıtlardan doğrulayın. Panel, yerel modelin mi yoksa kuralların mı
                kullanıldığını gösterir. Öneriler otomatik uygulanmaz. Alarmlar ekranında Analiz ayarları
                bölümünden merkezde çalışacak modeli ve işlemciyi seçebilirsiniz.
              </p>
            </>
          )}
          <h3>Sistem sağlığını izleyin</h3>
          <p>
            Alarmlar ekranında Sistem sağlığı filtresini seçin. Ajandan 60 saniye haber alınmazsa veya
            takip edilen kaynak iki kontrolde çalışmıyorsa alarm açılır. Bağlantı ya da çalışma durumu
            doğrulanınca alarm kendiliğinden kapanır.
          </p>
          <p>
            Otomatik güncellemeyi duraklatmanız yalnızca bu ekranı etkiler. Arşiv ve alarm motoru
            çalışmaya devam eder.
          </p>
        </Modal>
      )}
    </>
  )
}

function App() {
  const [tick, increment] = useState(0)
  const [paused, setPaused] = useState(false)
  const [login, setLogin] = useState(false)
  const [manual, refresh] = useState(0)
  const [stale, countStale] = useState(0)
  const reload = () => refresh((n) => n + 1)
  // Unlike reload, a poll leaves requests that are still running alone.
  const poll = useCallback(() => increment((n) => n + 1), [])
  useEffect(() => {
    const signedOut = () => {
      document.title = 'Oturum açın · Logscope'
      setPaused(false)
      setLogin(true)
    }
    const update = () => {
      if (!document.hidden && !paused && !login) increment((n) => n + 1)
    }
    const handle = setInterval(update, 5000)
    document.addEventListener('visibilitychange', update)
    window.addEventListener('signedout', signedOut)
    return () => {
      clearInterval(handle)
      document.removeEventListener('visibilitychange', update)
      window.removeEventListener('signedout', signedOut)
    }
  }, [paused, login])
  return login ? (
    <Login
      onSuccess={() => {
        setLogin(false)
        reload()
      }}
    />
  ) : (
    <Clock.Provider value={{ tick, manual, reload, poll, countStale }}>
      <Workspace
        stale={stale > 0}
        paused={paused}
        toggle={() => {
          if (paused) reload()
          setPaused(!paused)
        }}
      />
    </Clock.Provider>
  )
}
window.addEventListener('pointerdown', () => document.documentElement.classList.add('pointer'))
window.addEventListener('keydown', () => document.documentElement.classList.remove('pointer'))
createRoot(document.getElementById('root')!).render(<App />)
