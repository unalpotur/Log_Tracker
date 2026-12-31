import { useContext, useEffect, useRef, useState } from 'react'
import { Check, ChevronDown, Cpu, MemoryStick, Play, SlidersHorizontal } from 'lucide-react'
import { api, Clock, message, size, useQuery } from './api'
import { ErrorNote } from './ui'
import { executionLabel, fallbackText, reasons, type Execution, type Result } from './Analysis'
import './analysis-settings.css'

const modes = {
  auto: [
    'Otomatik',
    'Model boyutuna ek olarak 1,5 GiB boş GPU belleği aranır. Bellek yetmezse CPU devreye girer.',
  ],
  gpu: [
    'GPU',
    'CUDA için model boyutuna ek olarak 1 GiB boş GPU belleği aranır. Bellek yetmezse veya CUDA çalışmazsa CPU kullanılır.',
  ],
  cpu: [
    'CPU',
    'Model yalnızca işlemci ve sistem belleğini kullanır. GPU belleği diğer uygulamalara kalır.',
  ],
}
const states = {
  idle: 'Beklemede',
  loading: 'Model yükleniyor',
  busy: 'Analiz sürüyor',
  ready: 'Hazır',
  error: 'Model hatası',
  missing: 'Model bulunamadı',
}
const offline = {
  demo: 'Demo yalnızca örnek kayıtları kurallarla değerlendirir. Model seçimi gerçek merkezde kullanılabilir.',
  unavailable:
    'Yerel model yöneticisine ulaşılamadı. Merkezde logscope-ai servisini ve soket ayarını kontrol edin. Analizler kurallarla devam eder.',
  disabled:
    'Bu merkezde yerel model etkin değil. Analizler kurallarla yapılır. Model seçmek için merkezde logscope-ai servisini ve LOGSCOPE_AI_SOCKET ayarını yapılandırın.',
  external:
    'Merkez doğrudan bir model sunucusuna bağlı. Model ve işlemci seçimi için logscope-ai yöneticisini kullanın.',
}
type Selection = { mode: keyof typeof modes; model: string; version: number }
type Runtime = {
  state: keyof typeof states | keyof typeof offline
  selection?: Selection
  models?: { name: string; bytes: number; minAuto: number; minGPU: number }[]
  gpu?: { name: string; total: number; free: number }
  device?: 'cpu' | 'gpu'
  ram?: number
  vram?: number
  last?: Execution
}
const endpoint = 'analysis/settings'

function Resources({ data }: { data: Runtime }) {
  const { gpu, device, last } = data
  const model = gpu ? Math.min(data.vram ?? 0, gpu.total - gpu.free) : 0
  const other = gpu ? gpu.total - gpu.free - model : 0
  return (
    <section className="panel ai-panel">
      <div className="panel-head spread wrap">
        <h2 className="inline">
          <MemoryStick aria-hidden />
          Bellek kullanımı
        </h2>
        <span className={data.state === 'ready' ? 'accent' : 'muted'}>
          {states[data.state as keyof typeof states]}
          {device && ' · ' + device.toUpperCase()}
        </span>
      </div>
      <div className="ai-content">
        {gpu ? (
          <div>
            <div className="spread wrap">
              <strong>{gpu.name}</strong>
              <span className="muted">{size(gpu.total)}</span>
            </div>
            <div className="ai-meter" aria-hidden="true">
              <span style={{ width: (100 * model) / gpu.total + '%' }} />
              <span style={{ width: (100 * other) / gpu.total + '%' }} />
            </div>
            <div className="ai-legend">
              <span>
                {device === 'gpu' && data.vram == null ? 'Model ölçülemedi' : 'Model ' + size(model)}
              </span>
              <span>
                {device === 'gpu' && data.vram == null ? 'Kullanılan ' : 'Diğer '}
                {size(other)}
              </span>
              <span>Boş {size(gpu.free)}</span>
            </div>
          </div>
        ) : (
          <p>NVIDIA kartına erişilemiyor. Analiz için CPU kullanılır.</p>
        )}
        <dl>
          <div>
            <dt>Modelin RAM kullanımı</dt>
            <dd>{data.ram == null ? '—' : size(data.ram)}</dd>
          </div>
          <div>
            <dt>Modelin GPU belleği</dt>
            <dd>{data.vram == null ? '—' : size(data.vram)}</dd>
          </div>
          <div>
            <dt>Son analiz</dt>
            <dd>{last ? executionLabel(last) : '—'}</dd>
          </div>
        </dl>
        {last?.fallback && <p className="warning-text">{fallbackText[last.fallback]}</p>}
        <p>Ölçümler merkez sunucuya aittir. Model 90 saniye kullanılmadığında bellekten çıkarılır.</p>
      </div>
    </section>
  )
}

