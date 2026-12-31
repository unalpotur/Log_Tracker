import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { randomBytes } from 'node:crypto'

const base = 'http://127.0.0.1:17866/'
const endpoint = base + 'api/v1/'

test('Yönetici işlem geçmişini süzer, ayrıntıya klavyeyle erişir ve eski kayıtlara gider', async ({
  page,
  browser,
}) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(base)
  await page.getByLabel('Parola', { exact: true }).fill(process.env.TEST_LOGSCOPE_PASSWORD!)
  await page.getByText('Giriş yap', { exact: true }).click()
  await page.getByRole('link', { name: 'Erişim yönetimi' }).click()

  const create = async (name: string) => page.request.post(endpoint + 'agents', { data: { name } })
  const name = 'denetim-' + 'a'.repeat(88)
  expect((await create(name)).ok()).toBeTruthy()
  expect((await create(name)).status()).toBe(409)
  const password = randomBytes(16).toString('hex')
  const user = {
    username: 'denetim.test',
    password,
    enabled: true,
    role: 'viewer',
    groupIds: [],
    version: 1,
  }
  expect((await page.request.post(endpoint + 'access/users', { data: user })).ok()).toBeTruthy()

  const viewer = await browser.newContext()
  try {
    const other = await viewer.newPage()
    expect(
      (
        await viewer.request.post(endpoint + 'login', { data: { username: user.username, password } })
      ).ok(),
    ).toBeTruthy()
    await other.goto(base + '#audit')
    await expect(other.getByRole('heading', { name: 'Erişim kısıtlı' })).toBeVisible()
    await expect(other.locator('.audit')).toHaveCount(0)
    expect((await viewer.request.get(endpoint + 'audit')).status()).toBe(403)
  } finally {
    await viewer.close()
  }

  const link = page.getByRole('link', { name: 'Denetim günlüğü' })
  await link.focus()
  await page.keyboard.press('Enter')
  const rows = page.locator('.audit-row.data-row')
  await expect(rows).toHaveCount(6)
  await expect(rows.first()).toContainText('Yetkisiz erişim')
  await expect(rows.first()).toContainText('Reddedildi')
  await expect(page.locator('main')).not.toContainText(password)
  const scan = async () => {
    const result = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
      .analyze()
    expect(result.violations.map((v) => v.id)).toEqual([])
  }
  await scan()
  const longRow = rows.filter({ hasText: name })
  const dialog = page.getByRole('dialog')
  for (const width of [1440, 1024, 820, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 800 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
    await longRow.focus()
    await page.keyboard.press('Enter')
    await expect(dialog).toContainText(name)
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
    await page.keyboard.press('Escape')
    await expect(longRow).toBeFocused()
  }
  await scan()
  const input = page.getByRole('searchbox')
  await input.fill('denetim.test')
  await expect(rows).toHaveCount(3)
  await page.getByLabel('İşlem türü').selectOption('access')
  await expect(rows).toHaveCount(2)
  await page.getByLabel('Sonuç', { exact: true }).selectOption('rejected')
  await expect(rows).toHaveCount(1)
  await rows.first().click()
  await expect(dialog).toContainText('İzleyici')
  await expect(dialog).toContainText('HTTP 403')
  await scan()
  await page.keyboard.press('Escape')
  await input.fill('eşleşmeyen')
  await expect(page.getByText('Bu filtrelerle eşleşen işlem yok.')).toBeVisible()
  await page.getByRole('button', { name: 'Sıfırla' }).click()
  await expect(rows).toHaveCount(6)
  await page.getByRole('button', { name: 'Tarih aralığı' }).click()
  await page.getByLabel('Başlangıç').fill('2024-01-01')
  await page.getByLabel('Bitiş').fill('2023-12-31')
  await expect(page.getByRole('alert')).toContainText('Başlangıç tarihi')
  await page.getByLabel('Bitiş').fill('2024-01-02')
  await expect(page.getByText('Bu filtrelerle eşleşen işlem yok.')).toBeVisible()
  await page.getByRole('button', { name: 'Sıfırla' }).click()
  await expect(rows).toHaveCount(6)

  for (let i = 0; i < 97; i++) expect((await create('node-' + i)).ok()).toBeTruthy()
  await page.getByRole('button', { name: 'Yenile', exact: true }).click()
  await expect(rows).toHaveCount(100)
  await page.getByRole('button', { name: 'Sonraki' }).click()
  await expect(rows).toHaveCount(3)
  await expect(rows.last()).toContainText('Oturum açma')
  await expect(page.getByText('Sayfa 2')).toBeVisible()
  await page.getByRole('button', { name: 'Önceki' }).click()
  await expect(rows.first()).toContainText('node-96')
  await page.getByRole('link', { name: 'Erişim yönetimine dön' }).click()
  await expect(page.getByRole('heading', { name: 'Erişim yönetimi' })).toBeVisible()
})

test('Demo denetim günlüğünü açmaz', async ({ page }) => {
  await page.goto('/#audit')
  await expect(page.getByRole('heading', { name: 'Erişim kısıtlı' })).toBeVisible()
  await expect(page.locator('.audit')).toHaveCount(0)
})
