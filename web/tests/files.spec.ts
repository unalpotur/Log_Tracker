import { test, expect } from './routed'
test('Dosya takibi, kalıcı okuma konumu ve yeniden takip', async ({ page }) => {
  const base = 'http://127.0.0.1:17871/'
  const api = base + 'api/v1/'
  const r = page.request
  expect(
    (await r.post(api + 'login', { data: { password: process.env.TEST_LOGSCOPE_PASSWORD } })).ok(),
  ).toBeTruthy()
  const a = await (await r.post(api + 'agents', { data: { name: 'files-' + Date.now() } })).json()
  const headers = { Authorization: 'Bearer ' + a.token }
  const sync = async () =>
    (
      await r.post(api + 'agent/sync', {
        headers,
        data: {
          host: 'files',
          sources: [
            {
              kind: 'file',
              key: '/var/log/app.log',
              name: 'app.log',
              detail: '/var/log/app.log',
              state: 'running',
            },
          ],
        },
      })
    ).json()
  await sync()
  await page.goto(base + '#agents/' + a.id)
  await page.getByRole('button', { name: 'Dosyalar 1' }).click()
  await expect(page.getByText('Dosya · /var/log/app.log')).toBeVisible()
  await page
    .getByRole('button', { name: /Takip et/i })
    .first()
    .click()
  await expect.poll(async () => (await sync()).length).toBe(1)
  const [w] = await sync()
  const batch = {
    sourceId: w.id,
    since: w.since,
    from: w.from,
    to: w.from + 50,
    filePosition: '{"Offset":44}',
    events: [{ message: 'Failed to connect to 192.168.1.5', uid: 'file:1', at: w.from + 1 }],
  }
  expect((await r.post(api + 'agent/batch', { headers, data: batch })).ok()).toBeTruthy()
  expect((await sync())[0].filePosition).toBe(batch.filePosition)
  expect((await r.post(api + 'agent/batch', { headers, data: batch })).status()).toBe(409)
  const alarms = await (await r.get(api + 'alarms?agent=' + a.id)).json()
  expect(JSON.stringify(alarms)).toContain('Failed to connect')
  for (const tracked of [false, true])
    expect((await r.patch(api + 'sources/' + w.id, { data: { tracked } })).ok()).toBeTruthy()
  expect((await sync())[0].filePosition).toBeUndefined()
})
