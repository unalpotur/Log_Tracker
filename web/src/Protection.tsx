import { useContext, useState } from 'react'
import { Archive, Check, EyeOff, ScanSearch, Trash2 } from 'lucide-react'
import { api, Clock, message, num, size, relative, useQuery, when } from './api'
import { ErrorNote, Modal } from './ui'
import './protection.css'

type Retention = { version: number; days: number; automatic: boolean }
type Masking = { version: number; credentials: boolean; email: boolean; fields: string[] }
type HistoryPolicy = { version: number; alarmDays: number; deliveryDays: number; auditDays: number }
type Retired = {
  id: number
  name: string
  removed: number
  purging?: boolean
  deleted?: number
  retrying?: boolean
}
export const backupLabels: Record<string, string> = {
  verified: 'Yedek doğrulandı',
  running: 'Yedekleme sürüyor',
  inactive: 'Zamanlanmış yedek henüz yok',
  missing: 'Doğrulanmış yedek bulunamadı',
  stale: 'Son yedek 36 saati geçti',
  failed: 'Yedekleme başarısız',
  rotation_failed: 'Eski yedekler ayıklanamadı',
  unavailable: 'Yedek durumu okunamadı',
}
type Info = {
  backups?: { state: string; attempt: number; copies: { name: string; at: number; size: number }[] }
  history: HistoryPolicy
  retired: Retired[]
  storage?: { database: number; available: number; total: number }
  retention: Retention
  masking: Masking
  total: number
  oldest: number
  lastCleanup: number
  lastCount: number
  lastAuto: boolean
}
type Preview = {
  days: number
  version: number
  cutoff: number
  eligible: number
  protected: number
  count: number
  bytes: number
  expires: number
  ticket?: string
}
type PanelProps<T> = {
  policy: T
  demo: boolean
  done: (notice: string) => void
}

function Confirm({
  preview,
  manual,
  busy,
  close,
  submit,
}: {
  preview: Preview
  manual: boolean
  busy: boolean
  close: () => void
  submit: () => void
}) {
  const [confirmed, setConfirmed] = useState(false)
  return (
    <Modal title={manual ? 'Eski loglar silinsin mi?' : 'Otomatik temizliği onaylayın'} close={close}>
      {manual ? (
        <p>
          Tüm ajanlarda <strong>{when(preview.cutoff)}</strong> öncesine ait en eski{' '}
          <strong>{num(preview.count)} log</strong> silinecek. Bu işlem saklama ayarını değiştirmez.
        </p>
      ) : (
        <p>
          Merkez, tüm ajanlarda <strong>{num(preview.days)} günden eski logları</strong> her dakika
          denetleyip gruplar hâlinde silecek. Şu anda {num(preview.eligible)} log bu kapsama giriyor.
          Süresi dolan yeni kayıtlar için tekrar onay istenmeyecek.
        </p>
      )}
      <p>Alarm geçmişi ve yedekler korunur. Devam etmeden önce arşiv yedeğinizi kontrol edin.</p>
      <label className="protect-check">
        <input
          type="checkbox"
          disabled={busy}
          checked={confirmed}
          onChange={(e) => setConfirmed(e.target.checked)}
        />
        Silme işleminin geri alınamayacağını anlıyorum.
      </label>
      <div className="end protect-actions">
        <button className="secondary" onClick={close} disabled={busy}>
          Vazgeç
        </button>
        <button className="primary protect-destructive" disabled={!confirmed || busy} onClick={submit}>
          {busy
            ? 'Uygulanıyor…'
            : manual
              ? num(preview.count) + ' logu sil'
              : 'Otomatik temizliği onayla'}
        </button>
      </div>
    </Modal>
  )
}

