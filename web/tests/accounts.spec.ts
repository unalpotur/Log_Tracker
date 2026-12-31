import { expect, test, type Page } from '@playwright/test'
import { randomBytes } from 'node:crypto'
import AxeBuilder from '@axe-core/playwright'

const base = 'http://127.0.0.1:17865/'
const endpoint = base + 'api/v1/'

async function login(page: Page, username: string, password: string) {
  await page.getByLabel('Kullanıcı adı', { exact: true }).fill(username)
  await page.getByLabel('Parola', { exact: true }).fill(password)
  await page.getByText('Giriş yap', { exact: true }).click()
  await expect(page.getByRole('button', { name: 'Hesabım' })).toBeVisible()
}

test('Müşteri grubuna göre izleyici ve operatör erişimi, parola değişimi ve oturum iptali', async ({
  page,
  browser,
}) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(base)
  await expect(page.getByLabel('Kullanıcı adı')).toHaveValue('admin')
  await login(page, 'admin', process.env.TEST_LOGSCOPE_PASSWORD!)
  for (const name of ['ankara-01', 'istanbul-01']) {
    const response = await page.request.post(endpoint + 'agents', { data: { name } })
    const { token } = await response.json()
    expect(
      (
        await page.request.post(endpoint + 'agent/sync', {
          headers: { Authorization: 'Bearer ' + token },
          data: {
            host: name,
            sources: [
              { kind: 'service', name: 'demo.service', key: 'demo.service', state: 'running' },
              { kind: 'docker', name: 'worker', key: 'abc', state: 'running' },
            ],
          },
        })
      ).ok(),
    ).toBeTruthy()
  }
  await page.getByRole('button', { name: 'Yenile', exact: true }).click()
  await expect(page.getByText('ankara-01', { exact: true })).toBeVisible()
  await page.getByRole('link', { name: 'Erişim yönetimi' }).click()
  const heading = page.locator('#user-heading')
  await expect(heading).toHaveCSS('overflow-wrap', 'normal')
  const dialog = page.getByRole('dialog')
  const add = page.getByRole('button', { name: 'Grup ekle' })
  await add.focus()
  await add.press('Enter')
  await expect(dialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(add).toBeFocused()
  await add.click()
  await dialog.getByLabel('Grup adı').fill('Ankara')
  await dialog.getByLabel('ankara-01').check()
  await dialog.getByText('Grup oluştur').click()
  await expect(page.getByText('1 grupsuz ajan')).toBeVisible()
  await page.getByRole('button', { name: 'Kullanıcı ekle' }).click()
  const username = 'takip.01'
  const pass = randomBytes(2).toString('hex')
  const changed = 'ş' + pass.slice(1)
  await dialog.getByLabel('Kullanıcı adı').fill(username)
  const newPassword = dialog.getByLabel('Yeni parola')
  await expect(newPassword).toHaveAttribute('minlength', '4')
  await newPassword.fill(pass.slice(1))
  expect(await newPassword.evaluate((el: HTMLInputElement) => el.validity.tooShort)).toBe(true)
  await newPassword.fill(pass)
  await dialog.getByRole('checkbox', { name: 'Ankara' }).check()
  await expect(dialog.getByRole('combobox')).toHaveValue('viewer')
  for (const width of [1360, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 795 })
    // Firefox can wrap the final letter inside the flex heading without overflowing the page.
    expect(
      await heading.evaluate(
        (el) => el.offsetHeight <= Math.ceil(parseFloat(getComputedStyle(el).lineHeight)),
      ),
    ).toBeTruthy()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
    await expect(dialog.getByText('Kullanıcı oluştur')).toBeInViewport()
  }
  const scan = async () =>
    expect(
      (
        await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
      ).violations.map((v) => v.id),
    ).toEqual([])
  await scan()
  await dialog.getByText('Kullanıcı oluştur').click()
  const editUser = page.getByRole('button', { name: username + ' kullanıcısını düzenle' })
  await expect(editUser).toBeVisible()
  await scan()

  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'tr-TR' })
  try {
    const member = await context.newPage()
    await member.goto(base + '#agents')
    await login(member, username, pass)
    await expect(member.locator('.agent-row.data-row')).toHaveCount(1)
    await expect(member.getByText('istanbul-01')).toHaveCount(0)
    await expect(member.getByText('Ajan kur')).toHaveCount(0)
    await expect(member.getByRole('link', { name: 'Bildirimler' })).toHaveCount(0)
    await member.getByText('ankara-01', { exact: true }).click()
    await expect(member.getByText('demo.service', { exact: true }).first()).toBeVisible()
    await expect(
      member.getByRole('button', { name: /Ajanı yönet|Takip et|alarm kuralı|Anahtarı yenile/ }),
    ).toHaveCount(0)
    await member.goto(base + '#access')
    await expect(member.getByRole('heading', { name: 'Erişim kısıtlı' })).toBeVisible()
    await expect(member.getByText('Kullanıcı ekle')).toHaveCount(0)
    await member.goto(base + '#logs')
    await expect(member.getByRole('heading', { name: 'Log arşivi' })).toBeVisible()
    await expect(member.getByText('Veri koruma')).toHaveCount(0)
    await member.getByRole('button', { name: 'Hesabım' }).click()
    await member.getByRole('button', { name: 'Parolamı değiştir' }).click()
    const password = member.getByRole('dialog')
    await password.getByLabel('Mevcut parola').fill(pass)
    await password.locator('[name=password]').fill(changed)
    await password.getByLabel('Yeni parolayı doğrulayın').fill(changed)
    await password.getByRole('button', { name: 'Parolayı değiştir' }).click()
    await expect(member.getByLabel('Kullanıcı adı')).toBeVisible()
    await login(member, username, changed)
    await member.goto(base + '#live')
    await expect(member.getByText('Bağlı', { exact: true })).toBeVisible()
    await Promise.all([
      page.waitForResponse((r) => r.url() === endpoint + 'access'),
      page.getByRole('button', { name: 'Yenile', exact: true }).click(),
    ])
    await editUser.click()
    await dialog.getByRole('combobox').selectOption('operator')
    await dialog.getByRole('button', { name: 'Kaydet', exact: true }).click()
    await expect(member.getByLabel('Kullanıcı adı')).toBeVisible()
    await login(member, username, changed)
    await member.goto(base + '#agents/1')
    const source = member.locator('.source-row.data-row').filter({ hasText: 'demo.service' })
    await source.getByRole('button', { name: 'Takip et' }).click()
    await expect(source.getByText('Takibi bırak')).toBeVisible()
    await expect(member.getByRole('button', { name: 'Ajanı yönet' })).toHaveCount(0)
    await editUser.click()
    await dialog.getByLabel('Hesap etkin').uncheck()
    await dialog.getByRole('button', { name: 'Kaydet', exact: true }).click()
    await expect(page.getByText('Devre dışı', { exact: true })).toBeVisible()
    await member.reload()
    await expect(member.getByLabel('Kullanıcı adı')).toBeVisible()
    expect(
      (
        await member.request.post(endpoint + 'login', { data: { username, password: changed } })
      ).status(),
    ).toBe(401)
    await page.getByRole('button', { name: username + ' kullanıcısını sil' }).click()
    await dialog.getByRole('button', { name: 'Sil', exact: true }).click()
    await expect(editUser).toHaveCount(0)
  } finally {
    await context.close()
  }
})

