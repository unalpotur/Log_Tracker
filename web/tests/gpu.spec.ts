import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('GPU sürüm farkı, ölçüm devam ederken bakım uyarısı ve doğrulanmış iyileşme', async ({
  page,
}, info) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const base = 'http://127.0.0.1:17863/'
  const api = base + 'api/v1/'
  const r = page.request
  expect(
    (await r.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD } })).ok(),
  ).toBeTruthy()
  const agent = await (await r.post(api + 'agents', { data: { name: 'gpu-' + Date.now() } })).json()
  const headers = { Authorization: 'Bearer ' + agent.token }
  expect(
    (
      await r.post(api + 'agent/sync', {
        headers: { ...headers, 'X-Logscope-Access': 'false,true' },
        data: {
          host: 'gpu-linux',
          sources: [{ kind: 'service', name: 'gpu.service', key: 'gpu.service', state: 'running' }],
        },
      })
    ).ok(),
  ).toBeTruthy()
  const sample = {
    cpuPercent: 9,
    memory: { used: 8 * 2 ** 30, total: 16 * 2 ** 30 },
    disks: [{ mount: '/', used: 70, total: 100, available: 30 }],
    gpuDriver: { reader: 'nvml', running: '580.178.04', installed: '580.196.07', library: '580.196.07' },
    gpuStatus: 'ok',
    gpus: [
      {
        index: 0,
        name: 'GPU A',
        temperature: 68,
        percent: 42,
        memory: { used: 4 * 2 ** 30, total: 6 * 2 ** 30 },
      },
    ],
  }
  const send = async (data: object) =>
    expect((await r.post(api + 'agent/metrics', { headers, data })).ok()).toBeTruthy()
  await send(sample)
  await page.goto(base + '#agents/' + agent.id)
  const panel = page.getByRole('region', { name: 'Sistem ölçümleri' })
  const warning = panel.getByRole('status')
  await expect(warning).toContainText('NVIDIA sürüm uyuşmazlığı')
  await expect(warning).toContainText('GPU ölçümleri sürüyor')
  await expect(warning).toContainText('bakım saatinde')
  await expect(panel).toContainText('Çalışan sürücü 580.178.04')
  await expect(panel).toContainText('Diskteki modül 580.196.07')
  await expect(panel).toContainText('Kurulu NVML 580.196.07')
  await expect(panel).toContainText('Ölçüm yöntemi NVML')
  await expect(panel.getByRole('button', { name: /^GPU .*Ölçüm geçmişi/ })).toContainText('%42')
  for (const width of [1440, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 850 })
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBeTruthy()
    if (width === 390 || width === 1440) {
      await panel.evaluate((node) => node.scrollIntoView({ block: 'center' }))
      await panel.screenshot({ path: info.outputPath('gpu-' + width + '.png') })
      const axe = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze()
      expect(axe.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
    }
  }
  await send({ ...sample, gpuStatus: 'unavailable', gpuReason: 'version_mismatch', gpus: [] })
  await page.reload()
  await expect(panel).toContainText('GPU okunamadı')
  await expect(panel).not.toContainText('GPU ölçümleri sürüyor')
  const link = panel.getByRole('link', { name: 'GPU alarmları' })
  await panel.getByRole('button', { name: /^GPU .*Ölçüm geçmişi/ }).focus()
  await page.keyboard.press('Tab')
  await expect(link).toBeFocused()
  expect(
    await link.evaluate((el) => {
      const r = el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
    }),
  ).toBeTruthy()
  await link.press('Enter')
  await expect(page.getByLabel('Alarm türü')).toHaveValue('gpu_driver')
  await expect(page.getByLabel('Kaynak', { exact: true })).toHaveCount(0)
  const rows = page.locator('.history-row.data-row')
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText('GPU sürücüsü')
  await rows.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('GPU ölçümü geldiğinde alarm otomatik kapanır')
  await expect(dialog.getByRole('link', { name: 'İlgili loglar' })).toHaveCount(0)
  await expect(dialog.getByRole('status')).toHaveText('Açık')
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
  await send({ ...sample, gpuDriver: { ...sample.gpuDriver, running: '580.196.07' } })
  await expect(dialog.getByRole('status')).toHaveText('Düzeldi', { timeout: 10000 })
  await page.keyboard.press('Escape')
  await expect(rows).toBeFocused()
  await rows.press('Enter')
  await dialog.getByRole('link', { name: 'Ajanı gör' }).click()
  await expect(panel).toContainText('Çalışan sürücü 580.196.07')
  await expect(panel).not.toContainText('NVIDIA sürüm uyuşmazlığı')
  await expect(panel.getByRole('button', { name: /^GPU .*Ölçüm geçmişi/ })).toContainText('%42')
})
