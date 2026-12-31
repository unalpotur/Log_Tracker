import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const base = 'http://127.0.0.1:17867/'
const endpoint = base + 'api/v1/'

test('Planlı bakım yalnızca seçili kaynağı etkiler, çakışma, geçmiş ve erken bitirme', async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const api = page.request
  expect(
    (
      await api.post(endpoint + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD! } })
    ).ok(),
  ).toBeTruthy()
  const { token } = await (await api.post(endpoint + 'agents', { data: { name: 'pilot' } })).json()
  const headers = { Authorization: 'Bearer ' + token }
  const sync = () =>
    api.post(endpoint + 'agent/sync', {
      headers,
      data: {
        host: 'linux',
        sources: [
          { kind: 'docker', name: 'face-engine', key: 'current', state: 'running' },
          { kind: 'service', name: 'api.service', key: 'api.service', state: 'running' },
        ],
      },
    })
  expect((await sync()).ok()).toBeTruthy()
  expect((await api.patch(endpoint + 'sources/1', { data: { tracked: true } })).ok()).toBeTruthy()
  const [watch] = await (await sync()).json()
  await page.goto(base + '#notifications')
  const open = page.getByRole('button', { name: 'Bakım planla', exact: true })
  const panel = page.locator('.window-list')
  const d = page.getByRole('dialog')
  const choose = (name: string, value: string) =>
    d.getByRole('combobox', { name, exact: true }).selectOption(value)
  const button = (name: string) => d.getByRole('button', { name, exact: true })
  const check = async () => {
    for (const width of [1360, 820, 768, 390, 320]) {
      await page.setViewportSize({ width, height: 800 })
      expect(
        await page.evaluate(() =>
          [document.documentElement, ...document.querySelectorAll('dialog')].every(
            (el) => el.scrollWidth <= el.clientWidth,
          ),
        ),
      ).toBeTruthy()
    }
    const axe = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
      .analyze()
    expect(axe.violations.map((v) => v.id)).toEqual([])
  }
  await expect(open).toBeEnabled()
  await open.focus()
  await open.press('Enter')
  await expect(d).toBeVisible()
  expect(await d.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
  await open.click()
  await choose('Ajan', '1')
  await expect(button('Bakımı başlat')).toBeDisabled()
  await choose('Kapsam', '1')
  await expect(d.getByRole('option', { name: /api.service/ })).toHaveCount(0)
  await choose('Başlangıç', 'later')
  await expect(d.locator('input[type=datetime-local]')).toBeVisible()
  await d.getByLabel('Süre (dakika)').fill('45')
  await d.getByLabel('Bakım notu').fill('plan-' + 'x'.repeat(110))
  await check()
  await button('Planı kaydet').click()
  await expect(panel.getByText('Planlandı', { exact: true })).toBeVisible()
  await expect(page.locator('.window-row')).toContainText('face-engine')
  const plan = (await (await api.get(endpoint + 'maintenance-windows')).json()).windows[0]
  expect(plan.ends - plan.starts).toBe(45 * 60000)
  expect(plan.sourceId).toBe(1)
  await check()
  await open.click()
  await choose('Ajan', '1')
  await choose('Kapsam', '0')
  await choose('Başlangıç', 'later')
  await button('Planı kaydet').click()
  await expect(d.getByRole('alert')).toContainText('başka bir bakım planı')
  await expect(d.locator('[tabindex="-1"]')).toBeFocused()
  await button('Vazgeç').click()
  await panel.getByRole('button', { name: /face-engine · İptal et/ }).click()
  await button('Planı iptal et').click()
  await panel.locator('summary').click()
  await expect(panel.locator('details')).toContainText('İptal edildi')
  await open.click()
  await choose('Ajan', '1')
  await choose('Kapsam', '1')
  await d.getByLabel('Bakım notu').fill('Sürüm denemesi')
  await button('Bakımı başlat').click()
  await expect(panel.getByText('Bakımda', { exact: true })).toBeVisible()
  await page.reload()
  await expect(panel).toContainText('Sürüm denemesi')
  await page.goto(base + '#agents/1')
  const source = page.locator('.source-row.data-row')
  await expect(source.filter({ hasText: 'face-engine' })).toContainText('Bakımda')
  await expect(source.filter({ hasText: 'api.service' })).not.toContainText('Bakımda')
  await check()
  expect(
    (
      await api.post(endpoint + 'agent/batch', {
        headers,
        data: {
          sourceId: 1,
          dockerKey: 'current',
          from: watch.from,
          to: watch.from + 1,
          events: [{ uid: 'a', at: watch.from, message: 'ERROR trial' }],
        },
      })
    ).ok(),
  ).toBeTruthy()
  await page.goto(base + '#alarms')
  const alarm = page.locator('.history-row.data-row').filter({ hasText: 'ERROR trial' })
  await expect(alarm).toContainText('Bakımda')
  await alarm.click()
  await expect(d).toContainText('dış bildirimler')
  await page.keyboard.press('Escape')
  await page.goto(base + '#notifications')
  await panel.getByRole('button', { name: /face-engine · Bitir/ }).click()
  await button('Bakımı bitir').click()
  await expect(panel.getByRole('status')).toContainText('Bakım sona erdi')
  await panel.locator('summary').click()
  await expect(panel.locator('details')).toContainText('Erken bitti')
  await check()
  await page.goto(base + '#alarms')
  await expect(alarm).toHaveCount(1)
  await expect(alarm).not.toContainText('Bakımda')
  await page.goto(base + '#audit')
  await expect(page.getByRole('button', { name: /Bakım planlama.*Başarılı/ })).toHaveCount(2)
  await expect(page.getByRole('button', { name: /Bakım planlama.*Reddedildi/ })).toHaveCount(1)
  await expect(page.locator('.audit')).not.toContainText('Sürüm denemesi')
})