function RetentionPanel({ policy, demo, done }: PanelProps<Retention>) {
  const [days, setDays] = useState(String(policy.days))
  const [preview, setPreview] = useState<Preview>()
  const [confirm, setConfirm] = useState<'manual' | 'auto'>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const manual = confirm === 'manual'
  const changed = Number(days) !== policy.days
  async function inspect() {
    setPreview(undefined)
    setBusy(true)
    setError('')
    try {
      const p = await api<Preview>('protection/preview', 'POST', { days: Number(days) })
      if (p.version !== policy.version) throw new Error('Saklama ayarları değişti. Sayfayı yenileyin.')
      setPreview(p)
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  async function apply() {
    setBusy(true)
    setError('')
    const input =
      confirm && preview
        ? { version: preview.version, days: preview.days, ticket: preview.ticket, confirm: true }
        : { version: policy.version, days: policy.days }
    try {
      if (manual) {
        const result = await api<{ deleted: number }>('protection/cleanup', 'POST', input)
        done(num(result.deleted) + ' log silindi. Saklama ayarı değişmedi.')
      } else {
        const result = await api<Retention>('protection/retention', 'PUT', {
          ...input,
          automatic: confirm === 'auto',
        })
        done(
          result.automatic
            ? 'Otomatik temizlik açık. Saklama süresi ' + num(result.days) + ' gün.'
            : 'Otomatik temizlik kapatıldı.',
        )
      }
    } catch (e) {
      setError(message(e))
    } finally {
      setPreview(undefined)
      setConfirm(undefined)
      setBusy(false)
    }
  }
  return (
    <section className="panel protect-panel" aria-labelledby="retention-title">
      <div className="protect-heading">
        <h2 id="retention-title">
          <Archive /> Saklama ve temizlik
        </h2>
        <p>Temizlik tüm ajanların arşivini kapsar. Süre, logun oluştuğu andan itibaren hesaplanır.</p>
      </div>
      <div className="protect-body">
        <div className="spread wrap">
          <h3>Otomatik temizlik</h3>
          {policy.automatic ? (
            <button className="link" disabled={busy || demo} onClick={apply}>
              Otomatik temizliği kapat
            </button>
          ) : (
            <span className="protect-state">Kapalı</span>
          )}
        </div>
        <p>
          {demo
            ? 'Örnek kayıtları silmeden farklı süreleri deneyebilirsiniz.'
            : policy.automatic
              ? 'Her dakika ' + num(policy.days) + ' günden eski loglar temizlenir.'
              : 'Loglar süresiz saklanıyor. Otomatik temizliği önizlemeden sonra açabilirsiniz.'}
        </p>
        <form
          className="protect-days"
          onSubmit={(e) => {
            e.preventDefault()
            void inspect()
          }}
        >
          <label className="field">
            Saklama süresi (gün)
            <input
              type="number"
              min={1}
              max={3650}
              required
              inputMode="numeric"
              disabled={busy}
              value={days}
              onChange={(e) => {
                setDays(e.target.value)
                setPreview(undefined)
                setError('')
              }}
            />
          </label>
          <button className="secondary" disabled={busy}>
            <ScanSearch />
            {busy && !confirm ? 'İşleniyor…' : 'Önizle'}
          </button>
        </form>
        <ErrorNote text={error} />
      </div>
      <div className="protect-body protect-result" aria-live="polite">
        {preview ? (
          <>
            <h3>Temizlik önizlemesi</h3>
            <p>{when(preview.cutoff)} öncesindeki loglar</p>
            <dl>
              <div>
                <dt>Silinebilir</dt>
                <dd>{num(preview.eligible)} log</dd>
              </div>
              <div>
                <dt>Aktarım ve alarm için korunan</dt>
                <dd>{num(preview.protected)} log</dd>
              </div>
              {preview.count > 0 && (
                <div>
                  <dt>İlk gruptaki mesajlar</dt>
                  <dd>
                    {num(preview.count)} log · {size(preview.bytes)}
                  </dd>
                </div>
              )}
            </dl>
            {!preview.count && <p>Bu süre için silinecek log yok.</p>}
            {preview.expires > 0 && <p>Önizleme {when(preview.expires)} tarihine kadar geçerli.</p>}
            {!demo && (
              <div className="inline wrap protect-actions">
                {preview.count > 0 && (
                  <button
                    className="secondary danger"
                    disabled={busy}
                    onClick={() => setConfirm('manual')}
                  >
                    <Trash2 /> Şimdi temizle
                  </button>
                )}
                {(!policy.automatic || changed) && (
                  <button className="secondary" disabled={busy} onClick={() => setConfirm('auto')}>
                    {policy.automatic ? 'Süreyi güncelle' : 'Otomatik temizliği aç'}
                  </button>
                )}
              </div>
            )}
          </>
        ) : (
          <>
            <h3>Hangi kayıtlar silinir?</h3>
            <p>
              Süreyi girip önizleyin. Onayınızla tek seferde en fazla 2.000 log veya 16 MiB mesaj
              silinir.
            </p>
            <p>
              Yarım kalan aktarımlar ve alarm eşikleri için gereken loglar korunur. Alarmlar, ölçümler ve
              yedekler ayrı tutulur.
            </p>
          </>
        )}
      </div>
      {confirm && preview && (
        <Confirm
          preview={preview}
          manual={manual}
          busy={busy}
          close={() => {
            if (!busy) setConfirm(undefined)
          }}
          submit={apply}
        />
      )}
    </section>
  )
}

function MaskingPanel({ policy, demo, done }: PanelProps<Masking>) {
  const [credentials, setCredentials] = useState(policy.credentials)
  const [email, setEmail] = useState(policy.email)
  const [fields, setFields] = useState(policy.fields.join(', '))
  const [sample, setSample] = useState('ERROR token=ornek-123 user=ada@example.org')
  const [output, setOutput] = useState<{ message: string; changed: boolean }>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const names = fields
    .split(',')
    .map((f) => f.trim())
    .filter(Boolean)
  const changed =
    policy.credentials !== credentials ||
    policy.email !== email ||
    policy.fields.join(',') !== names.join(',')
  function reset() {
    setOutput(undefined)
    setError('')
  }
  async function run(save: boolean) {
    const masking = { version: policy.version, credentials, email, fields: names }
    setBusy(true)
    setError('')
    try {
      if (save) {
        await api('protection/masking', 'PUT', masking)
        done('Maskeleme ayarları kaydedildi. Yeni loglara uygulanacak.')
      } else {
        setOutput(await api('protection/mask-preview', 'POST', { masking, message: sample }))
      }
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="panel protect-panel" aria-labelledby="mask-title">
      <div className="protect-heading">
        <h2 id="mask-title">
          <EyeOff /> Mesaj maskeleme
        </h2>
        <p>
          Yeni loglarda ve alarm metinlerinde seçilen değerlerin yerine <code>***</code> yazılır. Eski
          kayıtlar değişmez.
        </p>
      </div>
      <div className="protect-body">
        <label className="protect-check">
          <input
            type="checkbox"
            checked={credentials}
            disabled={busy}
            onChange={(e) => {
              setCredentials(e.target.checked)
              reset()
            }}
          />
          Parolalar ve erişim anahtarları
        </label>
        <p className="protect-indent">
          Parola ve API anahtarları, JWT, Cookie, Authorization ve özel anahtar blokları
        </p>
        <label className="protect-check">
          <input
            type="checkbox"
            checked={email}
            disabled={busy}
            onChange={(e) => {
              setEmail(e.target.checked)
              reset()
            }}
          />
          E-posta adresleri
        </label>
        <label className="field">
          Ek alan adları
          <input
            value={fields}
            placeholder="Örn. customer_id, session_id"
            disabled={busy}
            onChange={(e) => {
              setFields(e.target.value)
              reset()
            }}
            aria-describedby="field-help"
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        <p id="field-help">Virgülle ayırarak en fazla 16 alan adı girin.</p>
      </div>
      <div className="protect-body">
        <label className="field">
          Örnek log
          <textarea
            value={sample}
            onChange={(e) => {
              setSample(e.target.value)
              reset()
            }}
            disabled={busy}
            rows={2}
            maxLength={16384}
            autoComplete="off"
            spellCheck={false}
            aria-describedby="sample-help"
          />
        </label>
        <p id="sample-help">Gerçek kişisel veri veya parola kullanmayın. Örnek kaydedilmez.</p>
        <div aria-live="polite">
          {output && (
            <div className="protect-output">
              <p>{output.changed ? 'Maskelenmiş mesaj' : 'Eşleşme yok. Mesaj değişmedi.'}</p>
              <pre>{output.message}</pre>
            </div>
          )}
        </div>
        <ErrorNote text={error} />
        <div className="spread wrap protect-actions">
          <button className="link" disabled={busy || !sample.trim()} onClick={() => run(false)}>
            <ScanSearch /> {busy ? 'İşleniyor…' : 'Maskelemeyi dene'}
          </button>
          {!demo && (
            <button className="primary" disabled={busy || !changed} onClick={() => run(true)}>
              Maskelemeyi kaydet
            </button>
          )}
        </div>
      </div>
    </section>
  )
}

export function Protection({ demo }: { demo: boolean }) {
  const { reload } = useContext(Clock)
  const { data, error } = useQuery<Info>('protection')
  const [notice, setNotice] = useState('')
  function done(text: string) {
    setNotice(text)
    reload()
  }
  if (!data)
    return error ? (
      <ErrorNote text={error} retry={reload} />
    ) : (
      <p role="status">Arşiv bilgileri yükleniyor…</p>
    )
  const { retention, masking } = data
  const active = masking.credentials || masking.email || masking.fields.length > 0
  return (
    <>
      <ErrorNote text={error} retry={reload} />
      <dl className="panel protect-summary">
        <div>
          <dt>Arşivdeki loglar</dt>
          <dd>{num(data.total)}</dd>
        </div>
        <div>
          <dt>En eski kayıt</dt>
          <dd>{data.oldest ? when(data.oldest) : 'Kayıt yok'}</dd>
        </div>
        <div>
          <dt>Son temizlik</dt>
          <dd>{data.lastCleanup ? when(data.lastCleanup) : 'Henüz yapılmadı'}</dd>
          {data.lastCleanup > 0 && (
            <dd className="protect-detail">
              {data.lastAuto ? 'Otomatik' : 'Elle'} · {num(data.lastCount)} log
            </dd>
          )}
        </div>
        <div>
          <dt>Mesaj maskeleme</dt>
          <dd className={active ? 'accent' : ''}>{active ? 'Açık' : 'Kapalı'}</dd>
        </div>
      </dl>
      {data.storage && (
        <p className={data.storage.available < data.storage.total * 0.1 ? 'notice' : 'muted'}>
          Merkez veritabanı ve WAL · {size(data.storage.database)}
          <br />
          Diskte boş alan · {size(data.storage.available)} / {size(data.storage.total)}
        </p>
      )}
      {data.backups && (
        <section className="panel protect-panel">
          <h2>Otomatik yedekler</h2>
          <p
            role="status"
            className={
              ['verified', 'running', 'inactive'].includes(data.backups.state) ? 'muted' : 'notice'
            }
          >
            {backupLabels[data.backups.state] || 'Durum bilinmiyor'}
            {data.backups.attempt > 0 && ' · ' + when(data.backups.attempt)}
          </p>
          {data.backups.copies.length > 0 && (
            <details>
              <summary>
                {data.backups.copies.length} kopya · Son yedek{' '}
                {relative(data.backups.copies[0].at, Date.now())} · {size(data.backups.copies[0].size)}
              </summary>
              <ul>
                {data.backups.copies.map((c) => (
                  <li key={c.name}>
                    {when(c.at)} · {size(c.size)}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </section>
      )}
      {!masking.credentials && (
        <p className="notice" role="status">
          Kimlik bilgisi maskelemesi kapalı. Yeni loglarda parolalar ve erişim anahtarları açık olarak
          saklanabilir. Maskelemeyi açmak önceki kayıtları değiştirmez.
        </p>
      )}
      {demo && <p className="warning-text">Demo modunda yalnızca önizlemeleri deneyebilirsiniz.</p>}
      {notice && (
        <p role="status" className="inline accent">
          <Check size={17} />
          {notice}
        </p>
      )}
      <div className="protect-layout">
        <RetentionPanel key={'r' + retention.version} policy={retention} demo={demo} done={done} />
        <MaskingPanel key={'m' + masking.version} policy={masking} demo={demo} done={done} />
        {data.history && (
          <HistoryPanel key={'h' + data.history.version} policy={data.history} demo={demo} done={done} />
        )}
        {!demo && data.retired?.length > 0 && <RetiredPanel agents={data.retired} done={done} />}
      </div>
    </>
  )
}

const lifetimes = [
  ['alarmDays', 'Çözülen alarmlar'],
  ['deliveryDays', 'Biten teslimler'],
  ['auditDays', 'Denetim olayları'],
] as const

function HistoryPanel({ policy, demo, done }: PanelProps<HistoryPolicy>) {
  const [values, update] = useState(policy)
  const [confirm, ask] = useState(false)
  const [busy, wait] = useState(false)
  const [error, report] = useState('')
  async function apply() {
    wait(true)
    try {
      await api('protection/history', 'PUT', { ...values, confirm: true })
      ask(false)
      done('Geçmiş saklama süreleri kaydedildi.')
    } catch (e) {
      report(message(e))
    } finally {
      wait(false)
    }
  }
  return (
    <section className="panel protect-panel" aria-labelledby="history-title">
      <div className="protect-heading">
        <h2 id="history-title">
          <Archive />
          Geçmiş saklama süreleri
        </h2>
        <p>
          Süreler gün cinsindendir. Süresiz saklamak için 0 girin. Açık alarmlar, bunların teslimleri ve
          bekleyen gönderimler korunur.
        </p>
      </div>
      <form
        className="protect-body"
        onSubmit={(e) => {
          e.preventDefault()
          report('')
          ask(true)
        }}
      >
        <div className="protect-days">
          {lifetimes.map(([key, label]) => (
            <label className="field" key={key}>
              {label}
              <input
                type="number"
                min={0}
                max={3650}
                required
                disabled={demo}
                value={Number.isFinite(values[key]) ? values[key] : ''}
                onChange={(e) => update({ ...values, [key]: e.target.valueAsNumber })}
              />
            </label>
          ))}
        </div>
        <div className="end">
          <button
            className="secondary"
            disabled={demo || busy || lifetimes.every(([key]) => policy[key] === values[key])}
          >
            Süreleri gözden geçir
          </button>
        </div>
      </form>
      {confirm && (
        <Modal title="Geçmiş saklama sürelerini onaylayın" close={() => !busy && ask(false)}>
          <p>
            Bu süreler tüm ajanlar için geçerlidir. Süresi dolan kayıtlar her dakika kalıcı olarak
            silinir. Güncel bir yedeğiniz olduğundan emin olun.
          </p>
          <dl>
            {lifetimes.map(([key, label]) => (
              <div className="spread wrap" key={key}>
                <dt>{label}</dt>
                <dd>{values[key] === 0 ? 'Süresiz' : num(values[key]) + ' gün'}</dd>
              </div>
            ))}
          </dl>
          <ErrorNote text={error} />
          <div className="end">
            <button className="secondary" disabled={busy} onClick={() => ask(false)}>
              Vazgeç
            </button>
            <button className="primary" disabled={busy} onClick={apply}>
              Süreleri onayla
            </button>
          </div>
        </Modal>
      )}
    </section>
  )
}

function RetiredPanel({ agents, done }: { agents: Retired[]; done: (text: string) => void }) {
  const [selected, select] = useState<Retired>()
  const [name, enter] = useState('')
  const [busy, wait] = useState(false)
  const [error, report] = useState('')
  async function purge() {
    if (!selected || name !== selected.name || busy) return
    wait(true)
    try {
      const result = await api<{ queued?: boolean }>('protection/purge', 'POST', {
        id: selected.id,
        removed: selected.removed,
        confirmName: name,
        confirm: true,
      })
      select(undefined)
      done(
        result.queued
          ? 'Arşiv silme işlemi başladı. Bu sayfadan ayrılabilirsiniz.'
          : 'Ajan arşivi kalıcı olarak silindi.',
      )
    } catch (e) {
      report(message(e))
    } finally {
      wait(false)
    }
  }
  return (
    <section className="panel protect-panel" aria-labelledby="retired-title">
      <div className="protect-heading">
        <h2 id="retired-title">
          <Trash2 />
          Çıkarılan ajanlar
        </h2>
        <p>Yalnızca merkezdeki arşiv silinir. Makineye bağlantı kurulmaz.</p>
      </div>
      <div className="protect-body">
        {agents.map((a) => (
          <div key={a.id} className="spread wrap">
            <div>
              <strong>{a.name}</strong>
              <p>{when(a.removed)}</p>
            </div>
            {a.purging ? (
              <div>
                <span role="status" className={a.retrying ? 'warning-text' : undefined}>
                  {a.retrying ? 'Silme bekliyor. Merkez yeniden deneyecek.' : 'Arşiv siliniyor'}
                </span>
                <p>{num(a.deleted || 0)} log silindi</p>
              </div>
            ) : (
              <button
                className="secondary danger"
                aria-label={a.name + ' arşivini sil'}
                onClick={() => {
                  select(a)
                  enter('')
                  report('')
                }}
              >
                Arşivi sil
              </button>
            )}
          </div>
        ))}
      </div>
      {selected && (
        <Modal title="Ajan arşivi kalıcı olarak silinsin mi?" close={() => !busy && select(undefined)}>
          <p>
            Bu ajanın tüm kaynakları, logları, ölçümleri, alarmları ve ilgili bildirim kayıtları
            silinecek. Büyük arşivlerde silme arka planda sürer. Denetim günlüğü ve yedekler korunur. Bu
            işlem geri alınamaz.
          </p>
          <p>
            Onaylamak için <strong style={{ overflowWrap: 'anywhere' }}>{selected.name}</strong> yazın.
          </p>
          <label className="field">
            Tam arşiv adı
            <input
              autoComplete="off"
              value={name}
              disabled={busy}
              onChange={(e) => enter(e.target.value)}
            />
          </label>
          <ErrorNote text={error} />
          <div className="end">
            <button className="secondary" disabled={busy} onClick={() => select(undefined)}>
              Vazgeç
            </button>
            <button
              className="secondary danger"
              disabled={busy || name !== selected.name}
              onClick={purge}
            >
              Kalıcı olarak sil
            </button>
          </div>
        </Modal>
      )}
    </section>
  )
}
