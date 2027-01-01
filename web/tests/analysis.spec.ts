import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Alarm analizi istekle başlar ve kural tabanlı sonucu klavyeyle gösterir', async ({
  page,
}, info) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const requests: string[] = []
  page.on('request', (r) => {
    if (r.url().endsWith('/analyze')) requests.push(r.url())
  })
  await page.goto('/#alarms')
  const row = page
    .locator('.history-row.data-row')
    .filter({ hasText: 'Database connection limit exceeded' })
    .first()
  await row.focus()
  await row.press('Enter')
  const dialog = page.getByRole('dialog')
  const area = dialog.getByRole('region', { name: 'Hata analizi' })
  const start = area.getByRole('button', { name: 'Analiz et', exact: true })
  await expect(start).toHaveAttribute('aria-expanded', 'false')
  expect(requests).toHaveLength(0)
  await start.press('Enter')
  await expect(area.getByText('Kural tabanlı')).toBeVisible()
  await expect(area.getByText('Bağlantı havuzu dolu', { exact: true })).toBeVisible()
  await expect(area.getByRole('listitem')).toHaveCount(2)
  await expect(area.getByText('Olası neden')).toBeVisible()
  expect(requests).toHaveLength(1)
  expect(requests[0]).toMatch(/\/alarms\/\d+\/analyze$/)
  for (const width of [1440, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 1050 })
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBeTruthy()
    expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
    if (width === 1440 || width === 390)
      await dialog.screenshot({ path: info.outputPath('analysis-' + width + '.png') })
  }
  const violations = (
    await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
  ).violations
  expect(violations.map((v) => v.id)).toEqual([])
  await area.getByRole('button', { name: 'Gizle' }).press('Space')
  await expect(start).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(row).toBeFocused()
  await page.goto('/#alarms?category=agent_offline')
  await page.locator('.history-row.data-row').first().click()
  await start.click()
  await expect(area.getByText('Ajan bağlantısı kesildi', { exact: true })).toBeVisible()
  await expect(dialog.getByRole('status')).toHaveText('Açık')
  await expect(area.locator('details')).toHaveCount(0)
})

test('Log analizi iptal, yeniden deneme, ilişkili satır ve yerel model etiketini destekler', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 720 })
  let attempt = 0
  let release!: () => void
  const wait = new Promise<void>((resolve) => {
    release = resolve
  })
  await page.route('**/api/v1/logs/*/analyze', async (route) => {
    expect(route.request().method()).toBe('POST')
    expect(route.request().postDataJSON()).toEqual({})
    attempt++
    if (attempt === 1) {
      await wait
      return route.abort()
    }
    if (attempt === 2) return route.fulfill({ status: 404, json: { error: 'Kayıt bulunamadı.' } })
    await route.fulfill({
      json: {
        engine: 'ai',
        topic: 'dns',
        title: 'Ad çözümleme sorunu',
        cause: 'Hedef adı çözülemiyor olabilir.',
        steps: ['DNS kaydını denetleyin.', 'Uygulama ayarlarını inceleyin.'],
        nearby: [
          { time: Date.now(), level: 'error', message: '<img src=x> token=*** ' + 'x'.repeat(150) },
        ],
      },
    })
  })
  await page.goto('/#logs')
  await page.locator('.history-row.data-row').first().click()
  const dialog = page.getByRole('dialog')
  const area = dialog.getByRole('region', { name: 'Hata analizi' })
  const start = area.getByRole('button', { name: 'Analiz et', exact: true })
  await start.click()
  await expect.poll(() => attempt).toBe(1)
  await area.getByRole('button', { name: 'İptal et' }).click()
  release()
  await expect(start).toBeVisible()
  await start.click()
  await expect(area.getByRole('alert')).toHaveText('Kayıt bulunamadı.')
  await area.getByRole('button', { name: 'Tekrar dene' }).click()
  await expect(area.getByText('Yerel yapay zekâ')).toBeVisible()
  await expect(area.getByRole('alert')).toHaveCount(0)
  await area.getByText('İncelenen diğer kayıtlar (1)').press('Enter')
  await expect(area.locator('code')).toContainText('<img src=x> token=***')
  await expect(area.locator('img')).toHaveCount(0)
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
  await area.getByRole('button', { name: 'Yeniden analiz et' }).click()
  await expect.poll(() => attempt).toBe(4)
  await expect(area.getByText('Yerel yapay zekâ')).toBeVisible()
  await expect(area.getByRole('button', { name: 'Gizle' })).toBeFocused()
  await page.keyboard.press('Escape')
  await page.locator('.history-row.data-row').nth(1).click()
  await expect(start).toBeVisible()
  await expect(area.getByText('Yerel yapay zekâ')).toHaveCount(0)
})

test('Canlı akıştaki kaydın analizi arşiv kimliğini kullanır', async ({ page }) => {
  await page.goto('/#live')
  await page.locator('.live-row').last().click()
  const area = page.getByRole('region', { name: 'Hata analizi' })
  await area.getByRole('button', { name: 'Analiz et', exact: true }).click()
  await expect(area.getByText('Kural tabanlı')).toBeVisible()
  await expect(area.getByRole('listitem').first()).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('İlişkili alarmın dayanağı ve zamanı klavyeyle incelenebilir', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 })
  await page.route('**/api/v1/alarms/*/analyze', (route) =>
    route.fulfill({
      json: {
        engine: 'rules',
        reason: 'disabled',
        title: 'Bağlantı kurulamadı',
        topic: 'connection_refused',
        cause: 'Bağlantı reddedilmiş olabilir.',
        steps: ['Ayarları inceleyin.'],
        nearby: [],
        related: [
          {
            id: 73,
            agent: 'node-' + 'x'.repeat(80),
            source: 'worker.service',
            level: 'error',
            count: 2,
            time: Date.now() - 75000,
            deltaMs: -75000,
            match: 'topic',
            scope: 'group',
            title: 'Bağlantı reddedildi',
            message: '<img src=x> DB_PASS=*** ' + 'x'.repeat(150),
          },
        ],
      },
    }),
  )
  await page.goto('/#alarms')
  await page.locator('.history-row.data-row').first().click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Analiz et', exact: true }).click()
  await expect(dialog.getByText('İlişkili alarmlar (1)')).toBeVisible()
  const summary = dialog.getByText('Aynı hata türü · Aynı müşteri grubu · 1 dk 15 sn önce')
  await summary.press('Enter')
  const block = dialog.locator('.correlations')
  await expect(block.getByText(/worker.service/)).toBeVisible()
  await expect(block.locator('code')).toContainText('<img src=x> DB_PASS=***')
  await expect(block.locator('img')).toHaveCount(0)
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
  await summary.press('Space')
  await expect(block.locator('code')).not.toBeVisible()
})
