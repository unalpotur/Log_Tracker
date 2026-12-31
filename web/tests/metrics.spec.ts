import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

async function checkWidth(page: Page) {
  for (const width of [1440, 1024, 861, 790, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 820 })
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow, 'overflow at ' + width).toBeLessThanOrEqual(0)
    if (width === 1440 || width === 390) {
      const report = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze()
      expect(report.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
    }
  }
}

test('Sistem ölçümleri, ajan karşılaştırması, grafik ve klavye erişimi', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/#agents')
  await page.getByRole('button', { name: 'Sistem ölçümleri' }).press('Enter')
  const rows = page.locator('.metric-row.data-row')
  await expect(rows).toHaveCount(6)
  await expect(rows.filter({ hasText: 'staging-01' })).toContainText('Güncel değil')
  await expect(rows.filter({ hasText: 'db-prod-01' })).toContainText('Yüksek disk doluluğu')
  await checkWidth(page)
  await page.getByRole('searchbox').fill('api-prod-01')
  await expect(rows).toHaveCount(1)
  await rows.first().click()
  const panel = page.getByRole('region', { name: 'Sistem ölçümleri', exact: true })
  await panel.getByRole('button', { name: 'Geçmiş', exact: true }).press('Enter')
  const chart = panel.getByRole('slider')
  await expect(chart).toHaveAccessibleName('CPU ölçüm geçmişi')
  await chart.press('Home')
  await expect(chart).toHaveAttribute('aria-valuenow', '1')
  await chart.press('ArrowRight')
  await expect(chart).toHaveAttribute('aria-valuenow', '2')
  await chart.press('End')
  await expect(chart).toHaveAttribute('aria-valuenow', /^(60|61)$/)
  await panel.getByLabel('Ölçüm aralığı').selectOption('6')
  await expect(panel.getByText(/5 dk aralık/)).toBeVisible()
  await panel.getByLabel('Ölçüm aralığı').selectOption('24')
  await expect(panel.getByText(/15 dk aralık/)).toBeVisible()
  await panel.getByRole('button', { name: 'Disk', exact: true }).click()
  await panel.getByLabel('Disk bölümü').selectOption('/data')
  await expect(chart).toHaveAccessibleName('Disk ölçüm geçmişi')
  await expect(chart).toHaveAttribute('aria-valuetext', /%60$/)
  await expect(panel).toContainText('413 GiB boş')
  await panel.getByText(/Ölçüm tablosu/).click()
  await expect(panel.getByRole('table')).toBeVisible()
  await checkWidth(page)
  await panel.getByRole('button', { name: 'Geçmişi gizle' }).click()
  await expect(chart).toHaveCount(0)
  await page.goto('/#agents/2')
  await expect(panel).toContainText('nvidia-smi bulunamadı')
  await expect(panel).toContainText('Yüksek doluluk')
})

test('Gerçek API ile eski ajan, çoklu GPU, erişim kaybı ve sıfır kullanım', async ({ page }) => {
  const base = 'http://127.0.0.1:17863/'
  const api = base + 'api/v1/'
  const r = page.request
  expect(
    (await r.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD } })).ok(),
  ).toBeTruthy()
  const agent = await (await r.post(api + 'agents', { data: { name: 'metrics-' + Date.now() } })).json()
  const headers = { Authorization: 'Bearer ' + agent.token }
  expect(
    (
      await r.post(api + 'agent/sync', {
        headers,
        data: {
          host: 'box',
          sources: [{ kind: 'service', name: 'watch.service', key: 'watch.service', state: 'running' }],
        },
      })
    ).ok(),
  ).toBeTruthy()
  await page.goto(base + '#agents/' + agent.id)
  await expect(page.getByText(/sistem ölçümü alınmadı/)).toBeVisible()
  const sample = {
    cpuPercent: 0,
    memory: { used: 2 ** 30, total: 4 * 2 ** 30 },
    disks: [{ mount: '/', used: 900, total: 1000, available: 50 }],
    gpus: [
      {
        index: 0,
        name: 'GPU A',
        percent: 0,
        temperature: 55,
        memory: { used: 3 * 2 ** 30, total: 4 * 2 ** 30 },
      },
      { index: 1, name: 'GPU B', percent: 85, temperature: 70, memory: null },
    ],
    gpuStatus: 'ok',
  }
  expect((await r.post(api + 'agent/metrics', { headers, data: sample })).ok()).toBeTruthy()
  await page.reload()
  const panel = page.getByRole('region', { name: 'Sistem ölçümleri' })
  await expect(panel.getByRole('button', { name: /^CPU .*Ölçüm geçmişi/ })).toContainText('%0')
  await expect(panel.getByRole('button', { name: /^RAM .*Ölçüm geçmişi/ })).toContainText('%25')
  await expect(panel.getByRole('button', { name: /^Disk .*Ölçüm geçmişi/ })).toContainText('%95')
  await panel.getByRole('button', { name: /^Disk .*Ölçüm geçmişi/ }).click()
  await panel.getByText('Disk doluluğu alarmı · Kapalı').click()
  await panel.getByLabel('Disk alarmını etkinleştir').check()
  await panel.getByLabel('Açılış (%)').fill('80')
  await expect(panel.getByRole('button', { name: 'Disk alarmını kaydet' })).toBeDisabled()
  await panel.getByLabel('Açılış (%)').fill('92')
  await panel.getByRole('button', { name: 'Disk alarmını kaydet' }).click()
  await expect(panel.getByText('Disk doluluğu alarmı · %92 ve üzeri · 10 dk')).toBeVisible()
  const gpu = panel.getByRole('button', { name: /^GPU .*Ölçüm geçmişi/ })
  await expect(gpu).toContainText('%85')
  await panel.getByLabel('Ekran kartı').selectOption('0')
  await expect(gpu).toContainText('%0')
  await expect(gpu).toContainText('55 °C')
  await expect(panel).toContainText('GPU belleği · 3 GiB / 4 GiB')
  await gpu.click()
  await expect(panel.getByRole('slider')).toHaveAttribute('aria-valuetext', /%0$/)
  expect(
    (
      await r.post(api + 'agent/metrics', {
        headers,
        data: { ...sample, gpuStatus: 'unavailable', gpus: [] },
      })
    ).ok(),
  ).toBeTruthy()
  await page.reload()
  await expect(gpu).toContainText('GPU okunamadı')
  await expect(gpu).not.toContainText('%0')
  await expect(page.getByText('watch.service', { exact: true })).toBeVisible()
})

test('Grafik kayıp zaman aralığını çizgiyle birleştirmez', async ({ page }) => {
  const end = Date.now()
  const sample = (mins: number) => ({
    at: end - mins * 60000,
    cpuPercent: mins,
    disks: [],
    gpus: [],
    gpuStatus: 'unsupported',
  })
  await page.route('**/agents/1/metrics?*', (route) =>
    route.fulfill({
      json: {
        start: end - 3600000,
        end,
        interval: 60000,
        samples: [sample(10), sample(9), sample(2), sample(1)],
      },
    }),
  )
  await page.goto('/#agents/1')
  await page.getByRole('button', { name: /^CPU .*Ölçüm geçmişi/ }).click()
  await expect(page.getByRole('slider').locator('path')).toHaveAttribute('d', /^M[^M]*L[^M]*M[^M]*L/)
})
