import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const base = 'http://127.0.0.1:17863/'
const api = base + 'api/v1/'

// Real authenticated API, in-memory database, no machine or external channel.
async function createSource(page: Page) {
  const request = page.request
  const login = await request.post(api + 'login', {
    data: { password: process.env.TEST_LOGSCOPE_PASSWORD },
  })
  expect(login.ok()).toBeTruthy()
  const agent = await (
    await request.post(api + 'agents', { data: { name: 'live-' + Date.now() } })
  ).json()
  const headers = { Authorization: 'Bearer ' + agent.token }
  const inventory = {
    host: 'live',
    sources: [{ kind: 'docker', key: 'queue', name: 'queue', state: 'running' }],
  }
  const sync = () => request.post(api + 'agent/sync', { headers, data: inventory })
  await sync()
  const [source] = await (await request.get(api + 'agents/' + agent.id + '/sources')).json()
  expect(
    (await request.patch(api + 'sources/' + source.id, { data: { tracked: true } })).ok(),
  ).toBeTruthy()
  const [watch] = await (await sync()).json()
  let cursor = watch.from
  async function send(...messages: string[]) {
    const from = cursor++
    const data = {
      sourceId: source.id,
      from,
      to: cursor,
      events: messages.map((message, index) => ({ at: from, uid: from + '-' + index, message })),
    }
    const reply = await request.post(api + 'agent/batch', { headers, data })
    expect(reply.ok()).toBeTruthy()
  }
  return { agent, source, send, url: base + '#live?agent=' + agent.id + '&source=' + source.id }
}

test('Canlı akış, duraklatma, uzun mesaj, filtre ve arşive geçiş', async ({ page }) => {
  const { agent, source, send } = await createSource(page)
  await page.goto(base + '#agents/' + agent.id)
  await page.getByRole('link', { name: 'queue canlı logları' }).click()
  const state = page.locator('.live-state')
  const rows = page.locator('.live-row')
  await expect(state).toHaveText('Bağlı')
  await expect(page.getByLabel('Ajan', { exact: true })).toHaveValue(String(agent.id))
  await expect(page.getByLabel('Kaynak', { exact: true })).toHaveValue(String(source.id))
  await expect(page.getByText(/yeni kayıtlar bekleniyor/)).toBeVisible()
  await send('INFO sipariş başladı')
  await expect(rows).toHaveCount(1)
  await page.getByRole('button', { name: 'Duraklat', exact: true }).press('Enter')
  const message = 'ERROR checkout ' + 'x'.repeat(4095) + ' şüphesiz tamamı'
  await send('WARNING sipariş gecikti', message)
  await expect(page.getByText('2 yeni kayıt')).toBeVisible()
  await expect(rows).toHaveCount(1)
  const alarms = await (await page.request.get(api + 'alarms?source=' + source.id)).json()
  expect(alarms.rows).toHaveLength(1)
  await page.getByRole('button', { name: 'Devam et' }).click()
  await expect(rows).toHaveCount(3)
  await expect(rows.last()).toContainText('…')
  await rows.last().press('Enter')
  const modal = page.getByRole('dialog')
  await expect(modal.locator('pre')).toHaveText(message)
  await send('INFO sonraki')
  await expect(page.getByText('1 yeni kayıt')).toBeAttached()
  await page.keyboard.press('Escape')
  await expect(rows.nth(2)).toBeFocused()
  await expect(rows).toHaveCount(4)
  await page.getByLabel('Log seviyesi').selectOption('error')
  await page.getByRole('searchbox').fill('CHECKOUT')
  await expect(rows).toHaveCount(1)
  await send('ERROR unrelated', 'INFO checkout', 'ERROR checkout ikinci')
  await expect(rows).toHaveCount(2)
  await expect(rows.last()).toContainText('ikinci')
  await page.getByRole('link', { name: 'Arşivde aç' }).click()
  await expect(page.locator('.history-row.data-row')).toHaveCount(2)
  await expect(page.getByRole('searchbox')).toHaveValue('CHECKOUT')
  await page.getByRole('link', { name: 'Canlı izle' }).click()
  await expect(rows).toHaveCount(2)
  await expect(page.getByLabel('Log seviyesi')).toHaveValue('error')
  await page.request.post(api + 'logout', { data: {} })
  await expect(page.getByLabel('Parola')).toBeVisible()
  await expect(rows).toHaveCount(0)
})