export function AnalysisSettings() {
  const { reload } = useContext(Clock)
  const { data, error } = useQuery<Runtime>(endpoint)
  const [draft, edit] = useState<Selection>()
  const [saved, setSaved] = useState<Runtime>()
  const [action, setAction] = useState<'save' | 'test'>()
  const [note, notify] = useState('')
  const [problem, fail] = useState('')
  const test = useRef<AbortController | null>(null)
  useEffect(() => () => test.current?.abort(), [])
  const status =
    saved?.selection && data?.selection && saved.selection.version > data.selection.version
      ? saved
      : data
  if (!status)
    return error ? (
      <ErrorNote text={error} retry={reload} />
    ) : (
      <p role="status">Model ayarları yükleniyor…</p>
    )
  const current = status.selection
  if (!current)
    return (
      <div className="panel ai-empty">
        <h2 className="inline">
          <Cpu aria-hidden />
          Yerel hata analizi
        </h2>
        <p>{offline[status.state as keyof typeof offline]}</p>
        <ErrorNote text={error} />
        {status.state !== 'demo' && (
          <button className="secondary" onClick={reload}>
            Durumu yenile
          </button>
        )}
      </div>
    )
  const form = draft ?? current
  const stale = form.version !== current.version
  const dirty = stale || form.model !== current.model || form.mode !== current.mode
  const models = status.models ?? []
  const model = models.find((m) => m.name === form.model)
  const minimum = form.mode === 'auto' ? model?.minAuto : form.mode === 'gpu' ? model?.minGPU : undefined
  const insufficient = minimum && status.gpu && minimum > status.gpu.free + (status.vram ?? 0)
  const busy = !!action || status.state === 'busy' || status.state === 'loading'
  function change(value?: Selection) {
    edit(value)
    notify('')
    fail('')
  }
  async function save() {
    setAction('save')
    fail('')
    notify('')
    try {
      const result = await api<Runtime>(endpoint, 'PUT', form)
      setSaved(result)
      edit(undefined)
      notify('Ayarlar kaydedildi. Yeni seçim bir sonraki analizde kullanılacak.')
    } catch (e) {
      fail(message(e))
    } finally {
      setAction(undefined)
      reload()
    }
  }
  async function tryModel() {
    const controller = new AbortController()
    test.current = controller
    setAction('test')
    fail('')
    notify('')
    try {
      const r = await api<Result>('analysis/test', 'POST', {}, controller.signal)
      if (controller.signal.aborted) return
      if (r.engine === 'ai')
        notify(
          'Deneme başarılı. ' +
            r.title +
            ' · ' +
            (r.execution ? executionLabel(r.execution) : 'Yerel yapay zekâ'),
        )
      else fail(r.reason ? reasons[r.reason] : 'Model yanıtı alınamadı.')
    } catch (e) {
      if (!controller.signal.aborted) fail(message(e))
    } finally {
      test.current = null
      setAction(undefined)
      reload()
    }
  }
  return (
    <>
      <ErrorNote text={error} retry={reload} />
      <div className="ai-layout">
        <section className="panel ai-panel">
          <div className="panel-head inline">
            <h2 className="inline">
              <SlidersHorizontal aria-hidden />
              Yerel model
            </h2>
          </div>
          <div className="ai-content">
            <fieldset className="ai-choice" disabled={!!action}>
              <legend>Çalışma modu</legend>
              <div>
                {(Object.keys(modes) as Selection['mode'][]).map((key) => (
                  <label key={key}>
                    <input
                      type="radio"
                      name="execution-mode"
                      className="sr-only"
                      checked={form.mode === key}
                      onChange={() => change({ ...form, mode: key })}
                    />
                    {form.mode === key && <Check size={15} aria-hidden />}
                    {modes[key][0]}
                  </label>
                ))}
              </div>
            </fieldset>
            <p>{modes[form.mode][1]}</p>
            <label className="field">
              Model
              <span className="select">
                <select
                  aria-label="Model"
                  value={form.model}
                  disabled={!!action}
                  onChange={(e) => change({ ...form, model: e.target.value })}
                >
                  {!model && (
                    <option disabled value={form.model}>
                      {form.model} · Bulunamadı
                    </option>
                  )}
                  {models.map((m) => (
                    <option key={m.name} value={m.name}>
                      {m.name} · {size(m.bytes)}
                    </option>
                  ))}
                </select>
                <ChevronDown size={16} aria-hidden />
              </span>
            </label>
            {!model ? (
              <p className="warning-text">
                Model dosyasını merkezde kontrol edin veya farklı bir model seçin.
              </p>
            ) : minimum && status.gpu ? (
              <p className={insufficient ? 'warning-text' : undefined}>
                GPU'da başlatmak için en az {size(minimum)} boş bellek gerekir.
                {insufficient && ' Şu an bu model CPU’da çalışır.'}
              </p>
            ) : (
              <p>Listede yalnızca merkezde kurulu GGUF dosyaları bulunur.</p>
            )}
            {stale && (
              <p role="alert">
                Ayarlar başka bir oturumda değişti. Güncel seçimi almak için değişiklikleri geri alın.
              </p>
            )}
            <div className="end wrap">
              {dirty && (
                <button className="link" disabled={!!action} onClick={() => change()}>
                  Geri al
                </button>
              )}
              <button className="primary" disabled={!dirty || stale || busy || !model} onClick={save}>
                {action === 'save' ? 'Kaydediliyor…' : 'Kaydet'}
              </button>
            </div>
          </div>
        </section>
        <Resources data={status} />
      </div>
      <section className="panel ai-test">
        <div>
          <h2 className="inline">
            <Cpu aria-hidden />
            Modeli dene
          </h2>
          <p>
            {dirty
              ? 'Denemek için önce değişiklikleri kaydedin.'
              : 'Kayıtlı ayarla örnek bir veritabanı hatası incelenir. Arşiv okunmaz ve alarm açılmaz.'}
          </p>
        </div>
        {action === 'test' ? (
          <button className="secondary" onClick={() => test.current?.abort()}>
            İptal et
          </button>
        ) : (
          <button className="secondary" disabled={dirty || busy || !model} onClick={tryModel}>
            <Play aria-hidden />
            Denemeyi başlat
          </button>
        )}
      </section>
      <p className="ai-feedback accent" role="status" aria-atomic="true">
        {action === 'test' ? 'Örnek kayıt inceleniyor…' : note}
      </p>
      <ErrorNote text={problem} />
    </>
  )
}
