import { test, expect } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

test('Ajan izinleri, GPU tanısı ve SSH üzerinden anahtar yenileme', async ({ page, baseURL }) => {
  const target = { ip: '192.0.2.8', port: 22 }
  const fingerprint = 'SHA256:' + 'F'.repeat(43)
  const name = 'gpu-lab'
  const calls: string[] = []
  let kubeNamespace = ''
  let docker = false,
    nvidia = false
  let job: { id: string; action: string; started: number; finished: number; stage: string } | undefined
  await page.route('https://access.test/**', async (route) => {
    const r = route.request()
    const path = new URL(r.url()).pathname
    if (path === '/api/v1/installs/host-key') {
      expect(r.postDataJSON()).toEqual(target)
      return route.fulfill({ json: { fingerprint, algorithm: 'ssh-ed25519' } })
    }
    if (path === '/api/v1/agents/1/maintenance') {
      if (r.method() === 'POST') {
        const { action } = r.postDataJSON()
        expect(r.postDataJSON()).toEqual({
          ...target,
          fingerprint,
          action,
          ...(action === 'kube_on' ? { namespace: 'vision' } : {}),
          username: 'operator',
          password: 'test-only',
          confirm: true,
          confirmName: ['rotate', 'docker_on', 'kube_on'].includes(action) ? name : '',
        })
        calls.push(action)
        if (action === 'kube_on') kubeNamespace = 'vision'
        if (action === 'kube_off') kubeNamespace = ''
        if (action.startsWith('docker')) docker = action === 'docker_on'
        if (action.startsWith('nvidia')) nvidia = action === 'nvidia_on'
        job = { id: action, action, stage: 'ready', started: Date.now(), finished: Date.now() }
        return route.fulfill({ status: 202, json: { id: action, stage: 'connecting' } })
      }
      return route.fulfill({
        json: {
          ...target,
          fingerprint,
          docker,
          kubeNamespace,
          kubeReported: !!kubeNamespace,
          nvidia,
          jobs: job ? [job] : [],
          arch: 'amd64',
          build: 'a'.repeat(64),
          bundle: 'a'.repeat(64),
          synced: Date.now(),
          removedAt: 0,
        },
      })
    }
    expect(r.method()).toBe('GET')
    const response = await page.request.get(baseURL + path)
    if (path !== '/api/v1/overview') return route.fulfill({ response })
    const data = await response.json()
    const agent = data.agents.find((a: { id: number }) => a.id === 1)
    Object.assign(agent, {
      name,
      dockerEnabled: docker,
      cluster: kubeNamespace ? { name: 'kube-1', namespaces: [kubeNamespace] } : null,
    })
    Object.assign(agent.metrics, {
      gpuStatus: 'unavailable',
      gpuReason: nvidia ? 'version_mismatch' : 'device_hidden',
      gpus: [],
    })
    return route.fulfill({ json: { ...data, demo: false, installURL: 'https://192.0.2.1' } })
  })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.setViewportSize({ width: 320, height: 760 })
  await page.goto('https://access.test/#agents/1')
  await expect(page.locator('.metric-devices')).toContainText('/dev/nvidiactl')
  const open = page.getByRole('button', { name: 'Ajanı yönet' })
  await open.press('Enter')
  const d = page.getByRole('dialog'),
    button = (name: string) => d.getByRole('button', { name, exact: true })
  await expect(button('GPU erişimini kapat')).toBeDisabled()
  await expect(button('Docker erişimini kapat')).toBeDisabled()
  await expect(d).toContainText('/dev/nvidiactl')
  const run = async (label: string, typed = false) => {
    await button(label).click()
    await page.getByLabel('SSH kullanıcı adı').fill('operator')
    await page.getByLabel('SSH parolası').fill('test-only')
    if (label === 'Kubernetes erişimini aç') {
      const ns = d.getByLabel('Kubernetes namespace')
      await ns.fill('../bad')
      await button('SSH kimliğini al').click()
      await expect(d.getByRole('alert')).toContainText('Tek bir namespace')
      await ns.fill('vision')
    }
    await button('SSH kimliğini al').click()
    if (label.startsWith('Kubernetes')) await expect(d).toContainText('Namespace · vision')
    await expect(d).toContainText(fingerprint)
    const submit = button(label === 'SSH ile anahtarı yenile' ? 'Anahtarı yenile' : label)
    if (typed) {
      const input = page.getByLabel('Onay için ajan adını yazın')
      await input.fill('wrong')
      await expect(submit).toBeDisabled()
      await input.fill(name)
    }
    if (label === 'Docker erişimini aç') await expect(d).toContainText('root düzeyinde')
    expect(await d.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBeTruthy()
    const previous = calls.length
    await submit.click()
    await expect.poll(() => calls.length).toBe(previous + 1)
    await expect(d.locator('.maintenance-status')).toContainText('Tamamlandı')
    await expect(d.getByLabel('SSH parolası')).toHaveCount(0)
  }
  await run('GPU erişimini aç')
  await expect(d).toContainText('NVML')
  await expect(button('GPU erişimini aç')).toBeDisabled()
  const axe = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(axe.violations.map((v) => v.id)).toEqual([])
  await run('GPU erişimini kapat')
  await run('Docker erişimini aç', true)
  await run('Docker erişimini kapat')
  await expect(button('Kubernetes erişimini kapat')).toBeDisabled()
  await run('Kubernetes erişimini aç', true)
  await expect(d.locator('.kube-access')).toContainText('vision')
  await expect(button('Kubernetes erişimini aç')).toBeDisabled()
  await expect(button('Ajanı kaldır')).toBeDisabled()
  for (const width of [1440, 320]) {
    await page.setViewportSize({ width, height: width === 320 ? 760 : 1080 })
    const access = await new AxeBuilder({ page })
      .include('dialog[open]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
      .analyze()
    expect(access.violations.map((v) => v.id)).toEqual([])
  }
  await run('Kubernetes erişimini kapat')
  await expect(button('Kubernetes erişimini kapat')).toBeDisabled()
  await run('SSH ile anahtarı yenile', true)
  expect(calls).toEqual([
    'nvidia_on',
    'nvidia_off',
    'docker_on',
    'docker_off',
    'kube_on',
    'kube_off',
    'rotate',
  ])
  await expect(d.locator('.maintenance-status')).toContainText('Anahtar yenileme')
  await page.keyboard.press('Escape')
  await expect(open).toBeFocused()
})
