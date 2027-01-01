import { useContext, useLayoutEffect, useRef, useState } from 'react'
import { Activity, Plus, Trash2, X, Play, ChevronDown } from 'lucide-react'
import {
  ApiError,
  Clock,
  api,
  message,
  type Condition,
  type Join,
  type RuleSet,
  type Source,
} from './api'
import { Modal, Level } from './ui'
import './rules.css'

type Item = Condition & { key: number }
type Group = { key: number; join: Join; conditions: Item[] }
type Draft = Omit<RuleSet, 'groups' | 'exclude'> & { groups: Group[]; exclude: Item[] }
type Problem = { field?: string; message: string }

let nextKey = 0
function newItem(value: Condition = { type: 'contains', value: '' }): Item {
  return { ...value, key: ++nextKey }
}
function draft(rules: RuleSet | null): Draft {
  return {
    normalize: rules?.normalize ?? false,
    multiline: rules?.multiline ?? false,
    excludeInferred: rules?.excludeInferred ?? false,
    mode: rules?.mode ?? 'extend',
    join: rules?.join ?? 'any',
    groups:
      rules?.groups.map((g) => ({
        key: ++nextKey,
        join: g.join,
        conditions: g.conditions.map(newItem),
      })) ?? [],
    exclude: rules?.exclude.map(newItem) ?? [],
  }
}
function serialize(value: Draft): RuleSet {
  const condition = ({ type, value }: Item) => ({ type, value })
  return {
    normalize: value.normalize,
    multiline: value.multiline,
    excludeInferred: value.excludeInferred,
    mode: value.mode,
    join: value.join,
    groups: value.groups.map((g) => ({ join: g.join, conditions: g.conditions.map(condition) })),
    exclude: value.exclude.map(condition),
  }
}
const levels = { info: 'Bilgi', warning: 'Uyarı', error: 'Hata', critical: 'Kritik' }
const decisions = {
  critical: 'Kritik alarm hemen açılır.',
  error: 'Hata alarmı hemen açılır.',
  threshold: 'Bu kayıt hata eşiğine sayılır. Alarm, belirlenen sayıya ulaşılınca açılır.',
  custom: 'Kural eşleşti. Özel alarm hemen açılır.',
  excluded: 'İstisna eşleşti. Kayıt arşivlenir, alarm açılmaz ve eşik artmaz.',
  filtered: 'Gruplar eşleşmedi. Kayıt yalnızca arşivlenir.',
  none: 'Ek kural eşleşmedi. Kayıt yalnızca arşivlenir.',
}
type Preview = { level: string; decision: keyof typeof decisions }

function JoinSelect({
  label,
  value,
  change,
}: {
  label: string
  value: Join
  change: (join: Join) => void
}) {
  return (
    <label className="select">
      <select aria-label={label} value={value} onChange={(e) => change(e.target.value as Join)}>
        <option value="all">Tümü (VE)</option>
        <option value="any">En az biri (VEYA)</option>
      </select>
      <ChevronDown size={14} aria-hidden="true" />
    </label>
  )
}

