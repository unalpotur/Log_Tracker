import { test, expect } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Yönetici oturumu, boş kurulum, anahtar ve çıkış', async ({ page }) => {
  await page.goto('http://127.0.0.1:17862/')
  const password = page.getByLabel('Parola')
  await password.fill('yanlış')
  await page.getByText('Giriş yap').click()
  await expect(page.getByRole('alert')).toContainText('hatalı')
  await password.fill(process.env.TEST_LOGSCOPE_PASSWORD!)
  await password.press('Enter')
  await expect(page.getByText('İlk Linux makinenizi bağlayın')).toBeVisible()
  await page.getByText('Ajan kur').click()
  await page.getByLabel('Ajan adı').fill('ankara-01')
  await page.getByRole('dialog').getByText('Anahtar oluştur').click()
  await expect(page.locator('.secret')).toHaveText(/^[A-Za-z0-9_-]{43}$/)
  await page.getByText('Tamam', { exact: true }).click()
  await expect(page.getByText('Bekliyor')).toBeVisible()
  await page.getByLabel('Çıkış yap').click()
  await expect(password).toBeVisible()
})

test('Kaynak seçimi, kural, klavye ve arama', async ({ page }) => {
  await page.goto('/#agents')
  await page.getByRole('searchbox').fill('10.20.0.11')
  await expect(page.locator('.agent-row.data-row')).toHaveCount(1)
  await page.getByText('api-prod-01', { exact: true }).click()
  await page.getByRole('button', { name: /Docker/ }).click()
  const row = page.locator('.source-row.data-row').filter({ hasText: 'cache' })
  await row.getByText('Takip et', { exact: true }).click()
  await expect(row.getByText('Takibi bırak')).toBeVisible()
  await row.getByRole('button', { name: 'cache alarm kuralı' }).click()
  await page.getByLabel('Mesajda geçen ifade').fill('sample timeout')
  await page.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(row.getByTitle('sample timeout')).toBeVisible()
  await row.getByText('Takibi bırak').click()
  await expect(row.getByText('Takip et')).toBeVisible()
  await page.reload()
  const rule = row.getByTitle('sample timeout')
  await rule.focus()
  await rule.press('Enter')
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(page.getByLabel('Mesajda geçen ifade')).toHaveValue('sample timeout')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(rule).toBeFocused()
})

test('Arşiv, sayfalama, alarmdan loga geçiş ve çözüm', async ({ page }) => {
  await page.goto('/#logs')
  await page.getByText('Sonraki').click()
  await expect(page.getByText('Sayfa 2')).toBeVisible()
  await page.getByText('Önceki').click()
  await page.getByLabel('Log seviyesi').selectOption('critical')
  await expect(page.locator('.history-row.data-row')).toHaveCount(6)
  await page.getByRole('link', { name: 'Alarmlar' }).click()
  await page.getByText('Database connection limit exceeded').first().click()
  await page.getByText('İlgili loglar').click()
  await expect(page.getByLabel('Kaynak', { exact: true })).toHaveValue('206')
  await expect(page.locator('.history-row.data-row').first()).toContainText('db-prod-01')
  await page.goBack()
  await page.getByText('Database connection limit exceeded').first().click()
  await page.getByText('Çözüldü olarak işaretle').click()
  await expect(page.getByText('Database connection limit exceeded')).toHaveCount(0)
  await page.getByLabel('Alarm durumu').selectOption('closed')
  await expect(page.getByText('Database connection limit exceeded')).toBeVisible()
})

test('Duyarlı düzen, azaltılmış hareket ve erişilebilirlik', async ({ page }) => {
  test.setTimeout(90000)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  for (const [width, height] of [
    [1440, 900],
    [1024, 768],
    [768, 1024],
    [375, 812],
    [812, 375],
    [390, 844],
    [320, 740],
  ]) {
    await page.setViewportSize({ width, height })
    for (const [path, selector] of [
      ['overview', '.plot'],
      ['agents/1', '.source-row.data-row'],
      ['logs', '.history-row.data-row'],
      ['alarms', '.history-row.data-row'],
    ]) {
      await page.goto('/#' + path)
      await page.waitForSelector(selector)
      const dimensions = await page.evaluate(() => [document.documentElement.scrollWidth, innerWidth])
      expect.soft(dimensions[0], path + ' at ' + width).toBeLessThanOrEqual(dimensions[1])
      if (width === 375 || width === 1440) {
        const results = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
          .analyze()
        expect
          .soft(
            results.violations.map((v) => [v.id, v.nodes.slice(0, 2).map((n) => n.target)]),
            path + ' at ' + width,
          )
          .toEqual([])
      }
    }
  }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto('/#overview')
  await page.getByText('Ajan kur').click()
  expect(await page.getByRole('dialog').evaluate((d) => getComputedStyle(d).animationName)).toEqual(
    'none',
  )
  await page.keyboard.press('Escape')
  await page.keyboard.press('Tab')
  expect(await page.evaluate(() => document.activeElement?.matches(':focus-visible'))).toBeTruthy()
})

test('Telefonda büyütülmüş metin', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto('/#overview')
  await page.addStyleTag({ content: 'html{font-size:32px !important}' })
  for (const [hash, selector] of [
    ['overview', '.plot'],
    ['agents/1', '.source-row.data-row'],
    ['logs', '.history-row.data-row'],
    ['alarms', '.history-row.data-row'],
  ]) {
    await page.goto('/#' + hash)
    await page.waitForSelector(selector)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  }
})
