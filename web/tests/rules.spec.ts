import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

async function checkEditor(page: Page) {
  const dlg = page.getByRole('dialog')
  for (const width of [1440, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 820 })
    const overflow = await dlg.evaluate((d) =>
      [d, ...d.querySelectorAll('.rule-body,.rule-section:not([hidden])')]
        .filter((el) => el.scrollWidth > el.clientWidth + 1)
        .map((el) => el.className),
    )
    expect.soft(overflow, 'editor at ' + width).toEqual([])
    expect(await dlg.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
  }
  const { violations } = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect.soft(violations.map((v) => [v.id, v.nodes.slice(0, 2).map((n) => n.target)])).toEqual([])
}

test('Kural doğrulama, çoklu koşullar, örnek deneme ve klavye', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/#agents/2')
  const open = page.getByRole('button', { name: 'nginx.service alarm kuralı' })
  await open.focus()
  await open.press('Enter')
  const dlg = page.getByRole('dialog')
  const button = (name: string) => dlg.getByRole('button', { name, exact: true })
  const conditions = dlg.getByRole('button', { name: /Koşullar/ })
  await conditions.click()
  await button('Grup ekle').click()
  const value = dlg.getByLabel('1. grup, 1. koşul değeri')
  await expect(value).toBeFocused()
  await value.fill('checkout')
  await button('Koşul ekle').click()
  const regex = dlg.getByLabel('1. grup, 2. koşul değeri')
  await dlg.getByLabel('1. grup, 2. koşul türü').selectOption('regex')
  await regex.fill('[')
  await button('Kaydet').click()
  await expect(dlg.getByRole('alert')).toContainText('1. grup, 2. koşul')
  await expect(regex).toBeFocused()
  await expect(regex).toHaveAttribute('aria-invalid', 'true')
  await regex.fill('(?i)status=5[0-9]{2}')
  await button('Grup ekle').click()
  await dlg.getByLabel('Gruplar arası').selectOption('all')
  await dlg.getByLabel('2. grup bağlantısı').selectOption('any')
  await dlg.getByLabel('2. grup, 1. koşul türü').selectOption('level')
  await dlg.getByRole('region', { name: '2. grup' }).getByRole('button', { name: 'Koşul ekle' }).click()
  await dlg.getByLabel('2. grup, 2. koşul değeri').fill('payment')
  await button('İstisna ekle').click()
  await dlg.getByLabel('1. istisna değeri').fill('probe')
  await dlg.getByLabel('Kural modu').selectOption('filter')
  await checkEditor(page)
  await button('Kuralı dene').click()
  const result = dlg.getByRole('status')
  await button('Örneği dene').press('Enter')
  await expect(dlg.getByRole('alert')).toContainText('Örnek mesaj')
  await expect(dlg.getByLabel('Örnek log')).toBeFocused()
  for (const [sample, outcome] of [
    ['WARNING checkout STATUS=502', 'Özel alarm'],
    ['INFO checkout status=502', 'Gruplar eşleşmedi'],
    ['ERROR checkout status=502 payment probe', 'İstisna eşleşti'],
    ['FATAL probe', 'Kritik alarm'],
  ]) {
    await dlg.getByLabel('Örnek log').fill(sample)
    await expect(result).toBeEmpty()
    await button('Örneği dene').click()
    await expect(result).toContainText(outcome)
    await expect(button('Örneği dene')).toBeFocused()
  }
  await checkEditor(page)
  await conditions.click()
  await button('1. grubu sil').click()
  await expect(dlg.getByLabel('1. grup, 2. koşul değeri')).toHaveValue('payment')
  await button('1. grup, 2. koşul sil').click()
  await button('1. istisna sil').click()
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
})

