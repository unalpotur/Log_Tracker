import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Yavaş arama beş saniyelik yenilemede kesilmez', async ({ page }) => {
  let attempts = 0
  await page.route('**/api/v1/logs?**', async (route) => {
    attempts++
    if (attempts === 1) await new Promise((resolve) => setTimeout(resolve, 6100))
    await route.continue()
  })
  await page.goto('/#logs')
  await expect(page.getByLabel('Dönem')).toHaveValue('24')
  await expect(page.locator('.history-row.data-row').first()).toBeVisible({ timeout: 9000 })
  expect(attempts).toBe(1)
})

test('Arşiv araması, saat ve alarm seçimleri korunur', async ({ page }) => {
  const base = 'http://127.0.0.1:17871/'
  const api = base + 'api/v1/'
  const r = page.request
  expect(
    (await r.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD } })).ok(),
  ).toBeTruthy()
  const agent = await (await r.post(api + 'agents', { data: { name: 'history-' + Date.now() } })).json()
  const headers = { Authorization: 'Bearer ' + agent.token }
  const sync = () =>
    r.post(api + 'agent/sync', {
      headers,
      data: {
        host: 'search',
        sources: [{ kind: 'service', key: 'app.service', name: 'app.service', state: 'running' }],
      },
    })
  await sync()
  const [source] = await (await r.get(api + 'agents/' + agent.id + '/sources')).json()
  expect((await r.patch(api + 'sources/' + source.id, { data: { tracked: true } })).ok()).toBeTruthy()
  const [watch] = await (await sync()).json()
  expect(
    (
      await r.post(api + 'agent/batch', {
        headers,
        data: {
          sourceId: source.id,
          from: watch.from,
          to: watch.from + 100,
          events: ['ERROR BAĞLANTI BİR', 'ERROR BAĞLANTI İKİ', 'FATAL zaman'].map((message, i) => ({
            message,
            at: watch.from + i,
            uid: String(i),
          })),
        },
      })
    ).ok(),
  ).toBeTruthy()
  await page.goto(base + '#logs?agent=' + agent.id)
  await page.getByLabel('Log seviyesi').selectOption('error')
  await page.getByRole('searchbox').fill('bağlantı')
  await expect(page.locator('.history mark')).toHaveCount(2)
  await page.getByLabel('Dönem').selectOption('date')
  await page.getByLabel('Başlangıç').fill('2020-12-30T14:00')
  await page.getByLabel('Bitiş').fill('2035-12-30T15:00')
  await expect(page).toHaveURL(/from=\d+&to=\d+/)
  await page.reload()
  await expect(page.getByLabel('Başlangıç')).toHaveValue('2020-12-30T14:00')
  await expect(page.getByLabel('Bitiş')).toHaveValue('2035-12-30T15:00')
  await expect(page.getByRole('searchbox')).toHaveValue('bağlantı')
  await expect(page.locator('.history mark')).toHaveCount(2)
  await page.setViewportSize({ width: 320, height: 800 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320)
  await page.goto(base + '#alarms?agent=' + agent.id)
  await page.getByLabel('Alarm seviyesi').selectOption('error')
  await expect(page.locator('.history-row.data-row')).toHaveCount(2)
  await expect(page).toHaveURL(/level=error/)
  await page.reload()
  await page.getByRole('button', { name: 'Alarm seç' }).click()
  await page.getByRole('button', { name: 'Sayfadaki açık log alarmlarını seç' }).click()
  await expect(page.locator('.history input[type=checkbox]:checked')).toHaveCount(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320)
  const axe = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(axe.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
  await page.getByRole('button', { name: 'Seçilenleri çöz (2)' }).click()
  await page.getByRole('button', { name: 'Çözümü onayla' }).click()
  await expect(page.getByText('2 alarm çözüldü.')).toBeVisible()
  await expect(page.locator('.history-row.data-row')).toHaveCount(0)
  await page.getByLabel('Alarm seviyesi').selectOption('')
  await expect(page.locator('.history-row.data-row')).toHaveCount(1)
})

test('Merkez kesintisinde aynı uyarı bir kez okunur ve yeniden deneme arşivi geri getirir', async ({
  page,
}) => {
  let down = false
  let failures = 0
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (down && ['/api/v1/logs', '/api/v1/overview'].includes(path)) {
      failures++
      await route.abort('failed')
    } else await route.continue()
  })
  await page.goto('/#logs')
  await expect(page.locator('.history-row.data-row').first()).toBeVisible()
  down = true
  await page.getByRole('button', { name: 'Yenile', exact: true }).click()
  await expect.poll(() => failures).toBeGreaterThanOrEqual(2)
  const alert = page.getByRole('alert').filter({ hasText: 'Sunucuya bağlanılamadı.' })
  await expect(alert).toHaveCount(1)
  await expect(page.locator('.history-row.data-row').first()).toBeVisible()
  down = false
  await alert.getByRole('button', { name: 'Yeniden dene' }).click()
  await expect(alert).toHaveCount(0)
  await expect(page.locator('.history-row.data-row').first()).toBeVisible()
})

