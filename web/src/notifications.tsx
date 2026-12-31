import { useContext, useState, type FormEvent } from 'react'
import { Bell, Check, CircleAlert, Clock3, ListFilter, Radio, Send, Waypoints, X } from 'lucide-react'
import { api, message, when, Clock, useQuery, healthKinds, type Agent, type Alarm } from './api'
import { ErrorNote, Modal } from './ui'
import './notifications.css'
import { MaintenanceWindows } from './MaintenanceWindows'
import { kinds, type Channel, type Kind } from './channels'
import { RoutingDialog } from './Routing'

const events = {
  opened: 'Alarm açıldı',
  reminder: 'Hatırlatma',
  resolved: 'Elle kapatıldı',
  recovered: 'Otomatik kapandı',
  test: 'Test bildirimi',
}
const states = {
  pending: { name: 'Bekliyor', icon: Clock3 },
  sent: { name: 'Gönderildi', icon: Check },
  failed: { name: 'Başarısız', icon: CircleAlert },
  cancelled: { name: 'İptal edildi', icon: X },
}
type Delivery = {
  name?: string
  pauseUntil?: number
  id: number
  kind: Kind
  alarmId: number
  category: Alarm['category'] | ''
  event: keyof typeof events
  attempts: number
  state: keyof typeof states
  source: string
  agent: string
  error: string
  created: number
  next: number
}
type Overview = { channels: Channel[]; history: Delivery[] }