test('Paylaşılan demoda hesap yönetimi ve kişisel parola formu yok', async ({ page }) => {
  await page.goto('/#access')
  await expect(page.getByRole('heading', { name: 'Erişim kısıtlı' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Hesabım' })).toHaveCount(0)
  await expect(page.locator('input[type=password]')).toHaveCount(0)
})

test('İki adımlı doğrulama kurulumu telefonda taşmaz ve altı hane ister', async ({ page }) => {
  const server = 'http://127.0.0.1:17871/'
  const password = process.env.TEST_LOGSCOPE_PASSWORD!
  await page.setViewportSize({ width: 320, height: 650 })
  expect((await page.request.post(server + 'api/v1/login', { data: { password } })).ok()).toBeTruthy()
  await page.goto(server + '#agents')
  await page.getByRole('button', { name: 'Hesabım' }).click()
  await page.getByRole('button', { name: 'İki adımlı doğrulama' }).click()
  await page.getByLabel('Mevcut parola').fill(password)
  await page.getByRole('button', { name: 'Kurulumu başlat' }).click()
  const key = page.locator('.factor-setup code')
  await expect(key).toBeVisible()
  expect(
    await key.evaluate(
      (el) =>
        (el.textContent?.length ?? 0) >= 16 &&
        el.getBoundingClientRect().right <= 320 &&
        el.scrollWidth <= el.clientWidth,
    ),
  ).toBeTruthy()
  const code = page.getByLabel('Uygulama kodu')
  await code.fill('000')
  expect(await code.evaluate((el) => (el as HTMLInputElement).validity.patternMismatch)).toBeTruthy()
  await page.keyboard.press('Escape')
  await expect(key).toHaveCount(0)
  expect((await (await page.request.get(server + 'api/v1/session/mfa')).json()).enabled).toBeFalsy()
})