test('Kaydedilen taslak yalnız seçili kaynağa uygulanır ve istisnalar arşivde kalır', async ({
  page,
}) => {
  const base = 'http://127.0.0.1:17863/'
  const url = base + 'api/v1/'
  const login = await page.request.post(url + 'login', {
    data: { password: process.env.TEST_LOGSCOPE_PASSWORD },
  })
  expect(login.ok()).toBeTruthy()
  const agent = await (
    await page.request.post(url + 'agents', { data: { name: 'rules-' + Date.now() } })
  ).json()
  const headers = { Authorization: 'Bearer ' + agent.token }
  const sync = async () =>
    (
      await page.request.post(url + 'agent/sync', {
        headers,
        data: {
          host: 'local',
          sources: ['checkout', 'search'].map((key) => ({
            kind: 'service',
            key: key + '.service',
            name: key + '.service',
            state: 'running',
          })),
        },
      })
    ).json()
  await sync()
  const list = async () => (await page.request.get(url + 'agents/' + agent.id + '/sources')).json()
  for (const source of await list()) {
    const follow = await page.request.patch(url + 'sources/' + source.id, { data: { tracked: true } })
    expect(follow.ok()).toBeTruthy()
  }
  const watches = await sync()
  await page.goto(base + '#agents/' + agent.id)
  const open = page.getByRole('button', { name: 'checkout.service alarm kuralı' })
  await open.click()
  const dlg = page.getByRole('dialog')
  const click = async (name: string) => dlg.getByRole('button', { name, exact: true }).click()
  const advanced = dlg.getByRole('button', { name: /Koşullar/ })
  await dlg.getByLabel('Benzer hataları grupla').check()
  await dlg.getByLabel('Devam satırlarını birleştir').check()
  await dlg.getByLabel('Hata eşiği').fill('2')
  await advanced.click()
  await click('Grup ekle')
  await dlg.getByLabel('1. grup, 1. koşul türü').selectOption('regex')
  await dlg.getByLabel('1. grup, 1. koşul değeri').fill('status=5[0-9]{2}')
  await click('İstisna ekle')
  await dlg.getByLabel('1. istisna türü').selectOption('regex')
  await dlg.getByLabel('1. istisna değeri').fill('(?i)probe')
  await click('Kuralı dene')
  await dlg.getByLabel('Örnek log').fill('ERROR status=503')
  await click('Örneği dene')
  await expect(dlg.getByRole('status')).toContainText('hata eşiğine sayılır')
  const getRows = async (path: string) =>
    (await (await page.request.get(url + path + '?agent=' + agent.id)).json()).rows
  expect(await getRows('alarms')).toHaveLength(0)
  expect(await getRows('logs')).toHaveLength(0)
  await click('Kaydet')
  await expect(dlg).toHaveCount(0)
  await page.reload()
  await open.click()
  await expect(dlg.getByLabel('Benzer hataları grupla')).toBeChecked()
  await expect(dlg.getByLabel('Devam satırlarını birleştir')).toBeChecked()
  expect((await sync()).filter((x: { multiline?: boolean }) => x.multiline)).toHaveLength(1)
  await advanced.click()
  await expect(dlg.getByLabel('1. grup, 1. koşul değeri')).toHaveValue('status=5[0-9]{2}')
  await expect(dlg.getByLabel('1. istisna değeri')).toHaveValue('(?i)probe')
  await page.keyboard.press('Escape')
  for (const watch of watches) {
    const res = await page.request.post(url + 'agent/batch', {
      headers,
      data: {
        sourceId: watch.id,
        from: watch.from,
        to: watch.from + 100,
        events: [
          { uid: 'a', at: watch.from, message: 'INFO status=502' },
          { uid: 'b', at: watch.from + 1, message: 'ERROR PROBE status=502' },
          { uid: 'c', at: watch.from + 2, message: 'ERROR status=503' },
        ],
      },
    })
    expect(res.ok()).toBeTruthy()
  }
  const alarms = await getRows('alarms')
  expect(alarms).toHaveLength(3)
  expect(alarms.filter((a: { source: string }) => a.source === 'checkout.service')).toMatchObject([
    { level: 'custom', message: 'INFO status=502' },
  ])
  expect(await getRows('logs')).toHaveLength(6)
  const selected = (await list()).find((s: { name: string }) => s.name === 'checkout.service')
  await page.goto(base + '#logs?agent=' + agent.id + '&source=' + selected.id)
  await page.getByText('ERROR PROBE status=502').click()
  await expect(dlg).toContainText('bir istisnayla eşleştiği için')
  await page.keyboard.press('Escape')
  await page.goto(base + '#agents/' + agent.id)
  await open.click()
  await dlg.getByLabel('Benzer hataları grupla').uncheck()
  await dlg.getByLabel('Devam satırlarını birleştir').uncheck()
  await advanced.click()
  await click('1. grubu sil')
  await click('1. istisna sil')
  await click('Kaydet')
  await expect(dlg).toHaveCount(0)
  expect((await list()).find((s: { id: number }) => s.id === selected.id).rules).toBeNull()
  await page.goto(base + '#logs?agent=' + agent.id + '&source=' + selected.id)
  await page.getByText('ERROR PROBE status=502').click()
  await expect(dlg).toContainText('bir istisnayla eşleştiği için')
})