function EditChannel({
  channel,
  close,
  saved,
}: {
  channel: Channel
  close: () => void
  saved: (msg: string) => void
}) {
  const { kind, configured, config } = channel
  const name = kinds[kind].name + (channel.name ? ' · ' + channel.name : '')
  const [busy, wait] = useState(false)
  const [remove, ask] = useState(false)
  const [error, report] = useState('')
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const text = (k: string) => String(form.get(k) ?? '')
    const enabled = form.has('enabled')
    const body =
      kind === 'telegram'
        ? { chat: text('chat').trim(), token: text('token').trim() }
        : kind === 'webhook'
          ? {
              url: text('url').trim(),
              signingKey: text('signingKey'),
              clearSigningKey: form.has('clearSigningKey'),
            }
          : {
              host: text('host').trim(),
              port: Number(text('port')),
              mode: text('mode'),
              username: text('username').trim(),
              password: text('password'),
              from: text('from').trim(),
              to: text('to').trim(),
            }
    wait(true)
    report('')
    try {
      if (channel.adding) {
        await api('notifications/targets', 'POST', {
          name: text('name').trim(),
          kind,
          config: { ...body, enabled },
        })
        saved('Hedef kaydedildi. Alarm göndermek için yönlendirme kuralı tanımlayın.')
        return
      }
      await api(
        'notifications/' + (channel.id ?? kind),
        remove ? 'DELETE' : 'PUT',
        remove ? undefined : { ...body, enabled },
      )
      saved(
        name +
          (remove
            ? ' ayarları kaldırıldı.'
            : enabled
              ? ' bildirimleri açık.'
              : ' kaydedildi. Otomatik gönderim kapalı.'),
      )
    } catch (err) {
      report(message(err))
    } finally {
      wait(false)
    }
  }
  return (
    <Modal title={name + ' ayarları'} close={close}>
      <form onSubmit={submit}>
        {remove ? (
          <p>
            Bu kanalın kayıtlı bağlantı bilgileri silinecek ve sıradaki bildirimleri iptal edilecek.
            {channel.name
              ? 'Hedefin yönlendirme kuralları kaldırılır. Gönderim geçmişi saklanır.'
              : 'Gönderim geçmişi ve yönlendirme kuralları saklanır.'}
          </p>
        ) : (
          <>
            {channel.adding && (
              <>
                <label className="field">
                  Hedef adı
                  <input required maxLength={48} name="name" placeholder="Ör. Ankara operasyon" />
                </label>
                <p className="notify-hint">
                  Yeni hedefe yalnızca yönlendirme kuralı tanımladıktan sonra alarm gönderilir.
                </p>
              </>
            )}
            {kind === 'telegram' ? (
              <>
                <label className="field">
                  Bot anahtarı
                  <input
                    name="token"
                    type="password"
                    autoComplete="new-password"
                    required={!configured}
                    placeholder={configured ? 'Değiştirmek için yazın' : 'BotFather anahtarı'}
                  />
                </label>
                <label className="field">
                  Sohbet kimliği
                  <input
                    name="chat"
                    autoComplete="off"
                    defaultValue={config.chat}
                    required
                    placeholder="-1001234567890 veya @kanal"
                  />
                </label>
                <p className="notify-hint">
                  Özel sohbet için önce botu başlatın. Grup veya kanal için bota mesaj gönderme yetkisi
                  verin.
                </p>
              </>
            ) : kind === 'webhook' ? (
              <>
                <label className="field">
                  Webhook adresi
                  <input
                    name="url"
                    type="password"
                    autoComplete="new-password"
                    required={!configured}
                    placeholder={configured ? 'Değiştirmek için yazın' : 'https://…'}
                  />
                </label>
                <label className="field">
                  İmza anahtarı (isteğe bağlı)
                  <input
                    type="password"
                    name="signingKey"
                    minLength={32}
                    autoComplete="new-password"
                    placeholder={config.signed ? 'Kayıtlı anahtarı koru' : 'En az 32 karakter'}
                  />
                </label>
                {config.signed && (
                  <label className="notify-check">
                    <input type="checkbox" name="clearSigningKey" /> İmzalamayı kapat ve anahtarı kaldır
                  </label>
                )}
                <p className="notify-hint">
                  HTTPS üzerinden JSON gönderilir.{' '}
                  {configured ? 'Kayıtlı hedef ' + channel.destination + '. ' : ''}Adresin gizli bölümü
                  tekrar gösterilmez.
                </p>
              </>
            ) : (
              <>
                <label className="field">
                  SMTP sunucusu
                  <input
                    name="host"
                    required
                    defaultValue={config.host}
                    placeholder="smtp.example.org"
                    autoComplete="off"
                  />
                </label>
                <div className="notify-pair">
                  <label className="field">
                    Port
                    <input
                      type="number"
                      name="port"
                      min={1}
                      max={65535}
                      required
                      defaultValue={config.port ?? 587}
                    />
                  </label>
                  <label className="field">
                    Bağlantı
                    <select
                      className="notify-select"
                      name="mode"
                      defaultValue={config.mode ?? 'starttls'}
                    >
                      <option value="starttls">STARTTLS</option>
                      <option value="tls">TLS</option>
                    </select>
                  </label>
                </div>
                <label className="field">
                  SMTP kullanıcı adı
                  <input name="username" autoComplete="off" defaultValue={config.username} />
                </label>
                <label className="field">
                  SMTP parolası
                  <input
                    name="password"
                    type="password"
                    autoComplete="new-password"
                    placeholder={configured ? 'Değiştirmek için yazın' : 'Uygulama parolası'}
                  />
                </label>
                <div className="notify-pair">
                  <label className="field">
                    Gönderen
                    <input type="email" name="from" required defaultValue={config.from} />
                  </label>
                  <label className="field">
                    Alıcı
                    <input type="email" name="to" required defaultValue={config.to} />
                  </label>
                </div>
              </>
            )}
            <label className="notify-check">
              <input type="checkbox" name="enabled" defaultChecked={config.enabled} />
              Otomatik bildirimleri aç
            </label>
            <p className="notify-hint">
              {channel.routing.mode === 'filtered'
                ? 'Yalnızca yönlendirme kurallarına uyan alarmlar gönderilir. '
                : 'Otomatik gönderim tüm ajanları ve müşteri gruplarını kapsar. '}
              Kapalıyken de test gönderebilirsiniz.{' '}
              {configured ? 'Ayar değişikliği bekleyen gönderimleri iptal eder.' : ''}
            </p>
          </>
        )}
        <ErrorNote text={error} />
        <div className="spread wrap">
          {remove ? (
            <button className="secondary" disabled={busy} type="button" onClick={() => ask(false)}>
              Geri
            </button>
          ) : configured ? (
            <button
              type="button"
              className="link danger"
              disabled={busy}
              onClick={() => {
                report('')
                ask(true)
              }}
            >
              Kanalı kaldır
            </button>
          ) : (
            <button type="button" className="link" onClick={close}>
              Vazgeç
            </button>
          )}
          <button className="primary" disabled={busy}>
            {remove ? 'Kaldırmayı onayla' : 'Kaydet'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

function DeliveryRow({ row }: { row: Delivery }) {
  const status = row.pauseUntil ? { name: 'Bakımda', icon: Clock3 } : states[row.state]
  return (
    <li className="delivery-row">
      <div>
        <b>{events[row.event]}</b>
        {row.alarmId > 0 && <span className="muted"> #{row.alarmId}</span>}
        <small>
          {row.alarmId
            ? [
                row.agent,
                row.source,
                row.category && row.category !== 'log' && healthKinds[row.category],
              ]
                .filter(Boolean)
                .join(' · ')
            : 'Kanal bağlantı testi'}
        </small>
      </div>
      <span>
        {kinds[row.kind].name}
        {row.name ? ' · ' + row.name : ''}
      </span>
      <time dateTime={new Date(row.created).toISOString()}>{when(row.created)}</time>
      <div>
        <span className={'with-icon delivery-' + row.state}>
          <status.icon />
          {status.name}
        </span>
        {row.error && <small>{row.error}</small>}
        {!!row.pauseUntil && <small>Bakım bitişi {when(row.pauseUntil)}</small>}
        {!row.pauseUntil && row.state === 'pending' && row.attempts > 0 && (
          <small>Sonraki deneme {when(row.next)}</small>
        )}
      </div>
    </li>
  )
}

export function Notifications({ demo, url, agents }: { demo: boolean; url: string; agents: Agent[] }) {
  const { reload } = useContext(Clock)
  const { data, error } = useQuery<Overview>(demo ? '' : 'notifications')
  const [editing, edit] = useState<Channel>()
  const [newKind, setKind] = useState<Kind>('telegram')
  const [routing, route] = useState<Channel | 'preview'>()
  const [busy, wait] = useState<Kind>()
  const [feedback, info] = useState('')
  const [testId, setTestId] = useState<number>()
  const result = data?.history.find((row) => row.id === testId)
  const [failure, report] = useState('')
  async function test(item: Channel) {
    const kind = item.kind
    report('')
    wait(kind)
    info('')
    setTestId(undefined)
    try {
      const queued = await api<{ id: number }>(
        'notifications/' + (item.id ?? kind) + '/test',
        'POST',
        {},
      )
      setTestId(queued.id)
      info(kinds[kind].name + ' testi sıraya alındı.')
      reload()
    } catch (err) {
      report(message(err))
    } finally {
      wait(undefined)
    }
  }
  const list = data?.channels ?? []
  const count = list.filter((c) => c.config.enabled).length
  return (
    <>
      {demo && (
        <p className="notice">
          Demo modunda gerçek kanallar kapalı.{' '}
          {url && (
            <a className="accent" href={url + '/#notifications'}>
              Yönetici panelini aç
            </a>
          )}
        </p>
      )}
      <ErrorNote text={error} retry={reload} />
      <section className="panel channel-list">
        <div className="channel-head">
          <div className="spread wrap">
            <h2>Bildirim kanalları</h2>
            {data && (
              <span className="muted">
                {count} / {list.length} etkin
              </span>
            )}
          </div>
          <p>
            Alarmların açılışını ve kapanışını iletin. Mesajda ajan, kaynak ve tekrar sayısı yer alır.
            Ham loglar merkezde kalır.
          </p>
        </div>
        {!demo && !data && !error && <p className="empty">Kanallar yükleniyor…</p>}
        {(list.length
          ? list.map((item) => ({ kind: item.kind, item }))
          : (Object.keys(kinds) as Kind[]).map((kind) => ({ kind, item: undefined }))
        ).map(({ kind, item }) => {
          const { icon: Icon, detail } = kinds[kind]
          const name = kinds[kind].name + (item?.name ? ' · ' + item.name : '')
          return (
            <div key={item?.id ?? kind} className="channel-row">
              <div className="channel-name">
                <Icon />
                <div>
                  <h3>{name}</h3>
                  <small>{item?.destination || detail}</small>
                </div>
              </div>
              <span className={'status ' + (item?.config.enabled ? 'online' : '')}>
                <i />
                {item?.name && item.routing.mode === 'filtered' && !item.routing.rules.length
                  ? 'Kural bekliyor'
                  : item?.config.enabled
                    ? 'Açık'
                    : item?.configured
                      ? 'Kapalı'
                      : 'Kurulmadı'}
              </span>
              <div className="channel-actions">
                {item && (
                  <button
                    className={'link route-link' + (item.routing.mode === 'filtered' ? ' accent' : '')}
                    disabled={!!busy || !!error}
                    onClick={() => {
                      info('')
                      setTestId(undefined)
                      report('')
                      route(item)
                    }}
                    aria-label={
                      (item.routing.mode === 'filtered'
                        ? item.routing.rules.length + ' kural'
                        : 'Yönlendirme') +
                      ' · ' +
                      name +
                      ' yönlendirme'
                    }
                  >
                    <ListFilter />
                    {item.routing.mode === 'filtered'
                      ? item.routing.rules.length + ' kural'
                      : 'Yönlendirme'}
                  </button>
                )}
                {item?.configured && (
                  <button
                    className="link"
                    disabled={!!busy}
                    onClick={() => test(item)}
                    aria-label={'Test gönder · ' + name}
                  >
                    <Send />
                    Test gönder
                  </button>
                )}
                <button
                  className="secondary"
                  disabled={!item || !!busy}
                  onClick={() => {
                    info('')
                    setTestId(undefined)
                    report('')
                    edit(item)
                  }}
                  aria-label={(item?.configured ? 'Düzenle' : 'Bağla') + ' · ' + name + ' ayarları'}
                >
                  {item?.configured ? 'Düzenle' : 'Bağla'}
                </button>
              </div>
            </div>
          )
        })}
        {data && !demo && (
          <div className="channel-help inline wrap">
            <label className="inline">
              Yeni hedef türü{' '}
              <select
                className="rule-select"
                value={newKind}
                onChange={(e) => setKind(e.target.value as Kind)}
              >
                {(Object.keys(kinds) as Kind[]).map((k) => (
                  <option key={k} value={k}>
                    {kinds[k].name}
                  </option>
                ))}
              </select>
            </label>
            <button
              className="secondary"
              disabled={!!busy}
              onClick={() => {
                setTestId(undefined)
                info('')
                edit({
                  kind: newKind,
                  adding: true,
                  configured: false,
                  config: { enabled: false },
                  routing: { mode: 'filtered', rules: [], version: 1 },
                })
              }}
            >
              Hedef ekle
            </button>
          </div>
        )}
        <div className="channel-help">
          <a className="link" href="#agents">
            <Radio />
            Kaynak kurallarını düzenle
          </a>
          <span>Eşik ve hatırlatma sürelerini ajan ekranından ayarlayın.</span>
          {!demo && (
            <button
              className="link route-preview-open"
              disabled={!data || !!error || !!busy}
              onClick={() => route('preview')}
            >
              <Waypoints />
              Yönlendirmeyi dene
            </button>
          )}
        </div>
      </section>
      <ErrorNote text={failure} />
      {feedback && (
        <p role="status" className={result?.state === 'failed' ? 'danger' : 'accent'}>
          {result && result.state !== 'pending'
            ? kinds[result.kind].name +
              (result.name ? ' · ' + result.name : '') +
              ' testi · ' +
              states[result.state].name
            : feedback}
        </p>
      )}
      {!demo && <MaintenanceWindows agents={agents} />}
      <section className="panel delivery-log">
        <div className="channel-head spread wrap">
          <h2>Gönderim geçmişi</h2>
          <span className="muted">Son 50 gönderim</span>
        </div>
        {data?.history.length ? (
          <ul>
            {data.history.map((row) => (
              <DeliveryRow key={row.id} row={row} />
            ))}
          </ul>
        ) : (
          <div className="delivery-none">
            <Bell size={22} />
            <span>Henüz gönderim yok</span>
            <small>Bir kanal bağlayıp test gönderdiğinizde sonuç burada görünür.</small>
          </div>
        )}
      </section>
      {routing && (
        <RoutingDialog
          channel={routing}
          agents={agents}
          close={() => route(undefined)}
          saved={(msg) => {
            route(undefined)
            info(msg)
            reload()
          }}
        />
      )}
      {editing && (
        <EditChannel
          channel={editing}
          close={() => edit(undefined)}
          saved={(msg) => {
            edit(undefined)
            info(msg)
            reload()
          }}
        />
      )}
    </>
  )
}
