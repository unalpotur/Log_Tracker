import { expect, test } from './routed'
import AxeBuilder from '@axe-core/playwright'

test('Demo bakım ekranı parola istemez ve Escape odağı geri verir', async ({ page }) => {
  await page.goto('/#agents/1')
  const open = page.getByRole('button', { name: 'Ajanı yönet' })
  await open.focus()
  await open.press('Enter')
  const d = page.getByRole('dialog')
  await expect(d.getByRole('button', { name: 'Ajanı güncelle' })).toBeDisabled()
  await expect(d.getByLabel('SSH parolası')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
})

test('SSH kimliği, kaldırma onayı ve arşivdeki ajanın işlem geçmişi', async ({ page, baseURL }) => {
  const target = { ip: '192.0.2.51', port: 2222 }
  const fingerprint = 'SHA256:' + 'A'.repeat(43)
  const build = 'a'.repeat(64)
  const name = 'lab-agent'
  let pinChanged = true,
    actions = 0,
    removedAt = 0
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('https://panel.test/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/v1/installs/host-key') {
      expect(request.postDataJSON()).toEqual(target)
      return route.fulfill({
        json: {
          algorithm: 'ssh-ed25519',
          fingerprint: pinChanged ? 'SHA256:' + 'B'.repeat(43) : fingerprint,
        },
      })
    }
    if (path === '/api/v1/agents/1/maintenance') {
      if (request.method() === 'POST') {
        actions++
        expect(request.postDataJSON()).toEqual({
          ...target,
          action: 'remove',
          confirm: true,
          confirmName: name,
          username: 'user',
          password: 'test-only',
          fingerprint,
        })
        removedAt = Date.now()
        return route.fulfill({ status: 202, json: { id: 'job', stage: 'connecting' } })
      }
      const job = {
        id: 'job',
        action: 'remove',
        started: removedAt - 10,
        finished: removedAt,
        stage: 'ready',
      }
      return route.fulfill({
        json: {
          ...target,
          arch: 'amd64',
          build,
          bundle: build,
          synced: Date.now(),
          fingerprint,
          removedAt,
          jobs: removedAt ? [job] : [],
        },
      })
    }
    const response = await page.request.get(baseURL + path)
    if (path !== '/api/v1/overview') return route.fulfill({ response })
    const data = await response.json()
    const agent = data.agents.find((a: { id: number }) => a.id === 1)
    Object.assign(agent, { name, online: !removedAt, removedAt })
    return route.fulfill({ json: { ...data, demo: false, installURL: 'https://192.0.2.1' } })
  })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('https://panel.test/#agents/1')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const d = page.getByRole('dialog')
  const layout = async () => {
    for (const width of [1440, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 760 })
      expect(await d.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBeTruthy()
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
      if (width === 375) {
        const axe = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
          .analyze()
        expect(axe.violations.map((v) => v.id)).toEqual([])
      }
    }
  }
  await button('Ajanı yönet').click()
  await expect(d).toContainText('Merkezle aynı sürüm')
  await expect(button('Yalnızca merkezden çıkar')).toHaveCount(0)
  await layout()
  await button('Ajanı kaldır').click()
  await expect(page.getByLabel('Makine IP adresi')).not.toBeEditable()
  await expect(page.getByLabel('SSH portu')).toHaveValue('2222')
  await expect(d.getByRole('checkbox')).toHaveCount(0)
  await page.getByLabel('SSH kullanıcı adı').fill('user')
  const password = page.getByLabel('SSH parolası')
  await password.fill('test-only')
  await button('SSH kimliğini al').click()
  await expect(d.getByRole('alert')).toContainText('Parola gönderilmedi')
  await expect(password).toHaveValue('')
  expect(actions).toBe(0)
  pinChanged = false
  await password.fill('test-only')
  await button('SSH kimliğini al').click()
  await expect(d).toContainText(fingerprint)
  await layout()
  const confirm = page.getByLabel('Onay için ajan adını yazın')
  await confirm.fill('other')
  await expect(button('Ajanı kaldır')).toBeDisabled()
  expect(actions).toBe(0)
  await confirm.fill(name)
  await button('Ajanı kaldır').click()
  await expect(d).toContainText('Tamamlandı')
  expect(actions).toBe(1)
  await expect(d.getByRole('button', { name: 'Ajanı onar' })).toHaveCount(0)
  await button('Kapat').click()
  await expect(page.getByText('Kaldırıldı', { exact: true })).toBeVisible()
  await expect(button('Anahtarı yenile')).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Logları gör' })).toHaveCount(1)
  await button('İşlem geçmişi').click()
  await expect(d).toContainText('Kaldırma')
  await button('Kapat').click()
  await page.getByRole('link', { name: 'Ajanlara dön' }).click()
  await expect(page.locator('.agent-row.data-row').filter({ hasText: name })).toHaveCount(0)
  await page.getByLabel('Bağlantı durumu').selectOption('removed')
  await expect(page.locator('.agent-row.data-row').filter({ hasText: name })).toHaveCount(1)
  expect(errors).toEqual([])
})

