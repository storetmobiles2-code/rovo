import { defineConfig } from '@playwright/test';

/**
 * The tests share one stack, one restaurant owner, one rider and one admin session, so they run
 * one at a time. There are no retries on purpose: a test that only passes the second time is a
 * bug in the product or in the test, and should be seen.
 */
export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.ts',
  workers: 1,
  fullyParallel: false,
  retries: 0,
  forbidOnly: Boolean(process.env.CI),
  // Screens poll every 10–20 s, and one flow crosses four apps.
  timeout: 240_000,
  expect: { timeout: 30_000 },
  reporter: process.env.CI
    ? [['github'], ['list'], ['html', { open: 'never' }]]
    : [['list'], ['html', { open: 'never' }]],
  use: {
    actionTimeout: 20_000,
    navigationTimeout: 30_000,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [{ name: 'chromium', use: { browserName: 'chromium' } }],
});
