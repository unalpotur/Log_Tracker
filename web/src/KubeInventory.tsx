import { useState, type ReactNode } from 'react'
import { ChevronDown, ChevronRight, Layers, Network, ScrollText, Server } from 'lucide-react'
import { missing } from './Kubernetes'
import { num, size, relative, type Agent, type Source } from './api'
import { Filter } from './ui'

const workloads = ['Deployment', 'DaemonSet', 'StatefulSet']
const names = new Intl.Collator('en', { numeric: true })
const byName = (a: Source, b: Source) => names.compare(a.kube!.name, b.kube!.name) || a.id - b.id

export type KubeRowView = {
  disambiguate?: boolean
  nested?: boolean
  related?: Source
  disclosure?: ReactNode
}
type RenderRow = (s: Source, view: KubeRowView) => ReactNode

// Keep containers under the exact Pod instance. Names are reused during rollouts.
function podKey(s: Source) {
  const r = s.kube!
  return [r.cluster, r.namespace, r.uid].join('/')
}

function workloadKey(s: Source, owner = false) {
  const r = s.kube!
  return [r.cluster, r.namespace, owner ? r.ownerKind : r.kind, owner ? r.owner : r.name].join('/')
}

type Entry = {
  source: Source
  containers: Source[]
  related?: Source
  childMatch: boolean
}

function Branch({ entry, render }: { entry: Entry; render: RenderRow }) {
  const { source, containers, related, childMatch } = entry
  const [expanded, setExpanded] = useState(childMatch)
  const disclosure = containers.length ? (
    <button
      className="icon kube-disclosure"
      aria-expanded={expanded}
      aria-label={source.kube!.name + ' konteynerleri (' + containers.length + ')'}
      title={containers.length + ' konteyner'}
      onClick={() => setExpanded(!expanded)}
    >
      {expanded ? <ChevronDown /> : <ChevronRight />}
    </button>
  ) : null
  return (
    <>
      {render(source, { disclosure, related })}
      {expanded &&
        containers.map((child) =>
          render(child, { nested: true, related: source.tracked && source.present ? source : related }),
        )}
    </>
  )
}

function NamespaceGroup({
  namespace,
  entries,
  render,
  open,
  title,
  tracked,
}: {
  namespace: string
  entries: Entry[]
  render: RenderRow
  open: boolean
  title: string
  tracked: number
}) {
  const [expanded, setExpanded] = useState(open)
  const [limit, setLimit] = useState(50)
  const ready = entries.filter(({ source }) => source.present && source.state === 'running').length
  const completed = entries.filter(({ source }) => source.present && source.state === 'completed').length
  const other = entries.length - ready - completed
  const Icon = namespace ? Layers : Server
  return (
    <section className="kube-group">
      <h2>
        <button
          className="kube-group-toggle"
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? <ChevronDown /> : <ChevronRight />}
          <Icon aria-hidden />
          <strong>
            {namespace ? (
              <>
                <span>Namespace</span> {namespace}
              </>
            ) : (
              'Düğümler'
            )}
          </strong>
          <span className="kube-totals">
            <span>
              {num(entries.length)} {title}
            </span>
            {ready > 0 && <span className="online">{num(ready)} hazır</span>}
            {completed > 0 && <span>{num(completed)} tamamlandı</span>}
            {other > 0 && <span className="warning-text">{num(other)} diğer</span>}
          </span>
          {tracked > 0 && <span className="kube-watched">{num(tracked)} takipte</span>}
        </button>
      </h2>
      {expanded && (
        <>
          <UsageRows entries={entries} />
          <div className="source-row labels" aria-hidden="true">
            <span>{title === 'kaynak' ? 'Kaynak' : title}</span>
            <span>Durum</span>
            <span>Açık alarm</span>
            <span>Son log</span>
            <span>İşlemler</span>
          </div>
          {entries.slice(0, limit).map((entry) => (
            <Branch key={entry.source.id + ':' + entry.childMatch} entry={entry} render={render} />
          ))}
          {entries.length > limit && (
            <button className="link empty" onClick={() => setLimit((n) => n + 50)}>
              Daha fazla göster ({limit} / {entries.length})
            </button>
          )}
        </>
      )}
    </section>
  )
}

