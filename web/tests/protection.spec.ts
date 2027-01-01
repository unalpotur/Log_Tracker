import { test, expect, type Page } from './routed'
import AxeBuilder from '@axe-core/playwright'

async function checkAccessibility(page: Page) {
  const result = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(result.violations.map((v) => [v.id, v.nodes.slice(0, 3).map((n) => n.target)])).toEqual([])
}

test('Veri koruma önizlemeleri, telefon düzeni ve erişilebilirlik', async ({ page }) => {
  await page.goto('/#logs')
  await page.getByRole('link', { name: 'Veri koruma' }).click()
  await expect(page.getByRole('heading', { name: 'Veri koruma' })).toBeVisible()
  await page.getByLabel('E-posta adresleri').check()
  await page.getByLabel('Ek alan adları').fill('person_id')
  await page.getByLabel('Örnek log').fill('ERROR password=sample user=ada@example.org person_id=123')
  await page.getByText('Maskelemeyi dene').click()
  await expect(page.locator('.protect-output pre')).toHaveText(
    'ERROR password=*** user=*** person_id=***',
  )
  await page.getByRole('button', { name: 'Önizle', exact: true }).click()
  await expect(page.getByText('Temizlik önizlemesi')).toBeVisible()
  await expect(page.getByText('Şimdi temizle')).toHaveCount(0)
  await expect(page.getByText('Maskelemeyi kaydet')).toHaveCount(0)
  await expect(page.getByText('Otomatik temizliği aç', { exact: true })).toHaveCount(0)
  for (const [width, height] of [
    [1440, 900],
    [990, 760],
    [768, 900],
    [812, 375],
    [375, 812],
    [320, 740],
  ]) {
    await page.setViewportSize({ width, height })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
    if (width === 1440 || width === 375) await checkAccessibility(page)
  }
  await page.getByLabel('Ek alan adları').fill('bad*')
  await expect(page.locator('.protect-output')).toHaveCount(0)
  await page.getByText('Maskelemeyi dene').click()
  await expect(page.getByRole('alert')).toContainText('Alan adları')
  await page.getByLabel('Saklama süresi (gün)').fill('1')
  await expect(page.getByText('Temizlik önizlemesi')).toHaveCount(0)
  await page.setViewportSize({ width: 375, height: 812 })
  await page.addStyleTag({ content: 'html{font-size:32px !important}' })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
  await page.getByLabel('Log arşivine dön').click()
  await expect(page.getByRole('heading', { name: 'Log arşivi' })).toBeVisible()
})

test('Kalıcı maskeleme ve otomatik temizlik için ayrı onay', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('http://127.0.0.1:17864/#protection')
  await page.getByLabel('Parola', { exact: true }).fill(process.env.TEST_LOGSCOPE_PASSWORD!)
  await page.getByText('Giriş yap').click()
  await expect(page.getByLabel('Parolalar ve erişim anahtarları')).toBeChecked()
  await page.getByLabel('E-posta adresleri').check()
  await page.getByLabel('Ek alan adları').fill('owner_id, sessionId')
  await page.getByRole('button', { name: 'Maskelemeyi kaydet' }).click()
  await expect(page.getByText(/Maskeleme ayarları kaydedildi/)).toBeVisible()
  await page.reload()
  await expect(page.getByLabel('Ek alan adları')).toHaveValue('owner_id, sessionId')
  await expect(page.getByLabel('E-posta adresleri')).toBeChecked()
  const days = page.getByLabel('Saklama süresi (gün)')
  await days.fill('0')
  await page.getByRole('button', { name: 'Önizle', exact: true }).click()
  await expect(page.getByText('Temizlik önizlemesi')).toHaveCount(0)
  await days.fill('14')
  await days.press('Enter')
  await expect(page.getByText('Bu süre için silinecek log yok.')).toBeVisible()
  const open = page.getByRole('button', { name: 'Otomatik temizliği aç', exact: true })
  await open.focus()
  await open.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('14 günden eski')
  expect(await dialog.evaluate((el) => getComputedStyle(el).animationName)).toBe('none')
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
  await page.setViewportSize({ width: 360, height: 770 })
  await open.click()
  const accept = dialog.getByRole('button', { name: 'Otomatik temizliği onayla' })
  await expect(accept).toBeDisabled()
  await dialog.getByRole('checkbox').check()
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
  await checkAccessibility(page)
  await accept.click()
  await expect(page.getByText('Otomatik temizlik açık. Saklama süresi 14 gün.')).toBeVisible()
  await page.reload()
  await expect(days).toHaveValue('14')
  await page.getByRole('button', { name: 'Otomatik temizliği kapat' }).click()
  await expect(page.getByText('Otomatik temizlik kapatıldı.')).toBeVisible()
  await page.reload()
  await expect(page.getByText(/Loglar süresiz saklanıyor/)).toBeVisible()
  await page.setViewportSize({ width: 320, height: 760 })
  await page.getByLabel('Çözülen alarmlar').fill('30')
  await page.getByLabel('Biten teslimler').fill('10')
  await page.getByRole('button', { name: 'Süreleri gözden geçir' }).click()
  await expect(dialog).toContainText('Süresiz')
  await expect(dialog).toContainText('30 gün')
  await dialog.getByRole('button', { name: 'Süreleri onayla' }).click()
  await expect(page.getByText('Geçmiş saklama süreleri kaydedildi.')).toBeVisible()
  await page.reload()
  await expect(page.getByLabel('Çözülen alarmlar')).toHaveValue('30')
  await expect(page.getByLabel('Biten teslimler')).toHaveValue('10')
  await expect(page.getByLabel('Denetim olayları')).toHaveValue('0')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
})

