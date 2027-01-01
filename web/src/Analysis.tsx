import { useContext, useEffect, useId, useRef, useState } from 'react'
import { ChevronDown, ChevronUp, ScanSearch, RotateCw } from 'lucide-react'
import { api, clock, message, when, RoleContext } from './api'
import { ErrorNote, Level } from './ui'
import './analysis.css'

export const reasons = {
  info: 'Bilinen bir hata bulunmadığı için model kullanılmadı.',
  demo: 'Demo örnek kayıtları kurallarla değerlendirir.',
  disabled: 'Bu merkezde yapay zekâ modeli etkin değil.',
  busy: 'Yerel model başka bir kaydı inceliyor.',
  timeout: 'Yerel model zamanında yanıt vermedi.',
  unavailable: 'Yerel modele ulaşılamadı.',
  invalid: 'Yerel modelin yanıtı doğrulanamadı.',
}
export type Execution = {
  device: 'gpu' | 'cpu'
  model: string
  durationMs: number
  fallback?: 'no_gpu' | 'memory' | 'cuda'
}
export function executionLabel(run: Execution) {
  return [
    run.device.toUpperCase(),
    run.model.replace(/\.gguf$/, ''),
    (run.durationMs / 1000).toLocaleString('tr-TR', { maximumFractionDigits: 2 }) + ' sn',
  ].join(' · ')
}
export const fallbackText = {
  no_gpu: 'NVIDIA kartına erişilemediği için CPU kullanıldı.',
  memory: 'GPU belleği yeterli olmadığı için CPU kullanıldı.',
  cuda: 'CUDA ile analiz tamamlanamadığı için CPU kullanıldı.',
}
const relation = {
  pattern: 'Benzer hata metni',
  topic: 'Aynı hata türü',
  source_health: 'Kaynak sağlığı',
  machine_health: 'Makine sağlığı',
}
const scope = { source: 'Aynı kaynak', agent: 'Aynı ajan', group: 'Aynı müşteri grubu' }
type Related = {
  id: number
  agent: string
  source?: string
  time: number
  count: number
  message: string
  level: string
  deltaMs: number
  title: string
  match: keyof typeof relation
  scope: keyof typeof scope
}
function Correlations({ items }: { items: Related[] }) {
  return (
    <div className="correlations">
      <h4>İlişkili alarmlar ({items.length})</h4>
      <small>
        Beş dakika önce ve sonra görülen eşleşmeler. Zaman yakınlığı tek başına ortak neden göstermez.
      </small>
      {items.map((e) => {
        const seconds = Math.ceil(Math.abs(e.deltaMs) / 1000)
        const gap =
          seconds < 60 ? seconds + ' sn' : Math.floor(seconds / 60) + ' dk ' + (seconds % 60) + ' sn'
        return (
          <details key={e.id}>
            <summary>
              {relation[e.match]} · {scope[e.scope]} ·{' '}
              {seconds ? gap + (e.deltaMs < 0 ? ' önce' : ' sonra') : 'Aynı an'}
            </summary>
            <p>
              #{e.id} · {e.agent}
              {e.source && ' / ' + e.source} · {when(e.time)}
            </p>
            <span className="inline">
              <Level value={e.level} />
              {e.title} · {e.count} kez
            </span>
            <code>{e.message}</code>
          </details>
        )
      })}
    </div>
  )
}
export type Result = {
  related?: Related[]
  engine: 'ai' | 'rules'
  execution?: Execution
  reason?: keyof typeof reasons
  title: string
  cause: string
  steps: string[]
  nearby: { time: number; level: string; message: string }[]
}

export function Analysis({ path }: { path: string }) {
  const id = useId()
  const request = useRef<AbortController | null>(null)
  const action = useRef<HTMLButtonElement>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<Result>()
  const [error, setError] = useState('')
  useEffect(
    () => () => {
      request.current?.abort()
      request.current = null
    },
    [],
  )
  if (useContext(RoleContext) === 'viewer') return null
  async function analyze() {
    // The retry button is removed while waiting. Keep keyboard focus on cancel.
    if (result) action.current?.focus()
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    setError('')
    setResult(undefined)
    try {
      const response = await api<Result>(path + '/analyze', 'POST', {}, controller.signal)
      if (!controller.signal.aborted) setResult(response)
    } catch (e) {
      if (!controller.signal.aborted) setError(message(e))
    } finally {
      if (request.current === controller) {
        request.current = null
        setBusy(false)
      }
    }
  }
  function toggle() {
    if (busy) {
      request.current?.abort()
      request.current = null
      setBusy(false)
    } else if (result) {
      setResult(undefined)
    } else {
      void analyze()
    }
  }
  const ai = result?.engine === 'ai'
  return (
    <section className="analysis" aria-labelledby={id}>
      <div className="spread wrap">
        <h3 className="inline" id={id}>
          <ScanSearch size={18} aria-hidden />
          Hata analizi
        </h3>
        <button
          ref={action}
          className="link"
          onClick={toggle}
          aria-expanded={!!result || busy}
          aria-controls={id + '-body'}
        >
          {busy ? 'İptal et' : result ? 'Gizle' : error ? 'Tekrar dene' : 'Analiz et'}
          {!busy && (result ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />)}
        </button>
      </div>
      <div id={id + '-body'} aria-busy={busy}>
        {busy && <p>Seçilen kayıt ve ilişkili satırlar inceleniyor…</p>}
        <ErrorNote text={error} />
        {result && (
          <div className="analysis-result">
            <div className="analysis-heading spread wrap">
              <strong>{result.title}</strong>
              <span className={ai ? 'accent' : 'muted'}>
                {ai ? 'Yerel yapay zekâ' : 'Kural tabanlı'}
              </span>
            </div>
            {result.reason && <small>{reasons[result.reason]}</small>}
            {ai && result.execution && (
              <small>
                {executionLabel(result.execution)}
                {result.execution.fallback && <> · {fallbackText[result.execution.fallback]}</>}
              </small>
            )}
            <div>
              <h4>Olası neden</h4>
              <p>{result.cause}</p>
            </div>
            <div>
              <h4>Önerilen adımlar</h4>
              <ol>
                {result.steps.map((step) => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            </div>
            {!!result.related?.length && <Correlations items={result.related} />}
            {result.nearby.length > 0 && (
              <details>
                <summary>İncelenen diğer kayıtlar ({result.nearby.length})</summary>
                {result.nearby.map((line, i) => (
                  <div className="analysis-line" key={i}>
                    <span className="inline">
                      <time dateTime={new Date(line.time).toISOString()} title={when(line.time)}>
                        {clock(line.time, true)}
                      </time>
                      <Level value={line.level} />
                    </span>
                    <code>{line.message}</code>
                  </div>
                ))}
              </details>
            )}
            <div className="spread wrap">
              <small>
                {ai ? 'Modelin yorumunu kayıtlarla doğrulayın.' : 'Öneriler otomatik uygulanmaz.'}
              </small>
              <button className="link" onClick={analyze}>
                <RotateCw aria-hidden />
                Yeniden analiz et
              </button>
            </div>
          </div>
        )}
      </div>
      <span className="sr-only" aria-live="polite" aria-atomic="true">
        {busy ? 'Analiz sürüyor.' : result ? 'Analiz tamamlandı. ' + result.title : ''}
      </span>
    </section>
  )
}