test('Kesintide imleçten devam, kaydırırken sabit görünüm ve sınırlı pencere', async ({ page }) => {
  const { url, send } = await createSource(page)
  const connections: string[] = []
  await page.route('**/api/v1/logs/stream**', (route) => {
    connections.push(route.request().url())
    return connections.length === 1 ? route.abort('connectionfailed') : route.continue()
  })
  await send('başlangıç')
  await page.goto(url)
  const rows = page.locator('.live-row')
  await expect(page.locator('.live-state')).toHaveText('Yeniden bağlanıyor')
  await expect(rows).toHaveCount(1)
  const range = (from: number, size: number) =>
    Array.from({ length: size }, (_, i) => 'batch ' + (from + i))
  await send(...range(1, 120))
  const view = page.getByRole('region', { name: 'Canlı log kayıtları' })
  await expect(rows).toHaveCount(100)
  await expect(rows.last()).toContainText('batch 120')
  await expect(rows.first()).toContainText('batch 21')
  const distance = () => view.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)
  await expect.poll(distance).toBeLessThan(2)
  await view.evaluate((el) => {
    el.scrollTop = 0
  })
  await expect(page.getByText('Duraklatıldı', { exact: true })).toBeVisible()
  // Reproduce the visibility events sent when a user hides and restores a tab.
  const hide = (hidden: boolean) =>
    page.evaluate((hidden) => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: hidden })
      document.dispatchEvent(new Event('visibilitychange'))
    }, hidden)
  await hide(true)
  await send(...range(121, 208))
  await hide(false)
  await expect(page.getByText(/208 yeni kayıt/)).toBeVisible()
  expect(new URL(connections.at(-1)!).searchParams.get('after')).toMatch(/^\d+$/)
  await expect(rows.first()).toContainText('batch 21')
  await expect(rows.last()).toContainText('batch 120')
  expect(await view.evaluate((el) => el.scrollTop)).toBe(0)
  await page.getByRole('button', { name: 'Devam et' }).click()
  await expect(rows).toHaveCount(100)
  await expect(rows.first()).toContainText('batch 229')
  await expect(rows.last()).toContainText('batch 328')
  await expect.poll(distance).toBeLessThan(2)
  await page.getByRole('link', { name: 'Arşivde aç' }).click()
  await expect(page.getByText('Sonraki')).toBeVisible()
})

test('Sabit ID seçilince aynı adlı yeni konteynerin logları eski takiple karışmaz', async ({ page }) => {
  const { url, agent, send } = await createSource(page)
  await send('önceki konteyner')
  await page.goto(base + '#agents/' + agent.id)
  const settings = page.getByRole('button', { name: /^queue .*takip ayarları/i })
  await expect(settings).toContainText('Ada göre')
  await settings.press('Enter')
  const toggle = page.getByRole('switch', { name: 'Konteyner yeniden oluşturulduğunda takibe devam et' })
  await expect(toggle).toBeChecked()
  await toggle.press('Space')
  await expect(toggle).not.toBeChecked()
  await page.getByRole('button', { name: 'Kaydet' }).click()
  await expect(settings).toContainText('Sabit ID')
  await page.reload()
  await expect(settings).toContainText('Sabit ID')
  const updated = await page.request.post(api + 'agent/sync', {
    headers: { Authorization: 'Bearer ' + agent.token },
    data: {
      host: 'live',
      sources: [{ kind: 'docker', key: 'new-queue', name: 'queue', state: 'running' }],
    },
  })
  expect(await updated.json()).toEqual([])
  await page.goto(url)
  await expect(page.getByText(/Bu kaynak son envanterde yok/)).toBeVisible()
  await expect(page.getByText(/sabitlenmiş/)).toBeVisible()
  await expect(page.locator('.live-row')).toContainText('önceki konteyner')
  const source = page.getByLabel('Kaynak', { exact: true })
  await expect(source.locator('option:checked')).toHaveText('queue (envanterde yok)')
  await source.selectOption({ label: 'queue' })
  await expect(page.getByText(/Bu kaynağın takibi kapalı/)).toBeVisible()
  await expect(page.locator('.live-row')).toHaveCount(0)
})

