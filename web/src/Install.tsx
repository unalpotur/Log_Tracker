import { useContext, useEffect, useRef, useState, type FormEvent } from 'react'
import {
  Check,
  Circle,
  CircleDot,
  Eye,
  EyeOff,
  Fingerprint,
  LockKeyhole,
  SquareTerminal,
} from 'lucide-react'
import { api, Clock, message, type Agent } from './api'
import { Enrollment, ErrorNote, Modal } from './ui'
import './install.css'

type Props = { demo: boolean; url: string; agents: Agent[]; close: () => void }
type HostKey = { algorithm: string; fingerprint: string }
const stages = {
  connecting: 'SSH bağlantısı',
  preparing: 'Linux paketinin hazırlanması',
  installing: 'Ajanın kurulması ve başlatılması',
  inventory: 'Servislerin merkezle eşitlenmesi',
}
type Job = {
  id: string
  stage: keyof typeof stages | 'ready' | 'failed' | 'pending'
  agentId?: number
  error?: string
}

export function Install({ demo, url, agents, close }: Props) {
  const [manual, setManual] = useState(false)
  if (manual || !url) return <Enrollment demo={demo} close={close} />
  if (demo || location.protocol !== 'https:') {
    return (
      <Modal title="Ajan kur" close={close}>
        <p>
          SSH ile kurulum için yönetici paneline giriş yapın. Demo ekranında makine parolası istenmez.
        </p>
        <div className="end">
          <button className="link" onClick={() => setManual(true)}>
            Demoda anahtar oluştur
          </button>
          <a className="primary" href={url + '/#install'}>
            <LockKeyhole /> HTTPS panelini aç
          </a>
        </div>
      </Modal>
    )
  }
  return <SSHForm url={url} agents={agents} close={close} manual={() => setManual(true)} />
}

type Maintenance = {
  agent: Agent
  target: { ip: string; port: number; fingerprint: string }
  action:
    | 'update'
    | 'repair'
    | 'remove'
    | 'rotate'
    | 'docker_on'
    | 'docker_off'
    | 'nvidia_on'
    | 'nvidia_off'
    | 'kube_on'
    | 'kube_off'
  namespace?: string
  label: string
  description: string
  started: (id: string) => void
}

