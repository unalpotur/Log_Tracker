import { useContext, useEffect, useState, type FormEvent } from 'react'
import {
  ArrowUpCircle,
  ChevronRight,
  CircleCheck,
  History,
  Trash2,
  Unplug,
  Wrench,
  Gpu,
  Container,
  KeyRound,
  Network,
} from 'lucide-react'
import { GPUHealth } from './GPUHealth'
import { api, Clock, message, useQuery, when, type Agent } from './api'
import { SSHForm } from './Install'
import { ErrorNote, Modal } from './ui'
import './maintenance.css'

const actions = {
  update: {
    icon: ArrowUpCircle,
    label: 'Ajanı güncelle',
    name: 'Güncelleme',
    description:
      'Merkezdeki paketi yükler, yerel log kuyruğunu etkinleştirir ve ajanı yeniden başlatır. Takip seçimleri korunur.',
  },
  repair: {
    icon: Wrench,
    label: 'Ajanı onar',
    name: 'Onarım',
    description:
      'Ajan dosyasını ve standart systemd servisini yeniden kurar. Mevcut anahtarı makineden okur.',
  },
  rotate: {
    icon: KeyRound,
    label: 'SSH ile anahtarı yenile',
    name: 'Anahtar yenileme',
    description:
      'Yeni anahtarı makineye yazar ve ajanı yeniden başlatır. Yeni anahtarla servis listesi gelince eski anahtar iptal edilir.',
  },
  nvidia_on: {
    icon: Gpu,
    label: 'GPU erişimini aç',
    name: 'NVIDIA GPU erişimini açma',
    description:
      'Ajana mevcut NVIDIA aygıtlarını okuma ve yazma izni verir. Ajan yeniden başlar. Sürücü kurulumu yapılmaz.',
  },
  nvidia_off: {
    icon: Gpu,
    label: 'GPU erişimini kapat',
    name: 'NVIDIA GPU erişimini kapatma',
    description:
      'Ajanın NVIDIA aygıtlarına erişimini kaldırır ve ajanı yeniden başlatır. Diğer uygulamalar GPU kullanmaya devam eder.',
  },
  docker_on: {
    icon: Container,
    label: 'Docker erişimini aç',
    name: 'Docker erişimini açma',
    description:
      'Docker grubuna erişim ajana bu makinede root düzeyinde yetki verir. Ajan yeniden başlar ve önceki konteyner takipleri sürer.',
  },
  docker_off: {
    icon: Container,
    label: 'Docker erişimini kapat',
    name: 'Docker erişimini kapatma',
    description:
      'Ajanı yeniden başlatır ve konteyner takibini duraklatır. Konteynerler çalışmaya devam eder. Takip seçimleri ve okuma konumları korunur.',
  },
  kube_on: {
    icon: Network,
    label: 'Kubernetes erişimini aç',
    name: 'Kubernetes erişimini açma',
    description:
      'Yerel kubeadm kümesinde seçilen namespace için salt okunur bir hesap oluşturur. Ajan yeniden başlar. Pod logları yalnızca Takip et ile toplanır.',
  },
  kube_off: {
    icon: Network,
    label: 'Kubernetes erişimini kapat',
    name: 'Kubernetes erişimini kapatma',
    description:
      'Logscope’un bu makinede oluşturduğu okuma iznini ve otomatik yenilemeyi kaldırır. Ajan yeniden başlar. İş yükleri, takip seçimleri ve arşiv korunur.',
  },
  remove: {
    icon: Trash2,
    label: 'Ajanı kaldır',
    name: 'Kaldırma',
    description:
      'Ajanı kaldırır, takibi durdurur ve anahtarı iptal eder. Geçmiş loglar korunur. Bekleyen paketler makinede saklanır ve merkeze aktarılmaz.',
  },
  retire: {
    icon: Unplug,
    label: 'Yalnızca merkezden çıkar',
    name: 'Merkezden çıkarma',
    description:
      'Anahtarı iptal eder ve takibi durdurur. Makinedeki servis ve dosyalar yerinde kalır. Geçmiş loglar korunur.',
  },
}
const states = {
  connecting: 'SSH bağlantısı kuruluyor',
  applying: 'Makinede uygulanıyor',
  inventory: 'Yeni envanter bekleniyor',
  ready: 'Tamamlandı',
  pending: 'Doğrulanamadı',
  failed: 'Başarısız',
  interrupted: 'Kesintiye uğradı',
}
type Action = keyof typeof actions
type Job = {
  id: string
  action: Action
  stage: keyof typeof states
  error?: string
  started: number
  finished: number
}
type Target = {
  ip: string
  port: number
  fingerprint: string
  build: string
  bundle: string
  arch: string
  removedAt: number
  synced: number
  nvidia: boolean | null
  docker: boolean | null
  kubeNamespace?: string
  kubeReported?: boolean
  jobs: Job[]
}
type Props = { agent: Agent; url: string; demo: boolean; close: () => void }

