import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

async function checkLayout(page: Page) {
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 820 })
    const fits = await page.evaluate(() =>
      [document.documentElement, ...document.querySelectorAll('dialog,.rail')].every(
        (el) => el.scrollWidth <= el.clientWidth,
      ),
    )
    expect.soft(fits, 'width ' + width).toBeTruthy()
    if (width === 390) {
      const scan = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze()
      expect
        .soft(scan.violations.map((v) => [v.id, v.nodes.slice(0, 2).map((n) => n.target)]))
        .toEqual([])
    }
  }
}
test('Kaynak ayarları saklanır ve demo gerçek kanal açmaz', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/#agents/1')
  const rule = page.getByRole('button', { name: /alarm kuralı/ }).first()
  await rule.click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Hata eşiği').fill('10')
  await form.getByLabel('Süre (dk)', { exact: true }).fill('5')
  await form.getByLabel('Hatırlatma (dk)').fill('30')
  await form.getByLabel('Otomatik kapanma (dk)').fill('20')
  await form.getByRole('checkbox', { name: /Bu kaynağın dış/ }).check()
  await checkLayout(page)
  await form.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(form).toHaveCount(0)
  await page.reload()
  await rule.focus()
  await rule.press('Enter')
  await expect(form.getByLabel('Hata eşiği')).toHaveValue('10')
  await expect(form.getByLabel('Hatırlatma (dk)')).toHaveValue('30')
  await expect(form.getByLabel('Otomatik kapanma (dk)')).toHaveValue('20')
  await expect(form.getByRole('checkbox', { name: /Bu kaynağın dış/ })).toBeChecked()
  await page.keyboard.press('Escape')
  await expect(rule).toBeFocused()
  await page.getByRole('navigation').getByRole('link', { name: 'Bildirimler' }).click()
  await expect(page.getByText('Demo modunda', { exact: false })).toBeVisible()
  await expect(page.getByLabel('Telegram ayarları')).toBeDisabled()
})
test('Kanal ayarı, gizli alanlar, test sonucu ve silme', async ({ page }) => {
  test.setTimeout(60000)
  await page.goto('http://127.0.0.1:17862/#notifications')
  await page.getByLabel('Parola').fill(process.env.TEST_LOGSCOPE_PASSWORD!)
  await page.getByText('Giriş yap').click()
  const open = (name: string) => page.getByRole('button', { name: name + ' ayarları' })
  const dlg = page.getByRole('dialog')
  await expect(open('Webhook')).toBeEnabled()
  await checkLayout(page)
  for (const name of ['Telegram', 'E-posta']) {
    await open(name).focus()
    await open(name).press('Enter')
    await expect(dlg).toBeVisible()
    await checkLayout(page)
    await page.keyboard.press('Escape')
    await expect(open(name)).toBeFocused()
  }
  await open('Webhook').click()
  await dlg.getByLabel('Webhook adresi').fill('https://127.0.0.1:17861/never-called-private-value')
  await expect(dlg.getByRole('checkbox')).not.toBeChecked()
  await dlg.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(dlg).toHaveCount(0)
  await page.reload()
  const send = page.getByRole('button', { name: 'Test gönder · Webhook' })
  await expect(send).toBeVisible()
  await open('Webhook').click()
  await expect(dlg.getByLabel('Webhook adresi')).toHaveValue('')
  await expect(dlg).not.toContainText('never-called-private-value')
  await dlg.getByRole('checkbox').check()
  await dlg.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(page.getByText('1 / 3 etkin')).toBeVisible()
  // The isolated test API must refuse loopback before making any connection.
  await send.click()
  await expect(page.getByText('Başarısız', { exact: true })).toBeVisible({ timeout: 10000 })
  await expect(page.locator('.delivery-log')).not.toContainText('never-called-private-value')
  await checkLayout(page)
  await open('Webhook').click()
  await dlg.getByText('Kanalı kaldır').click()
  await dlg.getByText('Kaldırmayı onayla').click()
  await expect(send).toHaveCount(0)
})

test('Adlandırılmış webhook kural olmadan göndermez ve anahtarını göstermez', async ({ page }) => {
  const root = 'http://127.0.0.1:17862/'
  await page.request.post(root + 'api/v1/login', {
    data: { password: process.env.TEST_LOGSCOPE_PASSWORD },
  })
  await page.goto(root + '#notifications')
  await page.getByLabel('Yeni hedef türü').selectOption('webhook')
  await page.getByRole('button', { name: 'Hedef ekle' }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Hedef adı').fill('Ankara')
  await form.getByLabel('Webhook adresi').fill('https://example.org/sample')
  await form.getByLabel(/İmza anahtarı/).fill('local-test-only-'.repeat(3))
  await form.getByLabel('Otomatik bildirimleri aç').check()
  await checkLayout(page)
  await form.getByRole('button', { name: 'Kaydet' }).click()
  const row = page.locator('.channel-row').filter({ hasText: 'Ankara' })
  await expect(row).toContainText('0 kural')
  await checkLayout(page)
  await row.getByRole('button', { name: /yönlendirme/ }).click()
  await expect(form.getByText(/Ankara yönlendirmesi/)).toBeVisible()
  await page.keyboard.press('Escape')
  await row.getByRole('button', { name: /Düzenle/ }).click()
  await expect(form.getByLabel(/İmza anahtarı/)).toHaveValue('')
  await expect(form.getByLabel(/İmzalamayı kapat/)).toBeVisible()
  await form.getByRole('button', { name: 'Kanalı kaldır' }).click()
  await form.getByRole('button', { name: 'Kaldırmayı onayla' }).click()
  await expect(row).toHaveCount(0)
})
