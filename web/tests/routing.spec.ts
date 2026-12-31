import { test, expect } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const origin = 'http://127.0.0.1:17868'
const endpoint = origin + '/api/v1/'

test('Kanal yönlendirmesi, önizleme, çakışan oturum ve kapsamı genişletme onayı', async ({
  page,
  browser,
}) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const api = page.request
  const post = async (path: string, data: object) => {
    const res = await api.post(endpoint + path, { data })
    expect(res.ok()).toBeTruthy()
    return res.json()
  }
  const login = { password: process.env.TEST_LOGSCOPE_PASSWORD! }
  await post('login', login)
  const { token } = await post('agents', { name: 'pilot' })
  await post('access/groups', { name: 'İzmir', version: 1, agentIds: [1] })
  const sync = await api.post(endpoint + 'agent/sync', {
    headers: { Authorization: 'Bearer ' + token },
    data: {
      host: 'linux',
      sources: [
        { kind: 'docker', key: 'one', name: 'face-engine', state: 'running' },
        { kind: 'service', key: 'worker.service', name: 'worker.service', state: 'running' },
      ],
    },
  })
  expect(sync.ok()).toBeTruthy()
  expect((await api.patch(endpoint + 'sources/1', { data: { tracked: true } })).ok()).toBeTruthy()
  await page.goto(origin + '/#notifications')
  const open = page.getByRole('button', { name: 'Webhook yönlendirme' })
  const dialog = page.getByRole('dialog')
  const button = (name: string) => dialog.getByRole('button', { name, exact: true })
  const select = (name: string, value: string) =>
    dialog.getByRole('combobox', { name, exact: true }).selectOption(value)
  const save = button('Kaydet')
  async function layout() {
    for (const width of [1360, 960, 820, 390, 320]) {
      await page.setViewportSize({ width, height: 780 })
      expect(
        await page.evaluate(() =>
          [
            document.documentElement,
            ...document.querySelectorAll('dialog,.route-rule,.routing-form,.channel-row'),
          ].every((e) => e.scrollWidth <= e.clientWidth),
        ),
      ).toBeTruthy()
    }
    const axe = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
      .analyze()
    expect(axe.violations.map((v) => v.id)).toEqual([])
  }
  await open.focus()
  await open.press('Enter')
  await expect(dialog).toBeVisible()
  expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
  await open.click()
  await select('Gönderilecek alarmlar', 'filtered')
  await select('Kapsam', 'source')
  await select('Ajan', '1')
  await select('Kaynak', '1')
  await expect(dialog.getByRole('option', { name: /worker.service/ })).toHaveCount(0)
  await expect(dialog.getByRole('checkbox', { name: 'GPU sürücüsü' })).toHaveCount(0)
  await expect(save).toBeDisabled()
  await dialog.getByRole('checkbox', { name: 'Kritik log' }).check()
  await dialog.getByRole('checkbox', { name: 'Docker durumu' }).check()
  await button('Kural ekle').click()
  const added = dialog.getByRole('group', { name: '2. kural', exact: true })
  const scope = added.getByRole('combobox', { name: 'Kapsam' })
  await expect(scope).toBeFocused()
  await scope.selectOption('group')
  await added.getByRole('combobox', { name: 'Müşteri grubu' }).selectOption('1')
  await added.getByRole('checkbox', { name: 'GPU sürücüsü' }).check()
  await layout()
  await save.click()
  await expect(open).toContainText('2 kural')
  await page.reload()
  await open.click()
  await expect(dialog.getByRole('checkbox', { name: 'GPU sürücüsü' })).toBeChecked()
  await button('2. kuralı sil').click()
  await expect(dialog.getByRole('combobox', { name: 'Kapsam' })).toBeFocused()
  // A separate administrator changes the destination while the draft is open.
  const other = await browser.newContext()
  try {
    expect((await other.request.post(endpoint + 'login', { data: login })).ok()).toBeTruthy()
    expect(
      (
        await other.request.put(endpoint + 'notifications/webhook', {
          data: { enabled: true, url: 'https://127.0.0.1:1/local-only' },
        })
      ).ok(),
    ).toBeTruthy()
  } finally {
    await other.close()
  }
  await save.click()
  await expect(dialog.getByRole('alert')).toContainText('Kanal veya yönlendirme değişti')
  await expect(dialog.locator('[tabindex="-1"]')).toBeFocused()
  await page.keyboard.press('Escape')
  await page.reload()
  await expect(open).toContainText('2 kural')
  const tryButton = page.getByRole('button', { name: 'Yönlendirmeyi dene' })
  const show = button('Sonucu göster')
  const webhook = dialog.locator('.route-result-row').filter({ hasText: 'Webhook' })
  await tryButton.click()
  await select('Ajan', '1')
  await select('Kaynak', '1')
  await select('Alarm türü', 'critical')
  await show.click()
  await expect(webhook).toContainText('Gönderilir')
  await layout()
  await select('Alarm türü', 'error')
  await expect(webhook).toHaveCount(0)
  await show.click()
  await expect(webhook).toContainText('Kural dışı')
  await select('Kaynak', '0')
  await select('Alarm türü', 'gpu_driver')
  await show.click()
  await expect(webhook).toContainText('Gönderilir')
  await post('maintenance-windows', { agentId: 1, sourceId: 0, starts: 0, durationMinutes: 5 })
  await show.click()
  await expect(webhook).toContainText('Bakımda')
  await page.keyboard.press('Escape')
  await expect(tryButton).toBeFocused()
  const result = await (await api.get(endpoint + 'notifications')).json()
  expect(result.history).toEqual([])
  await open.click()
  await select('Gönderilecek alarmlar', 'all')
  await expect(save).toBeDisabled()
  await dialog.getByRole('checkbox', { name: /Kuralları kaldırıp/ }).check()
  await save.click()
  await expect(open).toHaveText('Yönlendirme')
  await page.goto(origin + '/#audit')
  await expect(page.getByRole('button', { name: /Bildirim yönlendirme.*Başarılı/ })).toHaveCount(2)
  await expect(page.getByRole('button', { name: /Bildirim yönlendirme.*Reddedildi/ })).toHaveCount(1)
  await expect(page.locator('.audit')).not.toContainText('local-only')
})

test('Demo yönlendirme ayarlarını ve önizlemeyi sunmaz', async ({ page }) => {
  await page.goto('/#notifications')
  await expect(page.getByRole('heading', { name: 'Bildirim kanalları' })).toBeVisible()
  await expect(page.getByRole('button', { name: /yönlendirme/i })).toHaveCount(0)
})
