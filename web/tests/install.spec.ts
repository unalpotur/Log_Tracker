import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

// A test-only HTTPS origin serves the compiled UI with a deterministic inventory.
// The install endpoints below never open a network connection to a target.
test('SSH kurulumu, makine kimliği ve ilk envanter', async ({ page, baseURL }) => {
  const fingerprint = 'SHA256:' + 'K'.repeat(43)
  const target = { ip: '192.0.2.9', port: 22222 }
  let confirmed = false
  let installs = 0
  await page.route('https://panel.test/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/v1/installs/host-key') {
      expect(request.postDataJSON()).toEqual(target)
      await route.fulfill({ json: { algorithm: 'ssh-ed25519', fingerprint } })
    } else if (path === '/api/v1/installs') {
      expect(confirmed).toBeTruthy()
      installs++
      expect(request.postDataJSON()).toEqual({
        ...target,
        username: 'operator',
        ...(installs === 1
          ? { password: 'test-only' }
          : { privateKey: 'fixture-key', passphrase: 'fixture-phrase', sudoPassword: '' }),
        docker: true,
        nvidia: true,
        fingerprint,
      })
      await route.fulfill({ status: 202, json: { id: 'mock', stage: 'connecting' } })
    } else if (path === '/api/v1/installs/mock') {
      await route.fulfill({
        json:
          installs === 1
            ? { id: 'mock', stage: 'failed', error: 'SSH girişini doğrulayamadık.' }
            : { id: 'mock', stage: 'ready', agentId: 1, services: 3 },
      })
    } else {
      const response = await page.request.get(baseURL + path)
      if (path === '/api/v1/overview') {
        await route.fulfill({
          json: { ...(await response.json()), demo: false, installURL: 'https://192.0.2.1:8443' },
        })
      } else await route.fulfill({ response })
    }
  })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('https://panel.test/#install')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  const password = page.getByLabel('SSH parolası')
  await page.getByLabel('Makine IP adresi').fill(target.ip)
  await expect(page.getByLabel('SSH portu')).toHaveValue('22')
  await page.getByLabel('SSH portu').fill(String(target.port))
  await page.getByLabel('SSH kullanıcı adı').fill('operator')
  await password.fill('test-only')
  await page.getByLabel('Parolayı göster').click()
  await expect(password).toHaveAttribute('type', 'text')
  await page.getByLabel('Parolayı gizle').click()
  await expect(password).toHaveAttribute('type', 'password')
  const docker = page.getByRole('checkbox', { name: /Docker/ })
  const gpu = page.getByRole('checkbox', { name: /NVIDIA/ })
  await expect(docker).not.toBeChecked()
  await expect(gpu).not.toBeChecked()
  await docker.check()
  await gpu.check()
  await expect(dialog).toContainText('root düzeyinde')
  const checkLayout = async () => {
    for (const width of [1440, 375, 320]) {
      await page.setViewportSize({ width, height: 760 })
      expect(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBeTruthy()
      if (width === 375) {
        const axe = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
          .analyze()
        expect(axe.violations.map((v) => v.id)).toEqual([])
      }
    }
  }
  await checkLayout()
  await page.getByText('SSH kimliğini al').click()
  await expect(dialog).toContainText(fingerprint)
  await expect(dialog.locator('.install-proof')).toBeFocused()
  await checkLayout()
  await page.getByRole('button', { name: 'Geri', exact: true }).click()
  await expect(password).toHaveValue('test-only')
  await password.press('Enter')
  await expect(dialog).toContainText(fingerprint)
  expect(installs).toBe(0)
  confirmed = true
  await page.getByText('Doğrula ve kur').click()
  await expect(page.getByRole('alert')).toContainText('doğrulayamadık')
  await expect(password).toHaveValue('')
  await page.getByLabel('SSH giriş yöntemi').selectOption('key')
  await page
    .getByLabel('SSH özel anahtar dosyası')
    .setInputFiles({ name: 'test_key', mimeType: 'text/plain', buffer: Buffer.from('fixture-key') })
  await page.getByLabel('Anahtar parolası').fill('fixture-phrase')
  await checkLayout()
  await page.getByText('SSH kimliğini al').click()
  await page.getByText('Doğrula ve kur').click()
  await expect(page).toHaveURL(/#agents\/1$/)
  await expect(page.getByRole('button', { name: /Servisler/ })).toBeVisible()
  await expect(page.locator('.source-row.data-row').first()).toBeVisible()
  await page.unrouteAll({ behavior: 'wait' })
  expect(installs).toBe(2)
})

test('Demo SSH parola alanı sunmaz', async ({ page }) => {
  await page.goto('/#install')
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(page.locator('input[type=password]')).toHaveCount(0)
})

test('Geciken envanter geldiğinde doğru ajan açılır', async ({ page, baseURL }) => {
  let arrived = false
  await page.route('https://panel.test/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/installs/host-key') {
      await route.fulfill({
        json: { algorithm: 'ssh-ed25519', fingerprint: 'SHA256:' + 'K'.repeat(43) },
      })
    } else if (path === '/api/v1/installs') {
      await route.fulfill({ status: 202, json: { id: 'late', stage: 'connecting' } })
    } else if (path === '/api/v1/installs/late') {
      await route.fulfill({
        json: { id: 'late', stage: 'pending', agentId: 1, error: 'Envanter bekleniyor.' },
      })
    } else {
      const response = await page.request.get(baseURL + path)
      if (path !== '/api/v1/overview') return route.fulfill({ response })
      const data = await response.json()
      const target = data.agents.find((agent: { id: number }) => agent.id === 1)
      target.online = true
      target.services = arrived ? 2 : 0
      await route.fulfill({ json: { ...data, demo: false, installURL: 'https://192.0.2.1:8443' } })
    }
  })
  await page.goto('https://panel.test/#install')
  await page.getByLabel('Makine IP adresi').fill('192.0.2.12')
  await page.getByLabel('SSH kullanıcı adı').fill('pilot')
  await page.getByLabel('SSH parolası').fill('test-only')
  await page.getByText('SSH kimliğini al').click()
  await page.getByText('Doğrula ve kur').click()
  await expect(page.getByRole('heading', { name: 'Envanter bekleniyor' })).toBeVisible()
  await expect(page).toHaveURL(/#install$/)
  arrived = true
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(page).toHaveURL(/#agents\/1$/)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('.source-row.data-row').first()).toBeVisible()
  await page.unrouteAll({ behavior: 'wait' })
})