test('Compose değişikliği aynı canlı akışta, arşivde ve takip geçmişinde görünür', async ({ page }) => {
  const { url, agent, source, send } = await createSource(page)
  const compose = { project: 'corvo-identify', service: 'face-engine' }
  const sync = async (...containers: { key: string; name: string }[]) => {
    const reply = await page.request.post(api + 'agent/sync', {
      headers: { Authorization: 'Bearer ' + agent.token },
      data: {
        host: 'live',
        sources: containers.map((item) => ({
          ...item,
          kind: 'docker',
          state: 'running',
          detail: 'registry.local/example/app:1.0',
          compose,
        })),
      },
    })
    expect(reply.ok()).toBeTruthy()
    return reply.json()
  }
  await sync({ key: 'queue', name: 'queue' })
  await send('INFO önce')
  await page.goto(url)
  const rows = page.locator('.live-row')
  await expect(rows).toHaveCount(1)
  const replacement = { key: 'a'.repeat(64), name: 'worker' }
  expect(await sync(replacement, { key: 'b'.repeat(64), name: 'worker-2' })).toEqual([])
  await expect(page.getByText(/Birden fazla konteyner eşleşti/)).toBeVisible({ timeout: 10000 })
  expect(await sync(replacement)).toMatchObject([{ id: source.id, key: replacement.key }])
  await send('INFO sonra')
  await expect(rows).toHaveCount(2)
  await expect(rows.last()).toContainText('sonra')
  await page.getByRole('link', { name: 'Arşivde aç' }).click()
  await expect(page.locator('.history-row.data-row')).toHaveCount(2)
  await page.goto(base + '#agents/' + agent.id)
  await page.getByRole('searchbox').fill(compose.project)
  const button = page.getByRole('button', { name: /^worker .*takip ayarları/i })
  await expect(button).toContainText('Compose')
  await page.emulateMedia({ reducedMotion: 'reduce' })
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 780 })
    await button.press('Enter')
    const dlg = page.getByRole('dialog')
    await expect(dlg.getByRole('switch')).toBeChecked()
    await expect(dlg.getByText('corvo-identify')).toBeVisible()
    await expect(dlg.getByText('face-engine', { exact: true })).toBeVisible()
    const changes = dlg.getByRole('region', { name: 'Konteyner değişiklikleri' })
    await expect(changes.getByRole('listitem')).toHaveCount(1)
    await expect(changes).toContainText('queue → worker')
    await expect(changes).toContainText('aaaaaaaaaaaa')
    expect(
      await dlg.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= window.innerWidth,
      ),
    ).toBeTruthy()
    if (width === 390) {
      const results = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze()
      expect(results.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
    }
    await page.keyboard.press('Escape')
    await expect(button).toBeFocused()
  }
})

test('Canlı log ekranı, klavye, ekran boyutları ve erişilebilirlik', async ({ page }) => {
  test.setTimeout(60000)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/')
  await page.getByRole('link', { name: 'Canlı loglar' }).press('Enter')
  const rows = page.locator('.live-row')
  await expect(rows).toHaveCount(100)
  await page.getByRole('button', { name: 'Satırları sar' }).press('Enter')
  await expect(page.getByRole('button', { name: 'Satırları sar' })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  for (const [w, h] of [
    [1440, 900],
    [1024, 768],
    [768, 1024],
    [812, 375],
    [390, 844],
    [320, 740],
  ]) {
    await page.setViewportSize({ width: w, height: h })
    const sizes = await page.evaluate(() => [
      document.documentElement.scrollWidth,
      ...Array.from(
        document.querySelectorAll('.live-viewport,.live-toolbar,.rail'),
        (el) => el.scrollWidth,
      ),
    ])
    expect.soft(Math.max(...sizes), String(w)).toBeLessThanOrEqual(w)
    if (w === 1440 || w === 390) {
      const scan = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze()
      expect.soft(scan.violations.map((v) => [v.id, v.nodes[0].target])).toEqual([])
    }
  }
  await rows.last().press('ArrowUp')
  await expect(rows.nth(98)).toBeFocused()
  await page.keyboard.press('Home')
  await expect(rows.first()).toBeFocused()
  await page.keyboard.press('End')
  await expect(rows.last()).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('dialog')).toBeVisible()
  expect(await page.getByRole('dialog').evaluate((el) => getComputedStyle(el).animationName)).toEqual(
    'none',
  )
  await page.keyboard.press('Escape')
  await expect(rows.last()).toBeFocused()
  await page.setViewportSize({ width: 375, height: 812 })
  await page.addStyleTag({ content: 'html{font-size:32px !important}' })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})
