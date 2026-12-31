import { ArrowRight, TriangleAlert } from 'lucide-react'
import { gpuDiagnostic, gpuMaintenance, type Metrics } from './api'

function guidance(m: Metrics) {
  const d = m.gpuDriver
  if (d?.installed && d.library && d.installed !== d.library)
    return 'Yeniden başlatmadan önce diskteki modül ile NVML paketlerinin sürümlerini eşitleyin.'
  return 'Sürücü güncellendiyse bakım saatinde makineyi yeniden başlatın.'
}

export function GPUHealth({ sample, agentId }: { sample: Metrics; agentId?: number }) {
  const d = sample.gpuDriver
  const maintenance = gpuMaintenance(sample)
  const issue = gpuDiagnostic(sample)
  if (!d && !maintenance && sample.gpuStatus !== 'unavailable') return null
  return (
    <div className="gpu-diagnostic">
      <div role="status" aria-atomic="true">
        {maintenance ? (
          <>
            <strong className="warning-text">
              <TriangleAlert size={16} aria-hidden /> NVIDIA sürüm uyuşmazlığı
            </strong>
            <span>
              {sample.gpuStatus === 'ok' ? 'GPU ölçümleri sürüyor.' : issue} {guidance(sample)}
            </span>
          </>
        ) : issue ? (
          <span className="warning-text">{issue}</span>
        ) : null}
      </div>
      {d && (
        <div className="gpu-versions">
          {d.running && (
            <span>
              Çalışan sürücü <b>{d.running}</b>
            </span>
          )}
          {d.installed && (
            <span>
              Diskteki modül <b>{d.installed}</b>
            </span>
          )}
          {d.library && (
            <span>
              Kurulu NVML <b>{d.library}</b>
            </span>
          )}
          {d.reader && (
            <span>
              Ölçüm yöntemi <b>{d.reader === 'nvml' ? 'NVML' : d.reader}</b>
            </span>
          )}
        </div>
      )}
      {agentId && maintenance && (
        <a className="link" href={'#alarms?agent=' + agentId + '&category=gpu_driver&state=all'}>
          GPU alarmları <ArrowRight aria-hidden />
        </a>
      )}
    </div>
  )
}