function ConditionRow({
  item,
  field,
  label,
  update,
  remove,
  problem,
}: {
  item: Item
  field: string
  label: string
  update: (item: Item) => void
  remove?: () => void
  problem?: Problem
}) {
  const invalid = problem?.field === field
  const props = {
    name: field,
    'aria-label': label + ' değeri',
    'aria-invalid': invalid,
    'aria-describedby': invalid ? 'rule-error' : undefined,
    value: item.value,
  }
  return (
    <div className="condition-row">
      <select
        className="rule-select"
        aria-label={label + ' türü'}
        value={item.type}
        onChange={(e) => {
          const type = e.target.value as Condition['type']
          update({
            ...item,
            type,
            value: type === 'level' ? 'warning' : item.type === 'level' ? '' : item.value,
          })
        }}
      >
        <option value="contains">Metin içerir</option>
        <option value="regex">Regex</option>
        {!field.startsWith('exclude-') && <option value="level">Seviye</option>}
      </select>
      {item.type === 'level' ? (
        <select
          className="rule-select"
          {...props}
          onChange={(e) => update({ ...item, value: e.target.value })}
        >
          {Object.entries(levels).map(([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
      ) : (
        <input
          {...props}
          className={item.type === 'regex' ? 'regexp' : ''}
          spellCheck={false}
          autoComplete="off"
          maxLength={256}
          placeholder={
            item.type === 'regex'
              ? 'Ör. status=5[0-9]{2}'
              : field.startsWith('exclude-')
                ? 'Ör. healthcheck'
                : 'Ör. checkout'
          }
          onChange={(e) => update({ ...item, value: e.target.value })}
        />
      )}
      {remove && (
        <button type="button" className="icon" aria-label={label + ' sil'} onClick={remove}>
          <X />
        </button>
      )}
    </div>
  )
}

function Conditions({
  rules,
  change,
  problem,
}: {
  rules: Draft
  change: (d: Draft, focus?: string) => void
  problem?: Problem
}) {
  const { groups, exclude } = rules
  function setGroup(i: number, group: Group, focus?: string) {
    change({ ...rules, groups: groups.map((g, n) => (i === n ? group : g)) }, focus)
  }
  return (
    <>
      <div className="rule-mode">
        <label className="field">
          Kural modu
          <select
            className="rule-select"
            name="mode"
            value={rules.mode}
            onChange={(e) => change({ ...rules, mode: e.target.value as Draft['mode'] })}
          >
            <option value="extend">Ek eşleşme</option>
            <option value="filter">Yalnızca eşleşenler</option>
          </select>
        </label>
        {groups.length > 1 && (
          <div className="field">
            Gruplar arası
            <JoinSelect
              label="Gruplar arası"
              value={rules.join}
              change={(join) => change({ ...rules, join })}
            />
          </div>
        )}
      </div>
      <p className="notify-hint">
        {rules.mode === 'filter'
          ? 'Seviyesi açıkça kritik olan kayıtlar her zaman alarm açar. Diğer kayıtlar gruplarla eşleşmelidir. Basit metin kuralı devre dışı kalır.'
          : 'Hata alarmları devam eder. Eşleşen bilgi ve uyarı kayıtları da alarm açar.'}
      </p>
      <div className="rule-group-list">
        {groups.map((group, i) => (
          <div key={group.key}>
            {i > 0 && <div className="group-join">{rules.join === 'all' ? 'VE' : 'VEYA'}</div>}
            <section className="rule-group" aria-label={i + 1 + '. grup'}>
              <div className="spread">
                <h3>{i + 1}. grup</h3>
                <JoinSelect
                  label={i + 1 + '. grup bağlantısı'}
                  value={group.join}
                  change={(join) => setGroup(i, { ...group, join })}
                />
                <button
                  type="button"
                  className="icon"
                  aria-label={i + 1 + '. grubu sil'}
                  onClick={() =>
                    change({ ...rules, groups: groups.filter((g) => g.key !== group.key) }, 'add-group')
                  }
                >
                  <Trash2 />
                </button>
              </div>
              {group.conditions.map((item, j) => (
                <ConditionRow
                  key={item.key}
                  item={item}
                  field={'group-' + i + '-' + j}
                  label={i + 1 + '. grup, ' + (j + 1) + '. koşul'}
                  problem={problem}
                  update={(v) =>
                    setGroup(i, {
                      ...group,
                      conditions: group.conditions.map((c) => (c.key === item.key ? v : c)),
                    })
                  }
                  remove={
                    group.conditions.length > 1
                      ? () =>
                          setGroup(
                            i,
                            { ...group, conditions: group.conditions.filter((c) => c.key !== item.key) },
                            'group-' + i + '-' + Math.max(0, j - 1),
                          )
                      : undefined
                  }
                />
              ))}
              {group.conditions.length < 6 && (
                <button
                  type="button"
                  className="link"
                  onClick={() =>
                    setGroup(
                      i,
                      { ...group, conditions: [...group.conditions, newItem()] },
                      'group-' + i + '-' + group.conditions.length,
                    )
                  }
                >
                  <Plus /> Koşul ekle
                </button>
              )}
            </section>
          </div>
        ))}
        {groups.length < 6 && (
          <button
            name="add-group"
            type="button"
            className="secondary"
            onClick={() =>
              change(
                {
                  ...rules,
                  groups: [...groups, { key: ++nextKey, join: 'all', conditions: [newItem()] }],
                },
                'group-' + groups.length + '-0',
              )
            }
          >
            <Plus /> Grup ekle
          </button>
        )}
      </div>
      <section className="rule-exceptions">
        <h3>Hariç tut</h3>
        <p>
          Eşleşenler arşivde kalır, eşiğe sayılmaz. Seviyesi açıkça kritik olan kayıtlar her zaman alarm
          açar.
        </p>
        <label className="notify-check">
          <input
            type="checkbox"
            checked={!!rules.excludeInferred}
            onChange={(e) => change({ ...rules, excludeInferred: e.target.checked })}
          />
          Kritik seviyesi mesajdan çıkarılan kayıtlara da istisnaları uygula
        </label>
        {exclude.map((item, i) => (
          <ConditionRow
            key={item.key}
            item={item}
            field={'exclude-' + i}
            label={i + 1 + '. istisna'}
            problem={problem}
            update={(v) =>
              change({ ...rules, exclude: exclude.map((c) => (c.key === item.key ? v : c)) })
            }
            remove={() =>
              change({ ...rules, exclude: exclude.filter((c) => c.key !== item.key) }, 'add-exception')
            }
          />
        ))}
        {exclude.length < 8 && (
          <button
            name="add-exception"
            type="button"
            className="link"
            onClick={() =>
              change({ ...rules, exclude: [...exclude, newItem()] }, 'exclude-' + exclude.length)
            }
          >
            <Plus /> İstisna ekle
          </button>
        )}
      </section>
      <p className="notify-hint">
        Metin araması harf büyüklüğünü yok sayar. Regex için aynı etkiyi <code>(?i)</code> ile elde
        edebilirsiniz.
      </p>
    </>
  )
}

function General({ source, filter, problem }: { source: Source; filter: boolean; problem?: Problem }) {
  return (
    <>
      <div className="notify-pair">
        <label className="field">
          Hata eşiği
          <input
            name="threshold"
            type="number"
            min={1}
            max={1000}
            defaultValue={source.policy.threshold}
            required
          />
        </label>
        <label className="field">
          Süre (dk)
          <input
            name="window"
            type="number"
            min={1}
            max={1440}
            defaultValue={source.policy.windowMinutes}
            required
          />
        </label>
      </div>
      <p className="notify-hint">
        1 her farklı hatada alarm açar. Daha yüksek bir eşik, süre içinde gelen hataları birlikte sayar.
        Kritik kayıtlar beklemez.
      </p>
      <label className="field">
        Mesajda geçen ifade
        <input
          name="rule"
          defaultValue={source.rule}
          maxLength={200}
          readOnly={filter}
          aria-invalid={problem?.field === 'rule'}
          aria-describedby={problem?.field === 'rule' ? 'rule-error' : undefined}
          placeholder="Ör. connection refused"
        />
      </label>
      <p className="notify-hint">
        {filter
          ? 'Yalnızca eşleşenler modunda bu ifade saklanır ve kullanılmaz.'
          : 'Bu ifade bilgi ve uyarılarda da alarm açar. Regex ve istisnalar için Koşullar bölümünü açın.'}
      </p>
      <div className="notify-pair">
        <label className="field">
          Hatırlatma (dk)
          <input
            name="repeat"
            type="number"
            min={0}
            max={1440}
            defaultValue={source.policy.repeatMinutes}
            required
          />
        </label>
        <label className="field">
          Otomatik kapanma (dk)
          <input
            name="quiet"
            type="number"
            min={0}
            max={1440}
            defaultValue={source.policy.quietMinutes}
            required
          />
        </label>
      </div>
      <p className="notify-hint">
        Süre dolduktan sonraki ilk tekrar hatırlatma gönderir. Hata tekrarlanmazsa alarm kapanır. 0
        ilgili özelliği kapatır.
      </p>
      <div>
        <label className="notify-check">
          <input
            type="checkbox"
            role="switch"
            name="healthEnabled"
            defaultChecked={source.healthEnabled}
          />
          {source.kube
            ? 'Kubernetes sağlık alarmlarını aç'
            : source.kind === 'docker'
              ? 'Konteyner durduğunda alarm aç'
              : source.kind === 'file'
                ? 'Dosya okunamadığında alarm aç'
                : 'Servis durduğunda alarm aç'}
        </label>
        <label className="notify-check">
          <input type="checkbox" name="muted" defaultChecked={source.policy.muted} />
          Bu kaynağın dış bildirimlerini sessize al
        </label>
      </div>
      {source.kubePolicy ? (
        <>
          <div className="notify-pair">
            <label className="field">
              Bekleme süresi (sn)
              <input
                type="number"
                required
                min={0}
                max={86400}
                defaultValue={source.kubePolicy.delaySeconds}
                name="kubeDelay"
              />
            </label>
            {source.kube?.kind !== 'Node' && (
              <label className="field">
                Yeniden başlatma / 5 dk
                <input
                  type="number"
                  required
                  min={1}
                  max={1000}
                  defaultValue={source.kubePolicy.restartLimit}
                  name="kubeRestarts"
                />
              </label>
            )}
          </div>
          <p className="notify-hint">
            Bekleme süresi hazır olmayan düğüm, Pending, eksik replika ve kaybolan kaynak için
            geçerlidir. 0 ilk kontrolde alarm açar. Diğer hatalar ve tek konteynerin yeniden başlatma
            eşiği hemen değerlendirilir.
          </p>
        </>
      ) : (
        <p className="notify-hint">
          İki ardışık kontrolde kesinti görülürse sağlık alarmı açılır. Log koşulları sağlık takibini
          etkilemez.
        </p>
      )}
    </>
  )
}

const sections = { general: 'Genel', conditions: 'Koşullar', preview: 'Kuralı dene' } as const
type Section = keyof typeof sections
export function RuleEditor({ source, close }: { source: Source; close: () => void }) {
  const { reload } = useContext(Clock)
  const ref = useRef<HTMLFormElement>(null)
  const [section, setSection] = useState<Section>('general')
  const [rules, setRules] = useState(() => draft(source.rules))
  const [problem, report] = useState<Problem>()
  const [preview, show] = useState<Preview>()
  const [busy, wait] = useState(false)
  const focus = useRef('')
  const count = rules.groups.reduce((n, g) => n + g.conditions.length, rules.exclude.length)
  useLayoutEffect(() => {
    const body = ref.current?.querySelector('.rule-body')
    if (body) body.scrollTop = 0
  }, [section])
  useLayoutEffect(() => {
    if (preview) {
      ref.current?.querySelector<HTMLButtonElement>('[name="try-rule"]')?.focus({ preventScroll: true })
      ref.current?.querySelector('.rule-verdict')?.scrollIntoView({ block: 'nearest' })
    }
  }, [preview])
  useLayoutEffect(() => {
    const form = ref.current
    if (!form) return
    const field = focus.current || problem?.field
    focus.current = ''
    const control = field && form.elements.namedItem(field)
    if (control instanceof HTMLElement) control.focus()
    else if (problem) form.querySelector<HTMLElement>('#rule-error')?.focus()
  }, [problem, rules])
  function reset() {
    report(undefined)
    show(undefined)
  }
  async function submit(test: boolean) {
    const form = ref.current
    if (!form || busy || !form.reportValidity()) return
    const values = new FormData(form)
    const payload = {
      rule: String(values.get('rule')),
      rules: serialize(rules),
      policy: {
        threshold: Number(values.get('threshold')),
        windowMinutes: Number(values.get('window')),
        repeatMinutes: Number(values.get('repeat')),
        quietMinutes: Number(values.get('quiet')),
        muted: values.has('muted'),
      },
    }
    reset()
    wait(true)
    try {
      if (test) {
        const result = await api<Preview>('rules/preview', 'POST', {
          ...payload,
          level: values.get('level'),
          message: values.get('message'),
        })
        show(result)
      } else {
        await api('sources/' + source.id, 'PATCH', {
          ...payload,
          healthEnabled: values.has('healthEnabled'),
          kubePolicy: source.kubePolicy && {
            delaySeconds: Number(values.get('kubeDelay')),
            restartLimit: Number(values.get('kubeRestarts') ?? source.kubePolicy.restartLimit),
          },
        })
        reload()
        if (ref.current) close()
      }
    } catch (e) {
      const field = e instanceof ApiError ? e.field : undefined
      if (field)
        setSection(field === 'rule' ? 'general' : field === 'message' ? 'preview' : 'conditions')
      report({ field, message: message(e) })
    } finally {
      wait(false)
    }
  }
  return (
    <Modal title="Alarm kuralı" close={close}>
      <form
        ref={ref}
        className="rule-editor"
        onChange={reset}
        onSubmit={(e) => {
          e.preventDefault()
          void submit(false)
        }}
      >
        <div className="rule-heading">
          <h3 className="with-icon">
            <Activity aria-hidden="true" />
            {source.name}
          </h3>
          <div role="group" aria-label="Kural bölümleri" className="tabs">
            {(Object.keys(sections) as Section[]).map((key) => (
              <button
                type="button"
                key={key}
                disabled={busy}
                aria-pressed={section === key}
                onClick={() => {
                  if (ref.current?.reportValidity()) {
                    report(undefined)
                    setSection(key)
                  }
                }}
              >
                {sections[key]}
                {key === 'conditions' && count > 0 && <span>{count}</span>}
              </button>
            ))}
          </div>
        </div>
        {problem && (
          <p id="rule-error" tabIndex={-1} role="alert" className="error-note">
            {problem.message}
          </p>
        )}
        <fieldset className="rule-body" disabled={busy}>
          <div className="rule-section" hidden={section !== 'general'}>
            <General source={source} filter={rules.mode === 'filter'} problem={problem} />
            <label className="notify-check">
              <input
                type="checkbox"
                checked={!!rules.normalize}
                onChange={(e) => {
                  reset()
                  setRules({ ...rules, normalize: e.target.checked })
                }}
              />
              Benzer hataları grupla
            </label>
            <p className="rule-description">
              Sayı, zaman ve kimlik farklarını yok sayar. HTTP durum kodları ayrı kalır. Mevcut açık
              alarmlar birleştirilmez.
            </p>
            <label className="notify-check">
              <input
                type="checkbox"
                checked={!!rules.multiline}
                onChange={(e) => {
                  reset()
                  setRules({ ...rules, multiline: e.target.checked })
                }}
              />
              Devam satırlarını birleştir
            </label>
            <p className="rule-description">
              Yeni ajan aynı okuma aralığındaki girintili satırları ve hata izlerini tek kayıt olarak
              gönderir.
            </p>
          </div>
          <div className="rule-section" hidden={section !== 'conditions'}>
            <Conditions
              rules={rules}
              problem={problem}
              change={(d, target) => {
                reset()
                focus.current = target || ''
                setRules(d)
              }}
            />
          </div>
          <div className="rule-section" hidden={section !== 'preview'}>
            <p className="rule-description">
              Taslağınızı tek bir örnekle sınayın. Örnek arşive yazılmaz, alarm açılmaz ve bildirim
              gönderilmez.
            </p>
            <label className="field">
              Örnek seviyesi
              <select className="rule-select" name="level" defaultValue="">
                <option value="">Otomatik algıla</option>
                {Object.entries(levels).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              Örnek log
              <textarea
                name="message"
                aria-invalid={problem?.field === 'message'}
                aria-describedby={problem?.field === 'message' ? 'rule-error' : undefined}
                rows={4}
                maxLength={16384}
                placeholder="POST /checkout status=503"
                spellCheck={false}
              />
            </label>
            <button
              type="button"
              name="try-rule"
              className="secondary"
              onClick={() => void submit(true)}
            >
              <Play />
              Örneği dene
            </button>
            <div role="status" aria-atomic="true">
              {preview && (
                <div className="rule-verdict">
                  <Level value={preview.level} />
                  <p>{decisions[preview.decision]}</p>
                </div>
              )}
            </div>
          </div>
        </fieldset>
        <div className="spread wrap rule-actions">
          <a className="link" href="#notifications">
            Bildirim kanalları
          </a>
          <button className="primary" type="submit" disabled={busy}>
            Kaydet
          </button>
        </div>
      </form>
    </Modal>
  )
}