export function SSHForm({
  url,
  agents,
  close,
  manual,
  maintenance,
}: Omit<Props, 'demo'> & { manual: () => void; maintenance?: Maintenance }) {
  const [ip, setIP] = useState(maintenance?.target.ip ?? '')
  const [port, setPort] = useState(String(maintenance?.target.port ?? 22))
  const [confirmName, confirm] = useState('')
  const needsName =
    maintenance && ['remove', 'rotate', 'docker_on', 'kube_on'].includes(maintenance.action)
  const [namespace, setNamespace] = useState(maintenance?.namespace || '')
  const kubeOn = maintenance?.action === 'kube_on'
  const [username, setUsername] = useState('')
  const [docker, setDocker] = useState(false)
  const [nvidia, setNvidia] = useState(false)
  const [show, setShow] = useState(false)
  const [key, setKey] = useState<HostKey>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [job, setJob] = useState<Job>()
  const [usingKey, usePrivateKey] = useState(false)
  const keyFile = useRef<HTMLInputElement>(null)
  const passphrase = useRef<HTMLInputElement>(null)
  const password = useRef<HTMLInputElement>(null)
  function clearCredentials() {
    for (const input of [password.current, passphrase.current, keyFile.current])
      if (input) input.value = ''
    setShow(false)
  }
  const identity = useRef<HTMLDivElement>(null)
  const { reload } = useContext(Clock)

  useEffect(() => {
    if (key) identity.current?.focus()
  }, [key])

  // Inventory may arrive after the SSH job has timed out. Reuse the panel's
  // normal overview refresh and only follow the agent created by this job.
  const arrived =
    job?.stage === 'pending' && agents.some((a) => a.id === job.agentId && a.online && a.services > 0)
  useEffect(() => {
    if (!job || error) return
    if ((job.stage === 'ready' || arrived) && job.agentId) {
      reload()
      close()
      location.hash = 'agents/' + job.agentId
      return
    }
    if (job.stage === 'pending') return
    if (job.stage === 'failed') {
      setJob(undefined)
      setError(job.error || 'Kurulum tamamlanamadı.')
      reload()
      return
    }
    const control = new AbortController()
    const timer = setTimeout(() => {
      api<Job>('installs/' + job.id, 'GET', undefined, control.signal)
        .then((next) => {
          if (control.signal.aborted) return
          setJob(next)
          if (next.stage === 'pending') reload()
        })
        .catch((e) => {
          if (!control.signal.aborted) setError(message(e))
        })
    }, 900)
    return () => {
      clearTimeout(timer)
      control.abort()
    }
  }, [job, error, close, reload, arrived])

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy || !password.current) return
    if (kubeOn && !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(namespace)) {
      setError('Tek bir namespace girin. En fazla 63 küçük harf, rakam ve arada tire kullanın.')
      return
    }
    setBusy(true)
    setError('')
    const target = { ip: ip.trim(), port: Number(port) }
    try {
      if (!key) {
        setShow(false)
        const host = await api<HostKey>('installs/host-key', 'POST', target)
        if (maintenance?.target.fingerprint && maintenance.target.fingerprint !== host.fingerprint) {
          clearCredentials()
          throw new Error(
            'SSH sunucu anahtarı değişti. Parola gönderilmedi. Makine kimliğini kontrol edin.',
          )
        }
        setKey(host)
      } else {
        const path = maintenance ? 'agents/' + maintenance.agent.id + '/maintenance' : 'installs'
        const file = keyFile.current?.files?.[0]
        if (usingKey && (!file || !file.size || file.size > 32768))
          throw new Error('En fazla 32 KiB boyutunda özel anahtar seçin.')
        const credentials =
          usingKey && file
            ? {
                privateKey: await file.text(),
                passphrase: passphrase.current?.value || '',
                sudoPassword: password.current?.value || '',
              }
            : { password: password.current.value }
        if (!password.current) return
        const request = api<Job>(path, 'POST', {
          ...target,
          username: username.trim(),
          ...credentials,
          fingerprint: key.fingerprint,
          ...(maintenance
            ? {
                action: maintenance.action,
                confirm: true,
                confirmName,
                ...(kubeOn ? { namespace } : {}),
              }
            : { docker, nvidia }),
        })
        clearCredentials()
        const result = await request
        if (maintenance) maintenance.started(result.id)
        else setJob(result)
      }
    } catch (err) {
      setError(message(err))
    } finally {
      if (key) setKey(undefined)
      setBusy(false)
    }
  }

  if (job) {
    const current = Object.keys(stages).indexOf(job.stage)
    return (
      <Modal title={job.stage === 'pending' ? 'Envanter bekleniyor' : 'Ajan kuruluyor'} close={close}>
        <p>
          <b>{ip}</b> · {url}
        </p>
        {job.stage === 'pending' ? (
          <>
            <p className="notice">{job.error}</p>
            <div className="end">
              <a className="primary" href={'#agents/' + job.agentId} onClick={close}>
                Ajanı aç
              </a>
            </div>
          </>
        ) : (
          <>
            <div className="install-progress" role="status" aria-live="polite">
              {Object.entries(stages).map(([name, text], i) => {
                const Icon = i < current ? Check : i === current ? CircleDot : Circle
                return (
                  <div key={name} className={'inline ' + (i === current ? 'accent' : 'muted')}>
                    <Icon size={17} />
                    {text}
                    {i === current && '…'}
                  </div>
                )
              })}
            </div>
            <ErrorNote text={error} retry={() => setError('')} />
            <p>
              Servisler gelince ajan ekranı açılır. Bu pencereyi kapatırsanız kurulum arka planda sürer.
            </p>
          </>
        )}
      </Modal>
    )
  }

  return (
    <Modal
      title={key ? 'SSH kimliğini doğrula' : (maintenance?.label ?? 'Linux ajanı kur')}
      close={close}
    >
      <form onSubmit={submit}>
        {maintenance && (
          <p>
            <b>{maintenance.agent.name}</b> · {maintenance.description}
          </p>
        )}
        <div className="ssh-fields" hidden={!!key}>
          <div className="ssh-target">
            <label className="field">
              Makine IP adresi
              <input
                required
                placeholder="192.168.1.20"
                autoComplete="off"
                maxLength={45}
                value={ip}
                onChange={(e) => setIP(e.target.value)}
                readOnly={busy || !!maintenance?.target.ip}
              />
            </label>
            <label className="field">
              SSH portu
              <input
                required
                type="number"
                min={1}
                max={65535}
                value={port}
                onChange={(e) => setPort(e.target.value)}
                readOnly={busy}
              />
            </label>
          </div>
          {kubeOn && (
            <label className="field">
              Kubernetes namespace
              <input
                required
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                maxLength={63}
                placeholder="Örn. vision"
                value={namespace}
                readOnly={busy}
                onChange={(e) => setNamespace(e.target.value)}
                aria-describedby="namespace-note"
              />
              <small className="muted" id="namespace-note">
                Mevcut tek bir namespace girin. Hedefte kubectl, Python 3 ve /etc/kubernetes/admin.conf
                gerekir.
              </small>
            </label>
          )}
          {maintenance?.action === 'kube_off' && (
            <p>
              Namespace · <b>{namespace}</b>
            </p>
          )}
          <label className="field">
            SSH kullanıcı adı
            <input
              required
              maxLength={128}
              autoComplete="section-ssh username"
              autoCapitalize="none"
              spellCheck={false}
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              readOnly={busy}
            />
          </label>
          <label className="field">
            SSH giriş yöntemi
            <select
              value={usingKey ? 'key' : 'password'}
              disabled={busy}
              onChange={(e) => {
                clearCredentials()
                usePrivateKey(e.target.value === 'key')
              }}
            >
              <option value="password">Parola</option>
              <option value="key">Özel anahtar</option>
            </select>
          </label>
          {usingKey && (
            <>
              <label className="field">
                SSH özel anahtar dosyası
                <input
                  type="file"
                  required
                  ref={keyFile}
                  disabled={busy}
                  aria-describedby="key-file-help"
                />
                <span id="key-file-help" className="muted">
                  OpenSSH veya PEM · En fazla 32 KiB. Dosya onayınızdan sonra HTTPS ile merkeze iletilir.
                  Anahtar diske kaydedilmez.
                </span>
              </label>
              <label className="field">
                Anahtar parolası (varsa)
                <input
                  type="password"
                  ref={passphrase}
                  maxLength={1024}
                  readOnly={busy}
                  autoComplete="off"
                />
              </label>
            </>
          )}
          <div className="field">
            <label htmlFor="ssh-password">
              {usingKey ? 'Sudo parolası (gerekiyorsa)' : 'SSH parolası'}
            </label>
            <div className="ssh-password">
              <input
                required={!usingKey}
                ref={password}
                id="ssh-password"
                maxLength={1024}
                autoComplete="section-ssh current-password"
                type={show ? 'text' : 'password'}
                readOnly={busy}
                aria-describedby="auth-hint"
              />
              <button
                className="icon"
                type="button"
                aria-label={show ? 'Parolayı gizle' : 'Parolayı göster'}
                onClick={() => setShow(!show)}
              >
                {show ? <EyeOff /> : <Eye />}
              </button>
            </div>
            <span className="muted" id="auth-hint">
              {usingKey
                ? 'Root veya parolasız sudo kullanıyorsanız boş bırakın.'
                : 'Root veya aynı parolayla sudo yetkisi gerekir. Merkez SSH parolasını kaydetmez.'}
            </span>
          </div>
          {!maintenance && (
            <div>
              <label className="inline ssh-docker">
                <input
                  type="checkbox"
                  checked={docker}
                  onChange={(e) => setDocker(e.target.checked)}
                  disabled={busy}
                />
                Docker konteynerlerini de getir
              </label>
              {docker && (
                <p className="notice">
                  Docker grubuna erişim ajana bu makinede root düzeyinde yetki verir.
                </p>
              )}
              <label className="inline ssh-docker">
                <input
                  type="checkbox"
                  checked={nvidia}
                  onChange={(e) => setNvidia(e.target.checked)}
                  disabled={busy}
                />
                NVIDIA GPU ölçümlerini etkinleştir
              </label>
              {nvidia && (
                <p className="notice">
                  NVML veya nvidia-smi kuruluysa ajana NVIDIA aygıtlarını okuma ve yazma izni verilir.
                  Ajan yalnızca ölçümleri sorgular.
                </p>
              )}
            </div>
          )}
          <div className="ssh-center">
            <span>Merkez API</span> <strong>{url}</strong>
          </div>
        </div>
        {key && (
          <div ref={identity} className="install-proof" tabIndex={-1}>
            <p>
              <b>
                {username}@{ip}
              </b>{' '}
              · Port&nbsp;{port}
            </p>
            <p>
              {usingKey ? 'Anahtarı' : 'Parolayı'} göndermeden önce bu parmak izini hedef makinenin SSH
              anahtarıyla karşılaştırın. Yalnızca eşleşiyorsa devam edin.
            </p>
            <div className="with-icon">
              <Fingerprint size={18} className="accent" />
              {key.algorithm}
            </div>
            <pre>{key.fingerprint}</pre>
            {namespace && (
              <p className="kube-scope">
                Namespace · <b>{namespace}</b>
                {kubeOn ? ' · Salt okunur' : ' · Erişim kapatılacak'}
              </p>
            )}
            {maintenance && needsName && (
              <label className="field">
                Onay için ajan adını yazın
                <input
                  required
                  autoComplete="off"
                  spellCheck={false}
                  value={confirmName}
                  placeholder={maintenance.agent.name}
                  onChange={(e) => confirm(e.target.value)}
                />
              </label>
            )}
            {!maintenance && (
              <p>
                {docker ? 'Servisler, Docker konteynerleri' : 'Servisler'} ve sistem ölçümleri{' '}
                <b>{url}</b> adresine gönderilecek. Log takibi seçim yaptığınızda başlar.
              </p>
            )}
          </div>
        )}
        <ErrorNote text={error} />
        <div className="spread ssh-footer">
          {key ? (
            <button
              className="secondary"
              disabled={busy}
              type="button"
              onClick={() => {
                confirm('')
                setKey(undefined)
              }}
            >
              Geri
            </button>
          ) : (
            <button className="link" disabled={busy} type="button" onClick={manual}>
              {maintenance ? (
                'Geri'
              ) : (
                <>
                  <SquareTerminal /> Elle kurulum
                </>
              )}
            </button>
          )}
          <button
            className={key && maintenance?.action === 'remove' ? 'secondary danger' : 'primary'}
            disabled={busy || (!!key && !!needsName && confirmName !== maintenance?.agent.name)}
          >
            {key
              ? busy
                ? 'Başlatılıyor…'
                : maintenance?.action === 'rotate'
                  ? 'Anahtarı yenile'
                  : (maintenance?.label ?? 'Doğrula ve kur')
              : busy
                ? 'Bağlanıyor…'
                : 'SSH kimliğini al'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