test('Çevrimdışı ajan yalnızca merkezden çıkarılırken SSH kullanılmaz', async ({ page, baseURL }) => {
  const name = 'offline-linux'
  let removedAt = 0
  const calls: string[] = []
  await page.route('https://panel.test/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (request.method() === 'POST') calls.push(path)
    if (path === '/api/v1/agents/1/maintenance') {
      if (request.method() === 'POST') {
        expect(request.postDataJSON()).toEqual({ action: 'retire', confirm: true, confirmName: name })
        removedAt = Date.now()
        return route.fulfill({ json: { id: 'retired', stage: 'ready' } })
      }
      return route.fulfill({
        json: {
          ip: '',
          port: 22,
          arch: '',
          build: '',
          bundle: '',
          synced: 0,
          removedAt,
          jobs: removedAt
            ? [
                {
                  id: 'retired',
                  action: 'retire',
                  stage: 'ready',
                  started: removedAt,
                  finished: removedAt,
                },
              ]
            : [],
        },
      })
    }
    const response = await page.request.get(baseURL + path)
    if (path !== '/api/v1/overview') return route.fulfill({ response })
    const data = await response.json()
    Object.assign(
      data.agents.find((a: { id: number }) => a.id === 1),
      { name, online: false, removedAt },
    )
    return route.fulfill({ json: { ...data, demo: false, installURL: '' } })
  })
  await page.goto('https://panel.test/#agents/1')
  await page.getByRole('button', { name: 'Ajanı yönet' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('button', { name: 'Ajanı onar' })).toBeDisabled()
  await dialog.getByRole('button', { name: 'Yalnızca merkezden çıkar' }).click()
  await expect(dialog).toContainText('yerinde kalır')
  await expect(dialog.getByLabel('SSH parolası')).toHaveCount(0)
  const submit = dialog.getByRole('button', { name: 'Merkezden çıkar', exact: true })
  await expect(submit).toBeDisabled()
  await dialog.getByLabel('Onay için ajan adını yazın').fill(name)
  await submit.click()
  await expect(dialog).toContainText('Tamamlandı')
  await expect(page.locator('.agent-title .status')).toHaveText('Kaldırıldı')
  expect(calls).toEqual(['/api/v1/agents/1/maintenance'])
})

