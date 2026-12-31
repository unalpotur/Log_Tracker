import { useContext, useEffect, useState, type FormEvent } from 'react'
import { ArrowUpCircle, ChevronRight, CircleCheck, History, Trash2, Unplug, Wrench } from 'lucide-react'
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
      'Merkezdeki paketi yükler ve servisi yeniden başlatır. Takip seçimleri ve ayarlar korunur.',
  },
  repair: {
    icon: Wrench,
    label: 'Ajanı onar',
    name: 'Onarım',
    description:
      'Ajan dosyasını ve standart systemd servisini yeniden kurar. Mevcut ajan anahtarı gerekir.',
  },
  remove: {
    icon: Trash2,
    label: 'Ajanı kaldır',
    name: 'Kaldırma',
    description:
      'Makinedeki ajanı siler, takibi durdurur ve anahtarı iptal eder. Geçmiş loglar korunur.',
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
  inventory: 'Yeni sürüm ve envanter bekleniyor',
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
  const { reload } = useContext(Clock)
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
  const secure = !demo && location.protocol === 'https:'
  useEffect(() => {
    if (!busy || error) return
    const timer = setTimeout(reload, 1200)
    return () => clearTimeout(timer)
  }, [busy, error, reload, data])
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
              <div className="maintenance-actions">
                {(Object.keys(actions) as Action[]).map((key) => {
                  if (key === 'retire' && agent.online) return null
                  const { icon: Icon, label, description } = actions[key]
                  return (
                    <button
                      key={key}
                      disabled={!!error || !secure || (!url && key !== 'retire')}
                      onClick={() => choose(key)}
                      aria-label={label}
                      aria-describedby={'action-' + key}
                    >
                      <Icon
                        size={18}
                        className={key === 'remove' || key === 'retire' ? 'danger' : 'accent'}
                      />
                      <span>
                        <strong>{label}</strong>
                        <span id={'action-' + key}>{description}</span>
                      </span>
                      <ChevronRight size={16} />
                    </button>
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