function JobStatus({ job }: { job: Job }) {
  return (
    <div className="maintenance-result">
      <div className="spread">
        <strong>{actions[job.action].name}</strong>
        <span className="muted">{when(job.started)}</span>
      </div>
      <span className={job.error ? 'danger' : 'accent'}>
        {job.stage === 'ready' && <CircleCheck size={15} />} {states[job.stage]}
      </span>
      {job.error && <p>{job.error}</p>}
    </div>
  )
}

export function Maintenance({ agent, url, demo, close }: Props) {
  const { reload, poll } = useContext(Clock)
  const path = 'agents/' + agent.id + '/maintenance'
  const { data, error } = useQuery<Target>(path)
  const [action, choose] = useState<Action>()
  const [submitted, track] = useState('')
  const [confirmName, confirm] = useState('')
  const [failure, report] = useState('')
  const [saving, wait] = useState(false)
  const latest = data?.jobs[0]
  const pending = !!submitted && !data?.jobs.some((j) => j.id === submitted)
  const busy = pending || (!!latest && !latest.finished)
  const removed = agent.removedAt || data?.removedAt
  const managed = data?.kubeNamespace
  const manualKube = !!data?.kubeReported && !managed
  const needsUpdate = !data?.build || data.build !== data.bundle
  const kubeReady =
    !!managed &&
    agent.online &&
    !!data?.kubeReported &&
    agent.cluster?.name === 'kube-' + agent.id &&
    !agent.cluster.nodeInventory &&
    agent.cluster.namespaces?.length === 1 &&
    agent.cluster.namespaces[0] === managed &&
    !agent.cluster?.issue
  const secure = !demo && location.protocol === 'https:'
  useEffect(() => {
    if (!busy || error) return
    const timer = setTimeout(poll, 1200)
    return () => clearTimeout(timer)
  }, [busy, error, poll, data])
  function started(id: string) {
    track(id)
    choose(undefined)
    reload()
  }
  function back() {
    confirm('')
    choose(undefined)
    report('')
  }
  async function retire(e: FormEvent) {
    e.preventDefault()
    if (saving || confirmName !== agent.name) return
    wait(true)
    report('')
    try {
      started(
        (await api<{ id: string }>(path, 'POST', { action: 'retire', confirm: true, confirmName })).id,
      )
    } catch (err) {
      report(message(err))
    } finally {
      wait(false)
    }
  }
  if (data && action && !removed && !busy && secure) {
    if (action === 'retire' && !agent.online)
      return (
        <Modal title={actions.retire.label} close={close}>
          <form onSubmit={retire}>
            <p>
              <b>{agent.name}</b> · {actions.retire.description}
            </p>
            {managed && (
              <p className="warning-text">
                Bu işlem {managed} için Kubernetes erişimini ve otomatik yenilemeyi açık bırakır. İzni
                kaldırmak için ajan çevrimiçiyken Kubernetes erişimini kapatın.
              </p>
            )}
            <label className="field">
              Onay için ajan adını yazın
              <input
                required
                autoComplete="off"
                spellCheck={false}
                value={confirmName}
                placeholder={agent.name}
                onChange={(e) => confirm(e.target.value)}
              />
            </label>
            <ErrorNote text={failure} />
            <div className="spread ssh-footer">
              <button className="link" type="button" disabled={saving} onClick={back}>
                Geri
              </button>
              <button className="secondary danger" disabled={saving || confirmName !== agent.name}>
                Merkezden çıkar
              </button>
            </div>
          </form>
        </Modal>
      )
    if (action !== 'retire' && url)
      return (
        <SSHForm
          url={url}
          agents={[agent]}
          close={close}
          manual={back}
          maintenance={{
            agent,
            target: data,
            action,
            label: actions[action].label,
            description: actions[action].description,
            namespace: action === 'kube_off' ? managed : undefined,
            started,
          }}
        />
      )
  }
  return (
    <Modal title="Ajan yönetimi" close={close}>
      <ErrorNote text={error} retry={reload} />
      {!data && !error && <p role="status">Bakım bilgileri alınıyor…</p>}
      {data && (
        <>
          <div className="maintenance-target">
            <strong>
              {agent.name}
              {agent.host && ' · ' + agent.host}
            </strong>
            {data.build ? (
              <div className="spread">
                <span>
                  {data.arch} · <code title={data.build}>{data.build.slice(0, 12)}</code>
                </span>
                {data.bundle &&
                  (data.bundle === data.build ? (
                    <span className="accent">Merkezle aynı sürüm</span>
                  ) : (
                    <span className="warning-text" title={data.bundle}>
                      Merkez paketi · {data.bundle.slice(0, 12)}
                    </span>
                  ))}
              </div>
            ) : (
              <span>Sürüm bilgisi henüz gelmedi.</span>
            )}
            {!!data.synced && <span>Son envanter · {when(data.synced)}</span>}
          </div>
          <div role="status" aria-atomic="true" className="maintenance-status">
            {pending ? 'İşlem başlatılıyor…' : latest && <JobStatus job={latest} />}
          </div>
          {busy && (
            <p>Pencereyi kapatsanız da işlem devam eder. Sonucu buradan kontrol edebilirsiniz.</p>
          )}
          {!!removed && (
            <p>Takip durduruldu. Ajan anahtarı iptal edildi. Geçmiş loglara arşivden ulaşabilirsiniz.</p>
          )}
          {!removed && !busy && (
            <>
              {!secure ? (
                <p>
                  Bakım işlemleri için HTTPS yönetici panelini kullanın. Bu ekranda SSH parolası
                  istenmez.
                </p>
              ) : (
                !url && <p>SSH işlemleri için merkez adresini yapılandırın.</p>
              )}
              <section className="agent-access" aria-label="Ajan izinleri">
                {(['nvidia', 'docker'] as const).map((which) => {
                  const enabled = data[which]
                  const Icon = which === 'nvidia' ? Gpu : Container
                  return (
                    <div className="access-row" key={which}>
                      <Icon size={17} aria-hidden />
                      <div>
                        <strong>{which === 'nvidia' ? 'NVIDIA GPU' : 'Docker'}</strong>
                        <span className={enabled ? 'accent' : 'muted'}>
                          {enabled == null
                            ? 'Durum bilinmiyor'
                            : enabled
                              ? 'Erişim açık'
                              : 'Erişim kapalı'}
                        </span>
                      </div>
                      <div className="inline">
                        {(['on', 'off'] as const).map((mode) => {
                          const key = `${which}_${mode}` as const
                          return (
                            <button
                              className="secondary"
                              key={mode}
                              aria-label={actions[key].label}
                              disabled={!secure || !url || !!error || enabled === (mode === 'on')}
                              onClick={() => choose(key)}
                            >
                              {mode === 'on' ? 'Aç' : 'Kapat'}
                            </button>
                          )
                        })}
                      </div>
                    </div>
                  )
                })}
                <div className="access-row kube-access">
                  <Network size={17} aria-hidden />
                  <div>
                    <strong>Kubernetes</strong>
                    <span className={kubeReady ? 'accent' : 'muted'}>
                      {managed
                        ? (kubeReady ? 'Erişim açık' : 'Envanter doğrulanamadı') + ' · ' + managed
                        : manualKube
                          ? 'Elle yapılandırıldı'
                          : needsUpdate
                            ? 'Önce ajanı güncelleyin'
                            : 'Erişim kapalı'}
                    </span>
                  </div>
                  <div className="inline">
                    <button
                      className="secondary"
                      aria-label={actions.kube_on.label}
                      disabled={!secure || !url || !!error || !!managed || manualKube || needsUpdate}
                      onClick={() => choose('kube_on')}
                    >
                      Aç
                    </button>
                    <button
                      className="secondary"
                      aria-label={actions.kube_off.label}
                      disabled={!secure || !url || !!error || !managed}
                      onClick={() => choose('kube_off')}
                    >
                      Kapat
                    </button>
                  </div>
                </div>
                {managed && (
                  <p className="kube-access-note">
                    Ajanı kaldırmadan önce Kubernetes erişimini kapatın.
                  </p>
                )}
                {agent.metrics && <GPUHealth sample={agent.metrics} />}
              </section>
              <div className="maintenance-actions">
                {(['update', 'repair', 'rotate', 'remove', 'retire'] as const).map((key) => {
                  if (key === 'retire' && agent.online) return null
                  const { icon: Icon, label, description } = actions[key]
                  return (
                    <div className="maintenance-action" key={key}>
                      <button
                        disabled={
                          !!error ||
                          !secure ||
                          (!url && key !== 'retire') ||
                          (key === 'remove' && !!managed)
                        }
                        onClick={() => choose(key)}
                        aria-describedby={'action-' + key}
                      >
                        <Icon
                          size={18}
                          className={key === 'remove' || key === 'retire' ? 'danger' : 'accent'}
                        />
                        <strong>{label}</strong>
                        <ChevronRight size={16} />
                      </button>
                      <span id={'action-' + key}>{description}</span>
                    </div>
                  )
                })}
              </div>
            </>
          )}
          {data.jobs.length > 1 && (
            <details className="maintenance-history">
              <summary>
                <History size={16} /> Önceki işlemler ({data.jobs.length - 1})
              </summary>
              {data.jobs.slice(1).map((j) => (
                <JobStatus job={j} key={j.id} />
              ))}
            </details>
          )}
        </>
      )}
    </Modal>
  )
}