test('Çıkarılan ajan için tam ad yazılmadan kalıcı silme etkinleşmez', async ({ page }) => {
  const server = 'http://127.0.0.1:17864/'
  const archived = { name: 'test-node [#64]', id: 64, removed: 123456 }
  let executed = false
  await page.request.post(server + 'api/v1/login', {
    data: { password: process.env.TEST_LOGSCOPE_PASSWORD! },
  })
  await page.route(server + 'api/v1/protection', async (route) => {
    const response = await route.fetch()
    await route.fulfill({ json: { ...(await response.json()), retired: executed ? [] : [archived] } })
  })
  await page.route(server + 'api/v1/protection/purge', async (route) => {
    expect(route.request().postDataJSON()).toEqual({
      id: 64,
      confirmName: archived.name,
      confirm: true,
      removed: archived.removed,
    })
    executed = true
    await route.fulfill({ json: { deleted: true } })
  })
  await page.setViewportSize({ width: 320, height: 740 })
  await page.goto(server + '#protection')
  await page.getByRole('button', { name: /arşivini sil/ }).click()
  const remove = page.getByRole('button', { name: 'Kalıcı olarak sil' })
  await page.getByLabel('Tam arşiv adı').fill('test-node')
  await expect(remove).toBeDisabled()
  await page.keyboard.press('Escape')
  expect(executed).toBeFalsy()
  await page.getByRole('button', { name: /arşivini sil/ }).click()
  await page.getByLabel('Tam arşiv adı').fill(archived.name)
  await remove.click()
  await expect(page.getByText('Ajan arşivi kalıcı olarak silindi.')).toBeVisible()
  await expect(page.getByRole('button', { name: /arşivini sil/ })).toHaveCount(0)
})

test('Merkez diski ve yedek hatası ayrı görünür, kopya boyutu ve yaşı okunur', async ({ page }) => {
  await page.route('**/api/v1/overview*', async (route) => {
    const response = await route.fetch()
    await route.fulfill({
      response,
      json: { ...(await response.json()), center: { diskLow: true, backup: 'failed' } },
    })
  })
  await page.route('**/api/v1/protection', async (route) => {
    const response = await route.fetch()
    await route.fulfill({
      response,
      json: {
        ...(await response.json()),
        backups: {
          state: 'failed',
          attempt: Date.now(),
          copies: [{ at: Date.now() - 7200000, size: 1048576, name: 'copy.db' }],
        },
      },
    })
  })
  await page.setViewportSize({ width: 320, height: 780 })
  await page.goto('/#overview')
  await expect(page.getByText(/Merkez diskinde/)).toBeVisible()
  await page.getByRole('link', { name: 'Yedekleri incele' }).click()
  await expect(page.getByText(/Son yedek 2 sa önce/)).toContainText('MiB')
  await expect(page.getByText(/Yedekleme başarısız/)).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
})

test('Büyük arşiv silinirken yeni silme başlatılamaz ve durum yeniden yüklenir', async ({ page }) => {
  const server = 'http://127.0.0.1:17864/'
  const archived = { name: 'test-node [#89]', id: 89, removed: 123456 }
  await page.request.post(server + 'api/v1/login', {
    data: { password: process.env.TEST_LOGSCOPE_PASSWORD! },
  })
  let requested = 0
  let retrying = false
  await page.route(server + 'api/v1/protection', async (route) => {
    const result = await route.fetch()
    await route.fulfill({
      json: {
        ...(await result.json()),
        retired: [{ ...archived, purging: requested > 0, deleted: 500, retrying }],
      },
    })
  })
  await page.route(server + 'api/v1/protection/purge', async (route) => {
    requested++
    await route.fulfill({ status: 202, json: { queued: true } })
  })
  await page.setViewportSize({ width: 320, height: 740 })
  await page.goto(server + '#protection')
  const button = page.getByRole('button', { name: /arşivini sil/ })
  await button.press('Enter')
  await page.getByLabel('Tam arşiv adı').fill(archived.name)
  await page.getByRole('button', { name: 'Kalıcı olarak sil' }).press('Enter')
  await expect(page.getByText('Arşiv siliniyor')).toBeVisible()
  await expect(page.getByText('500 log silindi')).toBeVisible()
  await expect(button).toHaveCount(0)
  retrying = true
  await page.reload()
  await expect(page.getByText('Silme bekliyor. Merkez yeniden deneyecek.')).toBeVisible()
  await expect(button).toHaveCount(0)
  expect(requested).toBe(1)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
  await checkAccessibility(page)
})
