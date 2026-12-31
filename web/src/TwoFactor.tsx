import { useState, type FormEvent } from 'react'
import { api, message, useQuery } from './api'
import { ErrorNote, Modal, CopyButton } from './ui'

export function TwoFactor({ close }: { close: () => void }) {
  const { data, error } = useQuery<{ enabled: boolean }>('session/mfa', false)
  const [current, setCurrent] = useState('')
  const [key, setKey] = useState('')
  const [code, setCode] = useState('')
  const [recovery, save] = useState('')
  const [busy, wait] = useState(false)
  const [failure, report] = useState('')
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!data || busy) return
    wait(true)
    report('')
    try {
      if (!data.enabled && !key) {
        const enrollment = await api<{ secret: string }>('session/mfa/setup', 'POST', { current })
        setKey(enrollment.secret)
        return
      }
      const changed = await api<{ recovery: string }>('session/mfa', 'PUT', {
        enabled: !data.enabled,
        code,
        current,
      })
      setCurrent('')
      setKey('')
      setCode('')
      if (changed.recovery) save(changed.recovery)
      else close()
    } catch (e) {
      report(message(e))
    } finally {
      wait(false)
    }
  }
  return (
    <Modal title="İki adımlı doğrulama" close={close}>
      <ErrorNote text={error || failure} />
      {recovery ? (
        <div className="factor-setup">
          <h3>Tek kullanımlık kurtarma kodu</h3>
          <p>Doğrulama açıldı. Kodu şimdi güvenli bir yere kaydedin. Tekrar gösterilmeyecek.</p>
          <code>{recovery}</code>
          <CopyButton text={recovery} />
          <p>
            Telefonunuza erişemezseniz girişte parolanızla birlikte bu kodu kullanın. Kurtarma, iki
            adımlı doğrulamayı kapatır.
          </p>
          <button className="primary" onClick={close}>
            Kodu kaydettim
          </button>
        </div>
      ) : (
        data && (
          <form onSubmit={submit} className="factor-setup">
            <p>
              {data.enabled
                ? 'Doğrulama açık. Kapatmak için parolanızı ve uygulamadaki yeni kodu girin.'
                : 'Parolanızdan sonra doğrulama uygulamanızda üretilen altı haneli kodla giriş yapabilirsiniz.'}
            </p>
            <label className="field">
              Mevcut parola
              <input
                type="password"
                required
                autoComplete="current-password"
                value={current}
                onChange={(e) => setCurrent(e.target.value)}
              />
            </label>
            {key && (
              <>
                <p>
                  Uygulamanızda Logscope için zamana dayalı yeni bir hesap ekleyin. Aşağıdaki anahtarı
                  girin ve beş dakika içinde doğrulayın.
                </p>
                <code>{key}</code>
                <CopyButton text={key} />
              </>
            )}
            {(key || data.enabled) && (
              <label className="field">
                Uygulama kodu
                <input
                  required
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  pattern="[0-9]{6}"
                  maxLength={6}
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                />
              </label>
            )}
            <p>Doğrulama ayarı değiştiğinde diğer oturumlarınız kapatılır.</p>
            <button className="primary" disabled={busy}>
              {data.enabled ? 'Doğrulamayı kapat' : key ? 'Doğrula ve aç' : 'Kurulumu başlat'}
            </button>
          </form>
        )
      )}
    </Modal>
  )
}