test('Yanıtsız arşiv uyarı verir, elle yenileme bekleyen isteği hemen değiştirir', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 })
  await page.clock.install()
  let blocked = false
  let attempts = 0
  let release!: () => void
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  await page.route('**/api/v1/logs?**', async (route) => {
    if (blocked) {
      attempts++
      await gate
    }
    await route.continue()
  })
  try {
    await page.goto('/#logs')
    const row = page.locator('.history-row.data-row').first()
    await expect(row).toBeVisible()
    const refresh = page.getByRole('button', { name: 'Yenile', exact: true })
    const stale = page.getByRole('status').filter({ hasText: 'güncel olmayabilir' })
    await page.getByLabel('Otomatik güncellemeyi duraklat').click()
    await page.clock.fastForward(31000)
    await expect(stale).toHaveCount(0)
    blocked = true
    await refresh.click()
    await expect.poll(() => attempts).toBe(1)
    await page.clock.fastForward(31000)
    await expect(stale).toBeVisible()
    await expect(row).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320)
    await refresh.focus()
    await page.keyboard.press('Enter')
    await expect.poll(() => attempts).toBe(2)
    await page.clock.fastForward(16000)
    const timeout = page.getByRole('alert').filter({ hasText: '45 saniye' })
    await expect(timeout).toHaveCount(0)
    await page.clock.fastForward(30000)
    await expect(timeout).toHaveCount(1)
    await expect(row).toBeVisible()
    blocked = false
    await refresh.click()
    await expect(timeout).toHaveCount(0)
    await expect(stale).toHaveCount(0)
  } finally {
    release()
    await page.unrouteAll({ behavior: 'wait' })
  }
})

test('Aynı menüye basınca adres ve filtre birlikte korunur, açık adres değişikliği uygulanır', async ({
  page,
}) => {
  for (const screen of ['logs', 'live', 'alarms']) {
    const route = '/#' + screen
    await page.goto(route)
    const input = page.getByRole('searchbox')
    await input.fill('bağlantı')
    await expect(page).toHaveURL(/q=/)
    const address = page.url()
    await page.locator('nav a[href="#' + screen + '"]').click()
    await expect(page).toHaveURL(address)
    await expect(input).toHaveValue('bağlantı')
    await page.evaluate((hash) => {
      location.hash = hash
    }, screen)
    await expect(input).toHaveValue('')
    await page.goBack()
    await expect(input).toHaveValue('bağlantı')
    await page.reload()
    await expect(input).toHaveValue('bağlantı')
  }
})

test('İlk sorguda merkez yanıt vermezse panel zaman aşımından sonra kendiliğinden bağlanır', async ({
  page,
}) => {
  await page.clock.install()
  let attempts = 0
  let release!: () => void
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  await page.route('**/api/v1/overview?**', async (route) => {
    if (++attempts === 1) await gate
    await route.continue()
  })
  try {
    await page.goto('/#logs')
    await expect.poll(() => attempts).toBe(1)
    await page.clock.fastForward(31000)
    await expect(page.getByRole('status').filter({ hasText: 'güncel olmayabilir' })).toBeVisible()
    expect(attempts).toBe(1)
    await page.clock.fastForward(15000)
    await page.clock.fastForward(5000)
    await expect(page.locator('.history-row.data-row').first()).toBeVisible()
    await expect(page.getByText(/güncel olmayabilir|45 saniye/)).toHaveCount(0)
    expect(attempts).toBeGreaterThanOrEqual(2)
  } finally {
    release()
    await page.unrouteAll({ behavior: 'wait' })
  }
})

test('Sekmeye dönünce veya güncelleme sürdürülünce eski veri uyarısı yalnızca yanıt gecikirse çıkar', async ({
  page,
}) => {
  await page.clock.install()
  let requests = 0
  let gate = Promise.resolve()
  let release = () => {}
  await page.route(/\/api\/v1\/(logs|overview)\?/, async (route) => {
    requests++
    await gate
    await route.continue()
  })
  const hide = (hidden: boolean) =>
    page.evaluate((hidden) => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: hidden })
      document.dispatchEvent(new Event('visibilitychange'))
    }, hidden)
  const updates = (action: string) => page.getByLabel('Otomatik güncellemeyi ' + action).click()
  const stale = page.getByRole('status').filter({ hasText: 'güncel olmayabilir' })
  try {
    await page.goto('/#logs')
    await expect(page.locator('.history-row.data-row').first()).toBeVisible()
    for (const [leave, back] of [
      [() => hide(true), () => hide(false)],
      [() => updates('duraklat'), () => updates('başlat')],
    ]) {
      await leave()
      await page.clock.pauseAt((await page.evaluate(() => Date.now())) + 31000)
      gate = new Promise((resolve) => {
        release = resolve
      })
      requests = 0
      await back()
      await expect.poll(() => requests).toBe(2)
      await page.clock.runFor(1900)
      await expect(stale).toHaveCount(0)
      await page.clock.runFor(200)
      await expect(stale).toBeVisible()
      release()
      await expect(stale).toHaveCount(0)
    }
  } finally {
    release()
    await page.unrouteAll({ behavior: 'wait' })
  }
})
