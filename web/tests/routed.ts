import { test as base } from '@playwright/test'
export { expect, type Page } from '@playwright/test'

// A panel refresh may still be reading page.request when a dialog completes.
// Finish the in-flight route handlers before Playwright releases the context.
// Handler assertions and response errors must still fail the test.
export const test = base.extend({
  page: async ({ page }, use) => {
    try {
      await use(page)
    } finally {
      await page.unrouteAll({ behavior: 'wait' })
    }
  },
})
