import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Yerel log kuyruğu, kapasite uyarısı ve eski ajan desteği', async ({ page }) => {
  const base = 'http://127.0.0.1:17869/'
  const api = base + 'api/v1/'
  const req = page.request
  await page.emulateMedia({ reducedMotion: 'reduce' })
  expect(
    (await req.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD! } })).ok(),
  ).toBeTruthy()
  const { token } = await (await req.post(api + 'agents', { data: { name: 'Ankara' } })).json()
  const report = {
    batches: 12,
    events: 2500,
    bytes: 120 << 20,
    limit: 128 << 20,
    full: true,
    oldest: Date.now() - 600000,
  }
  const sync = async (queue?: typeof report) => {
    const response = await req.post(api + 'agent/sync', {
      headers: { Authorization: 'Bearer ' + token },
      data: {
        host: 'linux',
        ip: '192.0.2.10',
        sources: [{ kind: 'service', key: 'api.service', name: 'api.service', state: 'running' }],
        queue,
      },
    })
    expect(response.ok()).toBeTruthy()
  }
  await sync(report)
  await page.goto(base + '#agents/1')
  const summary = page.getByRole('region', { name: 'Yerel log kuyruğu' })
  await expect(summary.getByRole('status')).toHaveText('Kuyruk dolu')
  await expect(summary).toContainText('2.500 kayıt · 12 paket')
  await expect(summary).toContainText('120 MiB / 128 MiB')
  await expect(summary).toContainText('En eski paket')
  await expect(summary).toContainText('Son bildirim')
  await expect(summary).toContainText('disk alanını kontrol edin')
  for (const width of [1440, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 850 })
    expect(
      await summary.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth && document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy()
  }
  const result = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(result.violations.map((v) => v.id)).toEqual([])
  await sync({ ...report, full: false })
  await page.reload()
  await expect(summary.getByRole('status')).toHaveText('Aktarım bekliyor')
  const overview = '**/api/v1/overview*'
  await page.route(overview, async (route) => {
    const response = await route.fetch()
    const json = await response.json()
    json.agents[0].online = false
    await route.fulfill({ response, json })
  })
  await page.reload()
  await expect(summary.getByRole('status')).toHaveText('Son durum · Aktarım bekliyor')
  await page.unroute(overview)
  await sync({ ...report, bytes: 0, events: 0, batches: 0, oldest: 0, full: false })
  await page.reload()
  await expect(summary.getByRole('status')).toHaveText('Boş')
  await expect(summary).not.toContainText('En eski paket')
  await sync()
  await page.reload()
  await expect(page.getByText('Ajan yerel kuyruk bilgisi göndermedi.')).toBeVisible()
  await expect(summary).toHaveCount(0)
})
