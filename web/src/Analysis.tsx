import { useEffect, useId, useRef, useState } from 'react'
import { ChevronDown, ChevronUp, ScanSearch, RotateCw } from 'lucide-react'
import { api, clock, message, when } from './api'
import { ErrorNote, Level } from './ui'
import './analysis.css'

const reasons = {
  info: 'Bilinen bir hata bulunmadığı için model kullanılmadı.',
  demo: 'Demo örnek kayıtları kurallarla değerlendirir.',
  disabled: 'Bu merkezde yapay zekâ modeli etkin değil.',
  busy: 'Yerel model başka bir kaydı inceliyor.',
  timeout: 'Yerel model zamanında yanıt vermedi.',
  unavailable: 'Yerel modele ulaşılamadı.',
  invalid: 'Yerel modelin yanıtı doğrulanamadı.',
}
type Result = {
  engine: 'ai' | 'rules'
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
