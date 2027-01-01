import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Check, Minus, Plus, Trash2 } from 'lucide-react'
import { api, message, useQuery, when, type Agent, type Source } from './api'
import { ErrorNote, Modal } from './ui'
import { kinds, routeTypes, type Channel, type Kind, type RouteRule, type RouteType } from './channels'
import './routing.css'

type Targets = {
  groups: { id: number; name: string }[]
  sources: (Pick<Source, 'id' | 'name' | 'kind'> & { agentId: number })[]
}
type Choices = Targets & { agents: Agent[] }
type DialogProps = {
  channel: Channel | 'preview'
  agents: Agent[]
  close: () => void
  saved: (msg: string) => void
}
const allTypes = Object.keys(routeTypes) as RouteType[]
const logTypes: RouteType[] = ['error', 'critical', 'custom']
function typesFor(kind?: Source['kind'] | 'agent'): RouteType[] {
  if (!kind) return allTypes
  if (kind === 'agent') return ['agent_offline', 'gpu_driver', 'disk_full']
  return [
    ...logTypes,
    kind === 'kubernetes' ? 'kubernetes' : kind === 'docker' ? 'container_down' : 'service_down',
  ]
}

function TargetFields({
  choices,
  agentId,
  sourceId,
  includeSource,
  preview,
  onChange,
}: {
  choices: Choices
  agentId?: number
  sourceId?: number
  includeSource: boolean
  preview?: boolean
  onChange: (agentId: number, sourceId?: number) => void
}) {
  const sources = choices.sources.filter((s) => s.agentId === agentId)
  return (
    <>
      <label className="field">
        Ajan
        <select
          className="notify-select"
          required
          value={agentId || ''}
          onChange={(e) => onChange(Number(e.target.value))}
        >
          <option value="" disabled>
            Ajan seçin
          </option>
          {!!agentId && !choices.agents.some((a) => a.id === agentId) && (
            <option disabled value={agentId}>
              Kaldırılmış ajan #{agentId}
            </option>
          )}
          {choices.agents.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
              {a.group && ' · ' + a.group}
            </option>
          ))}
        </select>
      </label>
      {includeSource && (
        <label className="field">
          Kaynak
          <select
            className="notify-select"
            required
            disabled={!agentId}
            value={sourceId ?? ''}
            onChange={(e) => onChange(agentId!, Number(e.target.value))}
          >
            <option disabled value="">
              {!agentId
                ? 'Önce ajan seçin'
                : !preview && !sources.length
                  ? 'Takip edilen kaynak yok'
                  : 'Kaynak seçin'}
            </option>
            {preview && <option value="0">Ajan bağlantısı veya GPU</option>}
            {!!sourceId && !sources.some((s) => s.id === sourceId) && (
              <option disabled value={sourceId}>
                Takip dışı kaynak #{sourceId}
              </option>
            )}
            {sources.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ·{' '}
                {s.kind === 'kubernetes'
                  ? 'Kubernetes'
                  : s.kind === 'docker'
                    ? 'Docker'
                    : s.kind === 'file'
                      ? 'Dosya'
                      : 'systemd'}{' '}
                #{s.id}
              </option>
            ))}
          </select>
        </label>
      )}
    </>
  )
}