export function KubeInventory({
  agent,
  sources,
  matches,
  searching,
  viewer,
  render,
}: {
  agent: Agent
  sources: Source[]
  matches: (s: Source) => boolean
  searching: boolean
  viewer: boolean
  render: RenderRow
}) {
  const [namespace, chooseNamespace] = useState('')
  const [kind, chooseKind] = useState(() => (sources.some((s) => s.kube?.kind === 'Pod') ? 'Pod' : ''))
  const nodes = sources.filter((s) => s.kube!.kind === 'Node')
  const namespaces = new Set(agent.cluster?.namespaces || [])
  for (const s of sources) if (s.kube!.namespace) namespaces.add(s.kube!.namespace!)
  const nodesOnly = namespace === '@nodes'
  const scope = nodesOnly ? nodes : sources.filter((s) => !namespace || s.kube!.namespace === namespace)
  const isWorkload = (s: Source) => workloads.includes(s.kube!.kind)
  const workloadsSelected = kind === 'workloads' || workloads.includes(kind)
  const tabs = [
    { key: 'Pod', text: 'Pod’lar', count: scope.filter((s) => s.kube!.kind === 'Pod').length },
    { key: 'workloads', text: 'İş yükleri', count: scope.filter(isWorkload).length },
    {
      key: 'Container',
      text: 'Konteynerler',
      count: scope.filter((s) => s.kube!.kind === 'Container').length,
    },
    { key: '', text: 'Tüm türler', count: scope.length },
  ]
  const containers = new Map<string, Source[]>()
  const watchedPods = new Map<string, Source>()
  const watchedWorkloads = new Map<string, Source>()
  const tracked = new Map<string, number>()
  for (const s of scope) {
    const r = s.kube!
    if (r.kind === 'Container') {
      const key = podKey(s)
      const list = containers.get(key) || []
      list.push(s)
      containers.set(key, list)
    }
    if (!s.tracked) continue
    const ns = r.namespace || ''
    tracked.set(ns, (tracked.get(ns) || 0) + 1)
    if (!s.present) continue
    if (r.kind === 'Pod') watchedPods.set(podKey(s), s)
    if (isWorkload(s)) watchedWorkloads.set(workloadKey(s), s)
  }
  const groups = new Map<string, Entry[]>()
  for (const s of scope) {
    const r = s.kube!
    if (!nodesOnly && kind && !(kind === 'workloads' ? isWorkload(s) : kind === r.kind)) continue
    const children = kind === 'Pod' ? containers.get(podKey(s)) || [] : []
    const childMatch = !matches(s)
    if (childMatch && !children.some(matches)) continue
    const ns = r.namespace || ''
    const list = groups.get(ns) || []
    const pod = r.kind === 'Container' ? watchedPods.get(podKey(s)) : undefined
    const related = s.present ? pod || watchedWorkloads.get(workloadKey(s, true)) : undefined
    list.push({ source: s, containers: children.sort(byName), related, childMatch })
    groups.set(ns, list)
  }
  const title = nodesOnly
    ? 'Düğüm'
    : kind === 'Pod'
      ? 'Pod'
      : kind === 'Container'
        ? 'Konteyner'
        : workloadsSelected
          ? 'İş yükü'
          : 'kaynak'
  const disambiguate = new Set(scope.map((s) => s.kube!.cluster)).size > 1
  return (
    <>
      <div className="kube-filters">
        <span className="kube-cluster">
          <Network size={17} aria-hidden />
          {agent.cluster?.name || 'Kubernetes'}
        </span>
        {!nodesOnly && (
          <div className="kube-views" role="group" aria-label="Kubernetes görünümü">
            {tabs.map((t) => (
              <button
                key={t.key}
                aria-pressed={t.key === 'workloads' ? workloadsSelected : kind === t.key}
                onClick={() => chooseKind(t.key)}
              >
                {t.text} <span>{num(t.count)}</span>
              </button>
            ))}
          </div>
        )}
        {!nodesOnly && workloadsSelected && (
          <Filter name="Kubernetes kaynak türü" value={kind} onChange={chooseKind}>
            <option value="workloads">Tüm iş yükleri</option>
            {workloads.map((k) => (
              <option key={k} value={k}>
                {k}
              </option>
            ))}
          </Filter>
        )}
        {(namespaces.size > 1 || nodes.length > 0 || namespace) && (
          <Filter name="Namespace veya düğümler" value={namespace} onChange={chooseNamespace}>
            <option value="">Tüm namespace’ler</option>
            {nodes.length > 0 && <option value="@nodes">Düğümler ({nodes.length})</option>}
            {[...namespaces].sort().map((ns) => (
              <option key={ns} value={ns}>
                {ns}
              </option>
            ))}
            {namespace && !(nodesOnly ? nodes.length > 0 : namespaces.has(namespace)) && (
              <option value={namespace}>{nodesOnly ? 'Düğümler' : namespace} (erişilemiyor)</option>
            )}
          </Filter>
        )}
      </div>
      {!!scope.length && !tracked.size && agent.cluster && (
        <p className="kube-guidance">
          <ScrollText size={16} aria-hidden />
          <span>
            {nodesOnly ? (
              'Düğüm olayları takip edilmiyor.'
            ) : viewer ? (
              'Bu kapsamda Kubernetes log takibi yok.'
            ) : (
              <>
                Henüz log takibi yok. Pod yenilendiğinde de log almak için <b>İş yükleri</b> sekmesinde{' '}
                <b>Takip et</b> düğmesine basın.
              </>
            )}
          </span>
        </p>
      )}
      {[...groups.keys()].sort().map((ns, index) => (
        <NamespaceGroup
          key={JSON.stringify([ns, namespace, kind, searching])}
          namespace={ns}
          title={ns ? title : 'Düğüm'}
          entries={groups.get(ns)!.sort((a, b) => byName(a.source, b.source))}
          tracked={tracked.get(ns) || 0}
          open={searching || index === 0 || groups.size <= 3}
          render={(s, view) => render(s, { ...view, disambiguate })}
        />
      ))}
      {!groups.size && <p className="empty">Eşleşen kaynak bulunamadı.</p>}
    </>
  )
}

