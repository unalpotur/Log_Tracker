import { useContext, useState } from 'react'
import { ArrowRight, Container, Settings2 } from 'lucide-react'
import { api, Clock, message, useQuery, when, RoleContext, type Page, type Source } from './api'
import { ErrorNote, Modal } from './ui'

type Change = {
  id: number
  at: number
  oldKey: string
  newKey: string
  oldName: string
  newName: string
  method: 'compose' | 'name'
}

function mode(source: Source) {
  if (!source.followReplacements || source.compose?.oneOff) return 'Sabit ID'
  return source.compose?.project && source.compose.service ? 'Compose' : 'Ada göre'
}

export function DockerSource({ source, open }: { source: Source; open: () => void }) {
  return (
    <button
      type="button"
      className="machine docker-settings"
      onClick={open}
      aria-haspopup="dialog"
      title={'Takip ayarları ve değişiklik geçmişi · ' + source.key}
    >
      <Container />
      <span className="cut">
        <b>{source.name}</b>
        <small>
          <span>
            <Settings2 aria-hidden />
            {mode(source)}
          </span>
          <span className="docker-detail">
            {' '}
            · <code>{source.key.slice(0, 12)}</code>
            {source.detail && ' · ' + source.detail}
          </span>
        </small>
      </span>
      <span className="sr-only">Takip ayarları</span>
    </button>
  )
}

function ReplacementHistory({ id }: { id: number }) {
  const [pages, setPages] = useState<number[]>([])
  const before = pages.at(-1)
  const { data, error } = useQuery<Page<Change>>(
    'sources/' + id + '/replacements' + (before ? '?before=' + before : ''),
  )
  return (
    <section className="docker-history" aria-label="Konteyner değişiklikleri">
      <h3>Değişiklik geçmişi</h3>
      <ErrorNote text={error} />
      {!data && !error && <p>Geçmiş yükleniyor…</p>}
      {data && !data.rows.length && <p>Henüz konteyner değişmedi.</p>}
      {data && data.rows.length > 0 && (
        <ul>
          {data.rows.map((item) => (
            <li key={item.id}>
              <small>
                {when(item.at)} · {item.method === 'compose' ? 'Compose' : 'Konteyner adı'}
              </small>
              {item.oldName !== item.newName && (
                <div>
                  {item.oldName} → {item.newName}
                </div>
              )}
              <div className="inline wrap">
                <code title={item.oldKey}>{item.oldKey.slice(0, 12)}</code>
                <ArrowRight aria-label="yerine" size={15} />
                <code title={item.newKey}>{item.newKey.slice(0, 12)}</code>
              </div>
            </li>
          ))}
        </ul>
      )}
      {(pages.length > 0 || data?.more) && (
        <div className="spread">
          <button
            className="link"
            type="button"
            disabled={!pages.length}
            onClick={() => setPages(pages.slice(0, -1))}
          >
            Daha yeni
          </button>
          <button
            className="link"
            type="button"
            disabled={!data?.more}
            onClick={() => data && setPages([...pages, data.rows.at(-1)!.id])}
          >
            Daha eski
          </button>
        </div>
      )}
    </section>
  )
}

export function DockerSettings({ source, close }: { source: Source; close: () => void }) {
  const { reload } = useContext(Clock)
  const viewer = useContext(RoleContext) === 'viewer'
  const [automatic, setAutomatic] = useState(!!source.followReplacements)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const c = source.compose
  const byService = c?.project && c.service
  async function save() {
    setBusy(true)
    setError('')
    try {
      await api('sources/' + source.id, 'PATCH', { followReplacements: automatic })
      reload()
      close()
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title="Docker takip ayarları" close={close}>
      <dl className="docker-identity">
        <dt>Konteyner</dt>
        <dd>{source.name}</dd>
        <dt>Kimlik</dt>
        <dd>
          <code>{source.key}</code>
        </dd>
        {byService && (
          <>
            <dt>Proje</dt>
            <dd>{c.project}</dd>
            <dt>Servis</dt>
            <dd>{c.service}</dd>
          </>
        )}
        {source.detail && (
          <>
            <dt>İmaj</dt>
            <dd>{source.detail}</dd>
          </>
        )}
      </dl>
      {source.issue && <p className="notice">{source.issue}</p>}
      {viewer ? (
        <p>{mode(source)}</p>
      ) : c?.oneOff ? (
        <p>Tek seferlik Compose görevleri yalnızca seçilen konteyner kimliğiyle takip edilir.</p>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void save()
          }}
        >
          <label className="notify-check">
            <input
              type="checkbox"
              role="switch"
              checked={automatic}
              onChange={(e) => setAutomatic(e.target.checked)}
              aria-describedby="docker-hint"
            />
            Konteyner yeniden oluşturulduğunda takibe devam et
          </label>
          <p id="docker-hint" className="notify-hint">
            {automatic
              ? byService
                ? 'Bu ajanda aynı Compose projesi ve servisiyle tek bir konteyner eşleşirse adı değişse bile takip sürer.'
                : 'Bu ajanda aynı ada sahip tek bir konteyner bulunursa takip ona geçer.'
              : 'Yalnızca bu konteyner kimliği takip edilir. Kimlik değişirse yeni konteyneri ayrıca seçmeniz gerekir.'}{' '}
            Log geçmişi ve alarm ayarları korunur.
          </p>
          <ErrorNote text={error} />
          <div className="end">
            <button className="secondary" type="button" onClick={close}>
              Vazgeç
            </button>
            <button
              className="primary"
              type="submit"
              disabled={busy || automatic === source.followReplacements}
            >
              {busy ? 'Kaydediliyor…' : 'Kaydet'}
            </button>
          </div>
        </form>
      )}
      <ReplacementHistory id={source.id} />
    </Modal>
  )
}
