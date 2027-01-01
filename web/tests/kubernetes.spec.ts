import { test, expect } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { createHash } from 'node:crypto'

test('Kubernetes sekmesi, Pod seçimi, ölçümler, kayıtların kökeni ve sağlık eşiği', async ({
  page,
}, info) => {
  const base = 'http://127.0.0.1:17870/'
  const api = base + 'api/v1/'
  const req = page.request
  await page.emulateMedia({ reducedMotion: 'reduce' })
  expect(
    (await req.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD! } })).ok(),
  ).toBeTruthy()
  const { token } = await (await req.post(api + 'agents', { data: { name: 'Ankara' } })).json()
  const headers = { Authorization: 'Bearer ' + token }
  const cluster = 'ankara-01'
  const pod = 'face-engine-79d7f-h5tnc'
  function source(kind: string, name: string, uid: string, ns = 'vision') {
    const kube = {
      cluster,
      kind,
      name,
      uid,
      namespace: ns,
      desired: 1,
      ready: 1,
      restarts: 2,
      recentRestarts: 1,
      usage:
        kind === 'Pod'
          ? { metricsIssue: 'unavailable', gpuIssue: 'disabled' }
          : { cpuMilli: 74, memoryBytes: 64 << 20, gpuPercent: 24, at: Date.now() },
      ...(kind === 'Container' || kind === 'Pod'
        ? { pod, owner: 'face-engine', ownerKind: 'Deployment', node: 'gpu-01' }
        : {}),
    }
    return {
      kind: 'kubernetes',
      kube,
      name: [cluster, ns, kind, kind === 'Container' ? pod : '', name].filter(Boolean).join('/'),
      key: createHash('sha256').update([cluster, ns, kind, uid, name].join('/')).digest('hex'),
      state: 'running',
    }
  }
  const deployment = source('Deployment', 'face-engine', 'd1')
  const sources = [
    deployment,
    source('Pod', pod, 'p1'),
    source('Container', 'engine-main', 'p1'),
    source('Deployment', 'face-engine', 'd2', 'test'),
    source('Pod', pod, 'p2', 'test'),
    source('Container', 'sidecar', 'p2', 'test'),
    source('Node', 'gpu-01', 'n1', ''),
    { kind: 'docker', name: 'gateway', key: 'container1', state: 'running' },
    { kind: 'service', name: 'agent.service', key: 'agent.service', state: 'running' },
  ]
  const sync = async () => {
    const response = await req.post(api + 'agent/sync', {
      headers,
      data: {
        host: 'edge-01',
        ip: '192.0.2.10',
        cluster: { name: cluster, nodeInventory: true, namespaces: ['vision', 'test', 'empty'] },
        sources,
      },
    })
    expect(response.ok()).toBeTruthy()
    return response.json()
  }
  await sync()
  await page.goto(base + '#agents/1')
  await expect(page.getByRole('button', { name: 'Docker 1' })).toBeVisible()
  await page.getByRole('button', { name: 'Kubernetes 7' }).click()
  const ns = page.getByRole('combobox', { name: 'Namespace veya düğümler' })
  const kind = page.getByRole('combobox', { name: 'Kubernetes kaynak türü' })
  const pods = page.getByRole('button', { name: /^Pod’lar / })
  const workloads = page.getByRole('button', { name: /^İş yükleri / })
  const all = page.getByRole('button', { name: /^Tüm türler / })
  const group = page.locator('.kube-group')
  const search = page.getByRole('searchbox', { name: 'Kaynak ara' })
  await expect(page).toHaveURL(/#agents\/1\?tab=kubernetes$/)
  await page.reload()
  await expect(pods).toHaveAttribute('aria-pressed', 'true')
  await expect(group).toHaveCount(2)
  await expect(page.locator('.kube-row')).toHaveCount(2)
  await expect(page.locator('.kube-guidance')).toContainText('Henüz log takibi yok')
  const vision = group.filter({ has: page.getByRole('button', { name: /Namespace vision/ }) })
  const title = vision.locator('.kube-group-toggle')
  await title.press('Enter')
  await expect(title).toHaveAttribute('aria-expanded', 'false')
  await expect(vision.locator('.kube-row')).toHaveCount(0)
  await title.press('Space')
  const toggle = vision.locator('.kube-disclosure')
  await toggle.press('Enter')
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await expect(vision.locator('.kube-child')).toContainText('engine-main')
  await expect(vision).not.toContainText('sidecar')
  await sync()
  await page.getByRole('button', { name: 'Yenile', exact: true }).click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await search.fill('sidecar')
  await expect(group).toHaveCount(1)
  await expect(group.locator('.kube-child')).toContainText('sidecar')
  await search.clear()
  await ns.selectOption('@nodes')
  await expect(group).toContainText('Düğümler')
  await expect(page.locator('.kube-row')).toHaveCount(1)
  await ns.selectOption('empty')
  await expect(page.getByText('Eşleşen kaynak bulunamadı.')).toBeVisible()
  await ns.selectOption('vision')
  await page.getByRole('button', { name: 'Pod’lar 1' }).click()
  await expect(pods).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('.kube-row')).toHaveCount(1)
  const details = page.getByRole('button', { name: new RegExp(pod + '.*ayrıntıları') })
  await details.focus()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Ölçüm API’sine ulaşılamıyor')
  await expect(dialog).toContainText('GPU ölçümü yapılandırılmadı')
  await page.keyboard.press('Escape')
  await expect(details).toBeFocused()
  await workloads.click()
  await kind.selectOption('Deployment')
  const compare = page.getByRole('button', { name: 'CPU, RAM ve GPU ölçümleri' }).first()
  await compare.click()
  const usage = page.locator('.kube-usage li').first()
  await expect(usage).toContainText('74 mCPU')
  await expect(usage).toContainText('64 MiB')
  await expect(usage).toContainText('%24')
  await page.getByRole('combobox', { name: 'Ölçümleri sırala' }).selectOption('gpuPercent')
  await compare.click()
  const row = page.locator('.kube-row')
  await row.getByRole('button', { name: /ayrıntıları/ }).click()
  await expect(dialog).toContainText('74 mCPU')
  await expect(dialog).toContainText('64 MiB')
  await expect(dialog).toContainText('%24')
  await page.keyboard.press('Escape')
  await row.getByRole('button', { name: 'Takip et' }).click()
  await expect(row.getByRole('button', { name: 'Takibi bırak' })).toBeVisible()
  await expect(row.locator('.kube-last')).toHaveText('Log bekleniyor')
  await expect(page.locator('.kube-guidance')).toHaveCount(0)
  await row.getByRole('button', { name: /alarm kuralı/ }).click()
  await dialog.getByLabel('Bekleme süresi (sn)').fill('20')
  await dialog.getByLabel('Yeniden başlatma / 5 dk').fill('5')
  await dialog.getByRole('button', { name: 'Kaydet' }).click()
  await expect(dialog).toHaveCount(0)
  const changed = (await (await req.get(api + 'agents/1/sources')).json()).find(
    (s: { id: number }) => s.id === 1,
  )
  expect(changed.kubePolicy).toEqual({ delaySeconds: 20, restartLimit: 5 })
  const [watch] = await sync()
  const kube = {
    cluster,
    namespace: 'vision',
    workload: 'face-engine',
    workloadKind: 'Deployment',
    pod,
    podUid: 'p1',
    container: 'engine-main',
  }
  expect(
    (
      await req.post(api + 'agent/batch', {
        headers,
        data: {
          sourceId: 1,
          from: watch.from,
          to: watch.from + 100,
          events: [
            { at: watch.from, uid: 'log', message: 'probe started', kube },
            {
              at: watch.from + 1,
              uid: 'event',
              message: 'Kubernetes olayı · Started',
              kube: { ...kube, event: true },
            },
          ],
        },
      })
    ).ok(),
  ).toBeTruthy()
  await pods.click()
  await expect(row.getByRole('link', { name: 'Deployment logları' })).toHaveAttribute(
    'href',
    /source=1&at=/,
  )
  await expect(row.locator('.kube-last time')).toHaveCount(1)
  await row.getByRole('link', { name: 'Deployment logları' }).click()
  await expect(page.getByRole('button', { name: /probe started/ })).toBeVisible()
  await page.goBack()
  await expect(pods).toHaveAttribute('aria-pressed', 'true')
  await page.setViewportSize({ width: 1360, height: 940 })
  await toggle.click()
  await page.mouse.move(0, 0)
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: info.outputPath('kubernetes.png') })
  await ns.selectOption('test')
  await expect(row.locator('.kube-last')).toHaveText('Takip dışı')
  await ns.selectOption('vision')
  await page.getByRole('button', { name: 'Konteynerler 1' }).click()
  await expect(row).toContainText('engine-main')
  await all.click()
  await expect(row).toHaveCount(3)
  for (const width of [1440, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 870 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
  }
  const axe = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(axe.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
  await page.setViewportSize({ width: 1360, height: 900 })
  await workloads.click()
  await kind.selectOption('Deployment')
  await row.getByRole('button', { name: /ayrıntıları/ }).click()
  await dialog.getByRole('link', { name: 'Kubernetes olayları' }).click()
  await expect(page.locator('.history-row.data-row')).toHaveCount(1)
  await expect(page.locator('.history-row.data-row')).toContainText('Kubernetes olayı')
  await page.getByRole('combobox', { name: 'Kayıt türü' }).selectOption('')
  await page.getByRole('button', { name: /probe started/ }).click()
  await expect(dialog).toContainText('Pod UID · p1')
  await page.keyboard.press('Escape')
  await page.goto(base + '#live?agent=1&source=1')
  await expect(page.locator('.live-row').filter({ hasText: 'probe started' })).toContainText(
    pod + ' / engine-main',
  )
})