function UsageRows({ entries }: { entries: Entry[] }) {
  const [open, toggle] = useState(false)
  const [sort, order] = useState('cpuMilli')
  const [limit, more] = useState(15)
  const rows = entries.map((e) => e.source).filter((s) => s.present)
  if (!rows.length) return null
  const value = (s: Source) => s.kube?.usage?.[sort as 'cpuMilli' | 'memoryBytes' | 'gpuPercent'] ?? -1
  return (
    <div className="kube-usage">
      <button className="link" aria-expanded={open} onClick={() => toggle(!open)}>
        {open ? <ChevronDown /> : <ChevronRight />} CPU, RAM ve GPU ölçümleri
      </button>
      {open && (
        <>
          <Filter name="Ölçümleri sırala" value={sort} onChange={order}>
            <option value="cpuMilli">En yüksek CPU</option>
            <option value="memoryBytes">En yüksek RAM</option>
            <option value="gpuPercent">En yüksek GPU</option>
          </Filter>
          <p className="muted">
            Yerel değerler cgroup v2 sayaçlarından gelir. SM, bu kaynağa bağlı işlemlerden en yüksek GPU
            işlemci kullanımını gösterir.
          </p>
          <ul>
            {rows
              .sort((a, b) => value(b) - value(a) || byName(a, b))
              .slice(0, limit)
              .map((s) => {
                const r = s.kube!,
                  u = r.usage
                const none = missing[u?.metricsIssue || ''] || 'Ölçüm yok'
                return (
                  <li key={s.id}>
                    <div>
                      <b>
                        {r.kind === 'Container' ? r.pod + ' / ' : ''}
                        {r.name}
                      </b>
                      <small>
                        {r.kind}
                        {u?.at
                          ? ' · ' +
                            (u.local ? 'Yerel' : 'Metrics API') +
                            ' · ' +
                            relative(u.at, Date.now())
                          : ''}
                      </small>
                    </div>
                    <span>
                      CPU <b>{u?.cpuMilli != null ? num(u.cpuMilli) + ' mCPU' : none}</b>
                    </span>
                    <span>
                      RAM <b>{u?.memoryBytes != null ? size(u.memoryBytes) : none}</b>
                    </span>
                    <span>
                      GPU {u?.processGPU ? 'SM ' : ''}
                      <b>
                        {u?.gpuPercent != null
                          ? '%' + u.gpuPercent.toLocaleString('tr-TR')
                          : missing[u?.gpuIssue || ''] || 'Ölçüm yok'}
                      </b>
                    </span>
                  </li>
                )
              })}
          </ul>
          {rows.length > limit && (
            <button className="secondary" onClick={() => more(limit + 30)}>
              Daha fazla ölçüm göster
            </button>
          )}
        </>
      )}
    </div>
  )
}
