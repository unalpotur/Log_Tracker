import { defineConfig } from '@playwright/test'
import { randomBytes } from 'node:crypto'
const baseURL = 'http://127.0.0.1:17861'
process.env.TEST_LOGSCOPE_PASSWORD ??= randomBytes(24).toString('base64url')
export default defineConfig({
  testDir: 'tests',
  use: { baseURL, channel: process.env.PLAYWRIGHT_CHANNEL || 'chrome', locale: 'tr-TR' },
  workers: 1,
  reporter: 'list',
  webServer: [
    { command: '../bin/logscope-server -demo -addr 127.0.0.1:17861', url: baseURL + '/healthz' },
    // Isolate first-install, outage, archive policy and account / audit scenarios from each other.
    ...[17862, 17863, 17864, 17865, 17866].map((port) => ({
      command: '../bin/logscope-server -db :memory: -addr 127.0.0.1:' + port,
      env: { LOGSCOPE_PASSWORD: process.env.TEST_LOGSCOPE_PASSWORD! },
      url: 'http://127.0.0.1:' + port + '/healthz',
    })),
  ],
})
