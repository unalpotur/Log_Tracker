import { useState, useContext, useEffect, useRef, type FormEvent } from 'react'
import { api, Clock, message, type Overview } from './api'
import { Modal, ErrorNote } from './ui'
import './rollout.css'

type Release = {
  id: number
  name: string
  arch: string
  build: string
  bundle: string
  ip: string
  port: number
  fingerprint: string
}
type Result = {
  build: string
  bundle: string
  removedAt: number
  jobs: { id: string; stage: string; error?: string; finished: number }[]
}

function eligibility(r: Release, online: boolean) {
  if (!r.build || !r.bundle) return 'Sürüm bilinmiyor'
  if (r.build === r.bundle) return 'Güncel'
  if (!online) return 'Çevrimdışı'
  if (!r.ip || !r.fingerprint) return 'Önce Ajanı yönet ekranında SSH hedefini doğrulayın.'
  return ''
}

export function Rollout({ overview, close }: { overview: Overview; close: () => void }) {
  const { reload } = useContext(Clock)
  const [list, setList] = useState<Release[]>()
  const [chosen, select] = useState<number[]>([])
  const [running, run] = useState(false)
  const [error, fail] = useState('')
  const [status, note] = useState('')
  const [done, record] = useState<number[]>([])
  const control = useRef<AbortController | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    control.current = controller
    api<{ agents: Release[] }>(
      'agent-releases',
      'GET',
      undefined,
      AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]),
    )
      .then((res) => {
        if (!controller.signal.aborted) setList(res.agents)
      })
      .catch((e) => {
        if (!controller.signal.aborted) fail(message(e))
      })
    return () => controller.abort()
  }, [])
  const online = new Set(overview.agents.filter((a) => a.online && !a.removedAt).map((a) => a.id))
  const targets = (list || []).filter((r) => chosen.includes(r.id) && !done.includes(r.id))
  const blocked = targets.some((r) => !!eligibility(r, online.has(r.id)))
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const signal = control.current?.signal
    if (!signal || running || blocked || !targets.length) return
    const fields = new FormData(e.currentTarget)
    e.currentTarget.reset()
    run(true)
    fail('')
    const deadline = () => AbortSignal.any([signal, AbortSignal.timeout(20000)])
    let active = ''
    try {
      for (const [index, r] of targets.entries()) {
        signal.throwIfAborted()
        active = r.name
        const prefix = index + 1 + ' / ' + targets.length + ' · ' + active + ' · '
        note(prefix + 'SSH kimliği kontrol ediliyor')
        const host = { ip: r.ip, port: r.port }
        const key = await api<{ fingerprint: string }>('installs/host-key', 'POST', host, deadline())
        signal.throwIfAborted()
        if (key.fingerprint !== r.fingerprint)
          throw new Error('SSH kimliği değişti. Parola gönderilmedi.')
        const path = 'agents/' + r.id + '/maintenance'
        const job = await api<{ id: string }>(
          path,
          'POST',
          {
            ...host,
            action: 'update',
            confirm: true,
            username: String(fields.get('username')).trim(),
            password: fields.get('password'),
            fingerprint: r.fingerprint,
            expectedBuild: r.build,
            expectedBundle: r.bundle,
          },
          deadline(),
        )
        note(prefix + 'Yeni sürüm ve envanter bekleniyor')
        const stop = Date.now() + 180000
        for (;;) {
          await new Promise((resolve) => setTimeout(resolve, 1200))
          signal.throwIfAborted()
          const current = await api<Result>(path, 'GET', undefined, deadline())
          const item = current.jobs.find((j) => j.id === job.id)
          if (!item || Date.now() > stop)
            throw new Error('Sonuç doğrulanamadı. Bakım geçmişini kontrol edin.')
          if (!item.finished) continue
          if (
            item.stage !== 'ready' ||
            current.removedAt ||
            current.build !== r.bundle ||
            current.bundle !== r.bundle
          )
            throw new Error(item.error || 'Yeni sürüm ve envanter doğrulanamadı.')
          record((ids) => [...ids, r.id])
          select((ids) => ids.filter((id) => id !== r.id))
          break
        }
      }
      note('Seçilen ajanların sürümleri ve envanterleri doğrulandı.')
    } catch (e) {
      if (!signal.aborted) {
        note('')
        fail(
          active +
            ' · ' +
            message(e) +
            ' Dağıtım durdu. Yeniden denemeden önce bakım geçmişini inceleyin.',
        )
      }
    } finally {
      fields.delete('password')
      if (!signal.aborted) {
        run(false)
        reload()
      }
    }
  }
  return (
    <Modal title="Ajan sürümleri" close={close}>
      <p>
        En fazla altı makine seçin. Ajanlar liste sırasıyla yeniden başlatılır. İlk makine dahil her yeni
        envanter doğrulanınca sıradakine geçilir. Takipler korunur.
      </p>
      <ErrorNote text={error} />
      {!list && !error && <p role="status">Sürümler okunuyor…</p>}
      {list?.length === 0 && <p>Etkin ajan yok.</p>}
      <div className="release-list">
        {list?.map((r) => {
          const reason = done.includes(r.id) ? 'Güncellendi' : eligibility(r, online.has(r.id))
          const checked = chosen.includes(r.id)
          return (
            <label key={r.id}>
              <input
                type="checkbox"
                checked={checked}
                disabled={running || (!checked && (!!reason || chosen.length >= 6))}
                onChange={(e) =>
                  select(e.target.checked ? [...chosen, r.id] : chosen.filter((id) => id !== r.id))
                }
              />
              <span>
                <strong>{r.name}</strong> · {r.arch || '—'}
                <br />
                <code>
                  {(done.includes(r.id) ? r.bundle : r.build).slice(0, 12) || '—'} →{' '}
                  {r.bundle.slice(0, 12) || '—'}
                </code>
                <br />
                {reason || 'Güncelleme var'}
                {checked && (
                  <small>
                    {r.ip} · {r.port}
                    <br />
                    {r.fingerprint}
                  </small>
                )}
              </span>
            </label>
          )
        })}
      </div>
      <div role="status">{status}</div>
      {!!targets.length && !running && !error && (
        <form onSubmit={submit}>
          <p>
            Yalnızca aynı SSH hesabını kullanan makineleri birlikte seçin. Diğer hesaplar için ayrı bir
            grup başlatın.
          </p>
          <label>
            SSH kullanıcısı
            <input name="username" autoComplete="off" required />
          </label>
          <label>
            SSH parolası
            <input name="password" type="password" autoComplete="off" required />
          </label>
          <label className="protect-check">
            <input type="checkbox" required key={chosen.join(',')} />
            Seçili SSH hedeflerini ve ajanların yeniden başlatılmasını onaylıyorum.
          </label>
          <button className="primary" disabled={blocked}>
            Seçilenleri güncelle ({targets.length})
          </button>
        </form>
      )}
      {running && (
        <p>Pencereyi kapatırsanız sonraki ajanlara geçilmez. Başlamış işlem makinede devam eder.</p>
      )}
      <button className="secondary" onClick={close}>
        {running ? 'Sırayı durdur ve kapat' : 'Kapat'}
      </button>
    </Modal>
  )
}
