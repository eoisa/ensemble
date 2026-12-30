import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: 'tests',
  workers: 1,
  reporter: 'list',
  timeout: 30000,
  use: { baseURL: 'http://127.0.0.1:7312', trace: 'retain-on-failure' },
  webServer: {
    command: '../scripts/test-browser',
    url: 'http://127.0.0.1:7312/healthz',
    timeout: 30000,
    reuseExistingServer: false,
  },
})