const freshRule = (): RouteRule => ({ scope: 'agent', types: [] })
function complete(r: RouteRule, choices: Choices) {
  if (!r.types.length) return false
  if (r.scope === 'all') return true
  if (r.scope === 'group') return choices.groups.some((g) => g.id === r.groupId)
  if (!choices.agents.some((a) => a.id === r.agentId)) return false
  return (
    r.scope === 'agent' || choices.sources.some((s) => s.id === r.sourceId && s.agentId === r.agentId)
  )
}
function RuleFields({
  rule,
  index,
  choices,
  change,
  remove,
}: {
  rule: RouteRule
  index: number
  choices: Choices
  change: (rule: RouteRule) => void
  remove?: () => void
}) {
  const { scope, agentId, sourceId, groupId, types } = rule
  const source = choices.sources.find((s) => s.id === sourceId && s.agentId === agentId)
  const options = typesFor(source?.kind)
  return (
    <fieldset className="route-rule">
      <legend>{index + 1}. kural</legend>
      {remove && (
        <button
          type="button"
          className="link danger route-remove"
          aria-label={index + 1 + '. kuralı sil'}
          onClick={remove}
        >
          <Trash2 /> Sil
        </button>
      )}
      <label className="field">
        Kapsam
        <select
          className="notify-select route-scope"
          value={scope}
          onChange={(e) => change({ scope: e.target.value as RouteRule['scope'], types: [] })}
        >
          <option value="all">Tüm ajanlar</option>
          <option value="group">Müşteri grubu</option>
          <option value="agent">Tek ajan</option>
          <option value="source">Tek kaynak</option>
        </select>
      </label>
      {scope === 'group' && (
        <label className="field">
          Müşteri grubu
          <select
            className="notify-select"
            required
            value={groupId || ''}
            onChange={(e) => change({ ...rule, groupId: Number(e.target.value) })}
          >
            <option value="" disabled>
              {choices.groups.length ? 'Grup seçin' : 'Henüz grup yok'}
            </option>
            {choices.groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {(scope === 'agent' || scope === 'source') && (
        <TargetFields
          choices={choices}
          agentId={agentId}
          sourceId={sourceId}
          includeSource={scope === 'source'}
          onChange={(agentId, sourceId) =>
            change({ scope, agentId, sourceId, types: scope === 'source' ? [] : types })
          }
        />
      )}
      {scope === 'group' && !choices.groups.length && (
        <p className="route-caption">Önce Erişim yönetimi ekranında bir grup oluşturun.</p>
      )}
      {(scope === 'agent' || scope === 'source') && !choices.agents.length && (
        <p className="route-caption">Önce bir ajan ekleyin.</p>
      )}
      {scope === 'source' && !!sourceId && !source && (
        <p className="notice">
          Kaynak artık takip edilmiyor. Başka bir kaynak seçin veya kuralı kaldırın.
        </p>
      )}
      {(scope !== 'source' || source) && (
        <fieldset className="route-types">
          <legend>Alarm türleri</legend>
          <button
            type="button"
            className="link accent route-all"
            onClick={() => change({ ...rule, types: types.length === options.length ? [] : options })}
          >
            {types.length === options.length ? 'Seçimi temizle' : 'Tümünü seç'}
          </button>
          <div>
            {options.map((type) => (
              <label className="notify-check" key={type}>
                <input
                  type="checkbox"
                  checked={types.includes(type)}
                  onChange={(e) =>
                    change({
                      ...rule,
                      types: e.target.checked ? [...types, type] : types.filter((v) => v !== type),
                    })
                  }
                />
                {routeTypes[type]}
              </label>
            ))}
          </div>
          {!types.length && <p className="route-caption">En az bir alarm türü seçin.</p>}
        </fieldset>
      )}
    </fieldset>
  )
}

type Preview = {
  channels: {
    id: string
    name?: string
    kind: Kind
    matched: boolean
    enabled: boolean
    configured: boolean
  }[]
  muted: boolean
  pauseUntil: number
  locked: boolean
}

function PreviewResults({ result }: { result: Preview }) {
  const hold = result.locked
    ? 'Gönderim kilitli'
    : result.muted
      ? 'Kaynak sessizde'
      : result.pauseUntil
        ? 'Bakımda'
        : ''
  return (
    <div role="status" className="route-result">
      {result.channels.map((c) => {
        const reason = !c.configured ? 'Kurulmadı' : !c.enabled ? 'Kanal kapalı' : hold
        const sends = c.matched && !reason
        const Icon = sends ? Check : Minus
        return (
          <div className="route-result-row" key={c.id}>
            <span>
              {kinds[c.kind].name}
              {c.name ? ' · ' + c.name : ''}
            </span>
            <span className={'with-icon ' + (sends ? 'accent' : 'muted')}>
              <Icon size={16} />
              {!c.matched ? 'Kural dışı' : sends ? 'Gönderilir' : 'Eşleşti · ' + reason}
            </span>
          </div>
        )
      })}
      {!!result.pauseUntil && <p className="route-caption">Bakım bitişi {when(result.pauseUntil)}</p>}
    </div>
  )
}

function PreviewForm({ choices, close }: { choices: Choices; close: () => void }) {
  const [agent, setAgent] = useState<number>()
  const [source, setSource] = useState<number>()
  const [type, setType] = useState('')
  const [result, show] = useState<Preview>()
  const [error, report] = useState('')
  const [busy, wait] = useState(false)
  const options = typesFor(source === 0 ? 'agent' : choices.sources.find((s) => s.id === source)?.kind)
  async function preview(e: FormEvent) {
    e.preventDefault()
    if (busy) return
    wait(true)
    report('')
    show(undefined)
    try {
      show(
        await api<Preview>('notification-routing/preview', 'POST', {
          agentId: agent,
          sourceId: source,
          type,
        }),
      )
    } catch (err) {
      report(message(err))
    } finally {
      wait(false)
    }
  }
  return (
    <form className="routing-form" onSubmit={preview}>
      <p>
        Seçtiğiniz alarm şimdi açılsa hangi kanallara gider? Kayıtlı kurallar kullanılır. Mesaj
        gönderilmez.
      </p>
      <fieldset className="route-fields" disabled={busy}>
        <TargetFields
          choices={choices}
          agentId={agent}
          sourceId={source}
          includeSource
          preview
          onChange={(a, s) => {
            setAgent(a)
            setSource(s)
            setType('')
            show(undefined)
            report('')
          }}
        />
        <label className="field">
          Alarm türü
          <select
            className="notify-select"
            required
            value={type}
            disabled={source === undefined}
            onChange={(e) => {
              setType(e.target.value)
              show(undefined)
              report('')
            }}
          >
            <option disabled value="">
              Alarm türü seçin
            </option>
            {options.map((t) => (
              <option key={t} value={t}>
                {routeTypes[t]}
              </option>
            ))}
          </select>
        </label>
      </fieldset>
      {!choices.agents.length && <p className="notice">Denemek için önce bir ajan ekleyin.</p>}
      <ErrorNote text={error} />
      {result && <PreviewResults result={result} />}
      <div className="spread route-footer">
        <button type="button" className="link" onClick={close}>
          Vazgeç
        </button>
        <button className="primary" disabled={busy || !type}>
          {busy ? 'Hesaplanıyor…' : 'Sonucu göster'}
        </button>
      </div>
    </form>
  )
}

export function RoutingDialog({ channel, agents, close, saved }: DialogProps) {
  const { data, error } = useQuery<Targets>('notification-routing/targets', false)
  const initial = channel === 'preview' ? undefined : channel.routing
  const [filtered, filter] = useState(initial?.mode === 'filtered')
  const [confirm, agree] = useState(false)
  const [rules, change] = useState<RouteRule[]>(() =>
    initial?.rules.length ? initial.rules : [freshRule()],
  )
  const [failure, report] = useState('')
  const [busy, wait] = useState(false)
  const alert = useRef<HTMLDivElement>(null)
  const form = useRef<HTMLFormElement>(null)
  const focusRule = useRef<number>(null)
  useEffect(() => {
    if (failure) alert.current?.focus()
  }, [failure])
  useEffect(() => {
    if (focusRule.current !== null) {
      form.current?.querySelectorAll<HTMLSelectElement>('.route-scope')[focusRule.current]?.focus()
      focusRule.current = null
    }
  }, [rules])
  const name =
    channel === 'preview' ? '' : kinds[channel.kind].name + (channel.name ? ' · ' + channel.name : '')
  const choices = data && { ...data, agents: agents.filter((a) => !a.removedAt) }
  const reset = !filtered && initial?.mode === 'filtered'
  const ready = choices && (filtered ? rules.every((r) => complete(r, choices)) : reset && confirm)
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (channel === 'preview' || !ready || busy) return
    report('')
    wait(true)
    try {
      const result = await api<{ cancelled: number }>(
        'notifications/' + (channel.id ?? channel.kind) + '/routing',
        'PUT',
        {
          version: channel.routing.version,
          mode: filtered ? 'filtered' : 'all',
          rules: filtered ? rules : [],
        },
      )
      saved(
        name +
          ' yönlendirmesi kaydedildi.' +
          (result.cancelled ? ' Kapsam dışındaki ' + result.cancelled + ' gönderim iptal edildi.' : ''),
      )
    } catch (err) {
      report(message(err))
    } finally {
      wait(false)
    }
  }
  return (
    <Modal
      title={channel === 'preview' ? 'Yönlendirmeyi dene' : name + ' yönlendirmesi'}
      close={() => {
        if (!busy) close()
      }}
    >
      <ErrorNote text={error} />
      {!choices && !error && <p role="status">Hedefler yükleniyor…</p>}
      {choices &&
        (channel === 'preview' ? (
          <PreviewForm choices={choices} close={close} />
        ) : (
          <form className="routing-form" onSubmit={submit} ref={form}>
            {failure && (
              <div ref={alert} tabIndex={-1}>
                <ErrorNote text={failure} />
              </div>
            )}
            <label className="field">
              Gönderilecek alarmlar
              <select
                className="notify-select"
                value={filtered ? 'filtered' : 'all'}
                onChange={(e) => {
                  filter(e.target.value === 'filtered')
                  agree(false)
                  report('')
                }}
              >
                <option value="all">Tüm alarmlar</option>
                <option value="filtered">Yalnızca kurala uyanlar</option>
              </select>
            </label>
            {!channel.config.enabled && (
              <p className="route-caption">
                Kuralı şimdi kaydedebilirsiniz. Otomatik gönderim kanal açıldığında başlar.
              </p>
            )}
            {filtered ? (
              <>
                <p className="route-caption">
                  Bir kuralın eşleşmesi yeterlidir. Birden fazla kural eşleşse de aynı bildirim
                  tekrarlanmaz.
                </p>
                {rules.map((r, i) => (
                  <RuleFields
                    key={i}
                    choices={choices}
                    rule={r}
                    index={i}
                    change={(v) => {
                      report('')
                      change(rules.map((item, j) => (i === j ? v : item)))
                    }}
                    remove={
                      rules.length > 1
                        ? () => {
                            report('')
                            focusRule.current = Math.min(i, rules.length - 2)
                            change(rules.filter((_, j) => i !== j))
                          }
                        : undefined
                    }
                  />
                ))}
                {rules.length < 32 && (
                  <button
                    className="link accent"
                    type="button"
                    onClick={() => {
                      focusRule.current = rules.length
                      change([...rules, freshRule()])
                    }}
                  >
                    <Plus /> Kural ekle
                  </button>
                )}
                <p className="route-caption">
                  Kaydettiğinizde kapsam dışında kalan bekleyen gönderimler iptal edilir.
                </p>
              </>
            ) : reset ? (
              <label className="notify-check notice">
                <input
                  required
                  type="checkbox"
                  checked={confirm}
                  onChange={(e) => agree(e.target.checked)}
                />
                Kuralları kaldırıp tüm müşteri gruplarının ve grupsuz ajanların alarmlarına izin
                veriyorum.
              </label>
            ) : (
              <p>
                Bu kanal tüm ajanlardan alarm alabilir. Kapsamı daraltmak için yalnızca kurala uyan
                alarmları seçin.
              </p>
            )}
            <div className="spread route-footer">
              <button type="button" className="link" disabled={busy} onClick={close}>
                Vazgeç
              </button>
              <button className="primary" disabled={busy || !ready}>
                {busy ? 'Kaydediliyor…' : 'Kaydet'}
              </button>
            </div>
          </form>
        ))}
    </Modal>
  )
}