test('Yavaş yanıtta bakım penceresi kendi isteğini kesmez ve sonucu gösterir', async ({ page }) => {
  await page.clock.install()
  const started = Date.now()
  let requests = 0
  let cancelled = 0
  let answer!: () => void
  const slow = new Promise<void>((resolve) => {
    answer = resolve
  })
  page.on('requestfailed', (request) => {
    if (request.url().endsWith('/maintenance')) cancelled++
  })
  await page.route('**/api/v1/agents/1/maintenance', async (route) => {
    const done = ++requests > 1
    if (done) await slow
    const job = {
      id: 'job',
      action: 'update',
      stage: done ? 'ready' : 'applying',
      started,
      finished: done ? started + 5000 : 0,
    }
    await route.fulfill({
      json: {
        ip: '',
        port: 22,
        arch: 'amd64',
        build: '',
        bundle: '',
        synced: 0,
        removedAt: 0,
        jobs: [job],
      },
    })
  })
  try {
    await page.goto('/#agents/1')
    // The dialog follows its job even while panel updates are paused.
    await page.getByLabel('Otomatik güncellemeyi duraklat').click()
    await page.getByRole('button', { name: 'Ajanı yönet' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('Makinede uygulanıyor')
    await page.clock.runFor(1300)
    await expect.poll(() => requests).toBe(2)
    await page.clock.runFor(4000)
    answer()
    await expect(dialog).toContainText('Tamamlandı')
    expect(cancelled).toBe(0)
  } finally {
    answer()
  }
})

for (const outcome of ['ready', 'pending', 'changed']) {
  test('Sıralı dağıtım, ilk ajan sonucu ' + outcome, async ({ page, baseURL }) => {
    const pin = 'SHA256:' + 'A'.repeat(43)
    const agents = [1, 2, 3].map((id) => ({
      id,
      name: 'box-' + id,
      ip: '192.0.2.' + id,
      port: 22,
      fingerprint: pin,
      arch: 'amd64',
      build: (id === 3 ? 'b' : 'a').repeat(64),
      bundle: 'b'.repeat(64),
    }))
    const posts: number[] = []
    let verified = false
    await page.route('https://panel.test/**', async (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/api/v1/agent-releases') return route.fulfill({ json: { agents } })
      if (path === '/api/v1/installs/host-key')
        return route.fulfill({ json: { fingerprint: outcome === 'changed' ? 'unexpected' : pin } })
      const match = path.match(/agents\/(\d+)\/maintenance$/)
      if (match) {
        const id = Number(match[1])
        if (request.method() === 'POST') {
          if (id === 2) expect(verified).toBe(true)
          expect(request.postDataJSON()).toMatchObject({
            expectedBuild: agents[0].build,
            expectedBundle: agents[0].bundle,
            action: 'update',
            fingerprint: pin,
            confirm: true,
          })
          posts.push(id)
          return route.fulfill({ status: 202, json: { id: 'job' + id } })
        }
        verified = outcome === 'ready'
        return route.fulfill({
          json: {
            ...agents[id - 1],
            build: agents[0].bundle,
            jobs: [{ id: 'job' + id, finished: Date.now(), stage: outcome }],
          },
        })
      }
      const response = await page.request.get(baseURL + path)
      if (path !== '/api/v1/overview') return route.fulfill({ response })
      const data = await response.json()
      return route.fulfill({
        json: {
          ...data,
          demo: false,
          installURL: 'https://panel.test',
          agents: agents.map((a) => ({ ...data.agents[0], ...a, online: true })),
        },
      })
    })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.setViewportSize({ width: 375, height: 820 })
    await page.goto('https://panel.test/#agents')
    const open = page.getByRole('button', { name: 'Ajan sürümleri' })
    await open.focus()
    await open.press('Enter')
    const d = page.getByRole('dialog')
    await expect(d.getByLabel(/box-3/)).toBeDisabled()
    for (const id of [1, 2]) await d.getByLabel(new RegExp('box-' + id)).check()
    await d.getByLabel('SSH kullanıcısı').fill('operator')
    await d.getByLabel('SSH parolası').fill('fixture')
    await d.getByLabel(/onaylıyorum/).check()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
    await d.getByText('Seçilenleri güncelle (2)').click()
    await expect(
      d.getByText(outcome === 'ready' ? /envanterleri doğrulandı/ : /Dağıtım durdu/),
    ).toBeVisible()
    expect(posts).toEqual(outcome === 'ready' ? [1, 2] : outcome === 'pending' ? [1] : [])
    await page.keyboard.press('Escape')
    await expect(open).toBeFocused()
  })
}
