import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Demoda model ayarı salt okunurdur, oturumsuz istekler reddedilir', async ({ page }) => {
  await page.goto('/#alarms')
  await page.getByRole('link', { name: 'Analiz ayarları' }).click()
  await expect(page.getByText(/Demo yalnızca örnek kayıtları/)).toBeVisible()
  await expect(page.getByRole('radio')).toHaveCount(0)
  for (const [method, endpoint] of [
    ['PUT', 'settings'],
    ['POST', 'test'],
  ]) {
    for (const [port, status] of [
      [17861, 403],
      [17862, 401],
    ]) {
      const r = await page.request.fetch('http://127.0.0.1:' + port + '/api/v1/analysis/' + endpoint, {
        method,
        data: {},
      })
      expect(r.status()).toBe(status)
    }
  }
  await page.getByRole('link', { name: 'Alarmlara dön' }).click()
  await expect(page.getByRole('heading', { name: 'Alarmlar', exact: true })).toBeVisible()
})

test('Çalışma modu, yerel model, bellek ve CPU geçiş nedeni klavyeyle izlenebilir', async ({ page }) => {
  const gib = 1024 ** 3
  const small = 'qwen-2b.gguf',
    big = 'gemma-e4b.gguf'
  const selection = { mode: 'auto', model: small, version: 1 }
  const models = [
    { name: small, bytes: gib, minAuto: 2.5 * gib, minGPU: 2 * gib },
    { name: big, bytes: 5 * gib, minAuto: 6.5 * gib, minGPU: 6 * gib },
  ]
  const last = { device: 'gpu', model: small, durationMs: 812, fallback: '' }
  let saves = 0
  let tests = 0
  await page.route('**/api/v1/analysis/settings', async (route) => {
    const req = route.request()
    if (req.method() === 'PUT') {
      const body = req.postDataJSON()
      expect(body).toEqual({ model: big, mode: 'gpu', version: 1 })
      Object.assign(selection, body, { version: 2 })
      saves++
    }
    const cpu = tests > 0
    await route.fulfill({
      json: {
        selection,
        models,
        state: 'ready',
        device: cpu ? 'cpu' : 'gpu',
        ram: 2 * gib,
        vram: cpu ? undefined : gib,
        gpu: { name: 'NVIDIA GPU', total: 6 * gib, free: cpu ? 4 * gib : 3 * gib },
        last,
      },
    })
  })
  await page.route('**/api/v1/analysis/test', async (route) => {
    expect(route.request().postDataJSON()).toEqual({})
    tests++
    Object.assign(last, { device: 'cpu', model: big, durationMs: 5123, fallback: 'memory' })
    await route.fulfill({ json: { engine: 'ai', title: 'Bağlantı havuzu dolu', execution: last } })
  })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/#analysis')
  const auto = page.getByRole('radio', { name: 'Otomatik' })
  await expect(auto).toBeChecked()
  await expect(page.getByText('Hazır · GPU')).toBeVisible()
  await expect(page.getByText('Model 1 GiB')).toBeVisible()
  const save = page.getByRole('button', { name: 'Kaydet', exact: true })
  const run = page.getByRole('button', { name: 'Denemeyi başlat' })
  await expect(save).toBeDisabled()
  await auto.press('ArrowRight')
  await expect(page.getByRole('radio', { name: 'GPU' })).toBeChecked()
  await page.getByLabel('Model', { exact: true }).selectOption(big)
  await expect(page.getByText(/6 GiB boş bellek gerekir/)).toBeVisible()
  await page.getByRole('button', { name: 'Yenile', exact: true }).click()
  await expect(page.getByLabel('Model', { exact: true })).toHaveValue(big)
  await expect(run).toBeDisabled()
  await save.press('Enter')
  await expect(page.getByText(/Ayarlar kaydedildi/)).toBeVisible()
  await page.reload()
  await expect(page.getByLabel('Model', { exact: true })).toHaveValue(big)
  await run.press('Enter')
  await expect(page.getByText(/Deneme başarılı/)).toContainText('CPU')
  await expect(page.getByText(/GPU belleği yeterli olmadığı/)).toBeVisible()
  await expect(page.getByText('Hazır · CPU')).toBeVisible()
  for (const width of [1440, 960, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 760 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
  }
  const issues = (
    await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
  ).violations
  expect(issues.map((v) => v.id)).toEqual([])
  await page.getByRole('radio', { name: 'CPU' }).press('Space')
  await page.getByRole('button', { name: 'Geri al' }).click()
  await expect(page.getByRole('radio', { name: 'GPU' })).toBeChecked()
  expect([saves, tests]).toEqual([1, 1])
})

test('Başka bir oturumda değişen seçim üzerine yazılmaz, deneme iptal edilebilir', async ({ page }) => {
  const selection = { mode: 'cpu', model: 'local.gguf', version: 2 }
  await page.route('**/api/v1/analysis/settings', async (route) => {
    if (route.request().method() === 'PUT') {
      selection.version++
      return route.fulfill({ status: 409, json: { error: 'Ayar değişti.' } })
    }
    await route.fulfill({
      json: { state: 'idle', selection, models: [{ name: selection.model, bytes: 500000 }] },
    })
  })
  await page.goto('/#analysis')
  await expect(page.getByText(/NVIDIA kartına erişilemiyor/)).toBeVisible()
  await page.getByRole('radio', { name: 'Otomatik' }).press('Space')
  const save = page.getByRole('button', { name: 'Kaydet' })
  await save.click()
  await expect(page.getByText(/başka bir oturumda/)).toBeVisible()
  await expect(save).toBeDisabled()
  await page.getByRole('button', { name: 'Geri al' }).click()
  let resume!: () => void
  const wait = new Promise<void>((r) => {
    resume = r
  })
  await page.route('**/api/v1/analysis/test', async (route) => {
    await wait
    return route.abort()
  })
  const start = page.getByRole('button', { name: 'Denemeyi başlat' })
  await start.click()
  await page.getByRole('button', { name: 'İptal et' }).click()
  resume()
  await expect(start).toBeEnabled()
  await expect(page.getByRole('alert')).toHaveCount(0)
})
