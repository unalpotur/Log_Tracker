import { ArrowRight, Boxes, Box, Server } from 'lucide-react'
import { size, when, relative, type Agent, type Log, type Source } from './api'
import { Modal } from './ui'
import type { KubeRowView } from './KubeInventory'
import './kubernetes.css'

export const missing: Record<string, string> = {
  warming: 'İkinci örnek bekleniyor',
  noProcess: 'Ölçülebilen GPU işlemi yok',
  forbidden: 'Okuma izni yok',
  unavailable: 'Ölçüm API’sine ulaşılamıyor',
  disabled: 'GPU ölçümü yapılandırılmadı',
  incomplete: 'Güncel örnek eksik',
  noPods: 'Ölçülecek Pod yok',
}

export function KubeSource({
  source,
  open,
  view,
}: {
  source: Source
  open: () => void
  view?: KubeRowView
}) {
  const r = source.kube!
  const Icon = r.kind === 'Node' ? Server : r.kind === 'Container' || r.kind === 'Pod' ? Box : Boxes
  const label = !view
    ? r.kind + ' · ' + (r.namespace || r.cluster) + (r.kind === 'Container' ? ' / ' + r.pod : '')
    : view.nested
      ? 'Konteyner'
      : r.kind === 'Container'
        ? 'Pod · ' + r.pod
        : r.kind === 'Pod' && r.owner
          ? r.ownerKind + ' · ' + r.owner
          : r.kind
  return (
    <div className="kube-title">
      {view?.disclosure}
      <button
        className="machine kube-name"
        title={source.name + ' · Ayrıntılar ve ölçümler'}
        aria-haspopup="dialog"
        onClick={open}
      >
        {!view?.disclosure && <Icon aria-hidden />}
        <span className="cut">
          <b>{r.name}</b>
          <small>
            {view?.disambiguate && r.cluster + ' · '}
            {label}
            {source.present &&
              source.state !== 'completed' &&
              r.kind !== 'Container' &&
              ' · ' + r.ready + '/' + r.desired + ' hazır'}
            {source.present && r.recentRestarts > 0 && ' · ' + r.recentRestarts + ' yeniden başlatma'}
          </small>
          <span className="sr-only"> {view && r.namespace} ayrıntıları</span>
        </span>
      </button>
    </div>
  )
}

export function KubeLastLog({
  source,
  related,
  agent,
  end,
}: {
  source: Source
  related?: Source
  agent: number
  end: number
}) {
  const via = source.present && !source.tracked ? related : undefined
  const target = via || source
  const last = target.lastLogAt
  const href = '#logs?agent=' + agent + '&source=' + target.id + (last ? '&at=' + last : '')
  if (source.kube?.kind === 'Node')
    return (
      <span className="kube-last">
        <a className="link" href={href + '&events=1'}>
          Olaylar
        </a>
      </span>
    )
  return (
    <span className="kube-last">
      {via ? (
        <>
          <a className="link" href={href} title={via.name}>
            {via.kube!.kind} logları
          </a>
          {last ? <time title={when(last)}>{relative(last, end)}</time> : <span>Log bekleniyor</span>}
        </>
      ) : last ? (
        <a
          className="link"
          href={href}
          title={when(last)}
          aria-label={relative(last, end) + ' · ' + source.name + ' son logu · ' + when(last)}
        >
          {relative(last, end)}
        </a>
      ) : source.tracked ? (
        'Log bekleniyor'
      ) : (
        'Takip dışı'
      )}
    </span>
  )
}

