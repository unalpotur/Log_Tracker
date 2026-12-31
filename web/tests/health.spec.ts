import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Çevrimdışı ajanı bul, sağlık alarmını klavyeyle incele ve makineye dön', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/#alarms?category=health')
  const type = page.getByLabel('Alarm türü')
  await expect(type).toHaveValue('health')
  const row = page.locator('.history-row.data-row').filter({ hasText: 'Ajan çevrimdışı' })
  await expect(row).toContainText('staging-01')
  await type.selectOption('log')
  await expect(row).toHaveCount(0)
  await type.selectOption('agent_offline')
  await row.focus()
  await row.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('60 saniye')
  await expect(dialog.getByRole('link', { name: 'İlgili loglar' })).toHaveCount(0)
  await expect(dialog.getByText('Çözüldü olarak işaretle')).toHaveCount(0)
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 812 })
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
  }
  const violations = (
    await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
  ).violations
  expect(violations.map((v) => v.id)).toEqual([])
  await page.keyboard.press('Escape')
  await expect(row).toBeFocused()
  await row.click()
  await dialog.getByRole('link', { name: 'Ajanı gör' }).click()
  await expect(page.getByRole('heading', { name: 'staging-01' })).toBeVisible()
  await page.getByText('1 açık sağlık alarmı').click()
  await expect(type).toHaveValue('health')
  await expect(page.getByLabel('Ajan', { exact: true })).toHaveValue('6')
  await expect(row).toBeVisible()
})

test('Servis ve Docker kesintisi, açık pencerede iyileşme ve kaynağa özel ayar', async ({ page }) => {
  const url = 'http://127.0.0.1:17863/'
  const api = url + 'api/v1/'
  await page.goto(url)
  await page.getByLabel('Parola').fill(process.env.TEST_LOGSCOPE_PASSWORD!)
  await page.getByText('Giriş yap').click()
  await expect(page.getByRole('heading', { name: 'Genel bakış' })).toBeVisible()
  const agent = await (
    await page.request.post(api + 'agents', { data: { name: 'test-' + Date.now() } })
  ).json()
  const sync = async (service: string, docker: string) => {
    const res = await page.request.post(api + 'agent/sync', {
      headers: { Authorization: 'Bearer ' + agent.token },
      data: {
        host: 'test',
        sources: [
          { key: 'sample.service', name: 'sample.service', kind: 'service', state: service },
          { key: 'worker', name: 'worker', kind: 'docker', state: docker },
        ],
      },
    })
    expect(res.ok()).toBeTruthy()
  }
  await sync('running', 'running')
  await page.goto(url + '#agents/' + agent.id)
  await page.getByLabel('Yenile', { exact: true }).click()
  for (const name of ['sample.service', 'worker']) {
    const source = page.locator('.source-row.data-row').filter({ hasText: name })
    await source.getByRole('button', { name: 'Takip et' }).click()
    await expect(source.getByText('Takibi bırak')).toBeVisible()
  }
  await sync('failed', 'exited')
  await sync('failed', 'exited')
  await page.getByLabel('Yenile', { exact: true }).click()
  await page.getByText('2 açık sağlık alarmı').click()
  await expect(page.locator('.history-row.data-row')).toHaveCount(2)
  await page.getByLabel('Alarm türü').selectOption('container_down')
  await page.getByText('Docker konteyneri çalışmıyor (exited)').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('status')).toHaveText('Açık')
  await expect(dialog.getByText('İlgili loglar')).toBeVisible()
  await sync('failed', 'running')
  await expect(dialog.getByRole('status')).toHaveText('Düzeldi', { timeout: 10000 })
  await expect(dialog.getByText('Kapanış')).toBeVisible()
  await dialog.getByText('Ajanı gör').click()
  await page.getByRole('button', { name: 'sample.service alarm kuralı' }).click()
  const toggle = page.getByRole('switch', { name: 'Servis durduğunda alarm aç' })
  await expect(toggle).toBeChecked()
  await toggle.uncheck()
  await dialog.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await sync('dead', 'running')
  await sync('dead', 'running')
  await page.reload()
  await page.getByRole('button', { name: 'sample.service alarm kuralı' }).click()
  await expect(toggle).not.toBeChecked()
  await page.keyboard.press('Escape')
  await page.goto(url + '#alarms?state=closed&agent=' + agent.id + '&category=service_down')
  await page.getByText('Servis durdu (failed)').click()
  await expect(dialog.getByRole('status')).toHaveText('İzleme durduruldu')
})