export function KubeDetails({
  source,
  agent,
  close,
}: {
  source: Source
  agent: Agent
  close: () => void
}) {
  const r = source.kube!
  const u = r.usage
  const stale = !agent.online || !source.present
  const noSample = missing[u?.metricsIssue || ''] || 'Ölçüm yok'
  const workload = ['Deployment', 'StatefulSet', 'DaemonSet'].includes(r.kind)
  const href = '?agent=' + agent.id + '&source=' + source.id
  return (
    <Modal title="Kubernetes kaynağı" close={close}>
      <div className="kube-identity">
        <b>{r.name}</b>
        <p>{[r.cluster, r.namespace, r.kind].filter(Boolean).join(' · ')}</p>
      </div>
      <p>
        {workload
          ? 'Bu kimliğin tüm replikaları izlenir. Yeni Pod’lar otomatik eklenir.'
          : r.kind === 'Node'
            ? 'Düğümün hazır olma durumu ve izin verilen namespace’lerdeki düğüm olayları izlenir.'
            : 'Takip bu Pod kimliğine bağlıdır. Aynı adla açılan yeni Pod için takip yeniden seçilir.'}
      </p>
      {stale && <p className="notice">Güncel envanter alınamadı. Son bilinen değerler gösteriliyor.</p>}
      <dl className="kube-info">
        <div>
          <dt>Son gözlem</dt>
          <dd>{when(source.observed || 0)}</dd>
        </div>
        {r.kind !== 'Node' && (
          <div>
            <dt>Son uygulama logu</dt>
            <dd>
              {source.lastLogAt ? (
                <a className="link" href={'#logs' + href + '&at=' + source.lastLogAt}>
                  {when(source.lastLogAt)} <ArrowRight />
                </a>
              ) : source.tracked ? (
                'Log bekleniyor'
              ) : (
                'Bu kaynak için doğrudan takip yok'
              )}
            </dd>
          </div>
        )}
        {r.owner && (
          <div>
            <dt>{r.ownerKind}</dt>
            <dd>{r.owner}</dd>
          </div>
        )}
        {r.kind === 'Container' && (
          <div>
            <dt>Pod</dt>
            <dd>{r.pod}</dd>
          </div>
        )}
        {r.node && (
          <div>
            <dt>Düğüm</dt>
            <dd>{r.node}</dd>
          </div>
        )}
        <div>
          <dt>{r.kind === 'Container' ? 'Pod UID' : 'UID'}</dt>
          <dd>
            <code>{r.uid}</code>
          </dd>
        </div>
        <div>
          <dt>Hazır / hedef</dt>
          <dd>
            {r.ready} / {r.desired}
          </dd>
        </div>
        {!!r.issues?.length && (
          <div>
            <dt>Uyarılar</dt>
            <dd className="warning-text">{r.issues.join(' · ')}</dd>
          </div>
        )}
        {r.kind !== 'Node' && (
          <div>
            <dt>Yeniden başlatma</dt>
            <dd>
              5 dk içinde en fazla {r.recentRestarts} · Toplamda en fazla {r.restarts}
            </dd>
          </div>
        )}
        <div>
          <dt>CPU</dt>
          <dd>{u?.cpuMilli != null ? u.cpuMilli + ' mCPU' : noSample}</dd>
        </div>
        <div>
          <dt>RAM</dt>
          <dd>{u?.memoryBytes != null ? size(u.memoryBytes) : noSample}</dd>
        </div>
        <div>
          <dt>
            {u?.processGPU ? 'En yüksek GPU işlem kullanımı (SM)' : workload ? 'En yüksek GPU' : 'GPU'}
          </dt>
          <dd>
            {u?.gpuPercent != null
              ? '%' + u.gpuPercent.toLocaleString('tr-TR')
              : r.kind === 'Container' && u?.gpuIssue === 'disabled'
                ? 'Konteyner GPU ölçümü yapılandırılmadı'
                : missing[u?.gpuIssue || ''] || 'Ölçüm yok'}
          </dd>
        </div>
        {!!u?.at && (
          <div>
            <dt>CPU ve RAM örneği</dt>
            <dd>
              {when(u.at)} · {u.local ? 'Yerel cgroup v2' : 'Kubernetes Metrics API'}
            </dd>
          </div>
        )}
      </dl>
      <div className="spread wrap">
        <a className="link" href={'#logs' + href + '&events=1'}>
          Kubernetes olayları <ArrowRight />
        </a>
        <a className="link" href={'#alarms' + href}>
          Alarmlar <ArrowRight />
        </a>
      </div>
    </Modal>
  )
}

export function KubeOrigin({ row, full = false }: { row: Log; full?: boolean }) {
  const r = row.kube
  if (!r) return null
  const label = [r.event ? 'Olay' : null, r.pod, r.container].filter(Boolean).join(' / ')
  if (full)
    return (
      <div className="kube-origin">
        {[r.cluster, r.namespace, r.workloadKind, r.workload, r.pod, r.container]
          .filter(Boolean)
          .join(' · ')}
        {r.podUid && <small>Pod UID · {r.podUid}</small>}
      </div>
    )
  return <span className="kube-tag">{label} · </span>
}
