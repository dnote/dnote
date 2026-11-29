/* Copyright 2026 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { defineConfig, devices } from '@playwright/test';

const port = 3002;

export default defineConfig({
  testDir: './tests',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: `http://localhost:${port}`,
    trace: 'retain-on-failure',
    // Milliseconds to wait between actions, so that a person can follow along.
    launchOptions: { slowMo: Number(process.env.SLOW_MO || 0) },
  },
  projects: [
    // Onboarding needs a server with no users, so it runs before the rest.
    {
      name: 'onboarding',
      testMatch: /onboarding\.spec\.ts/,
      use: { ...devices['Desktop Chrome'] },
    },
    {
      name: 'chromium',
      testIgnore: /onboarding\.spec\.ts/,
      dependencies: ['onboarding'],
      use: { ...devices['Desktop Chrome'] },
    },
  ],
  webServer: {
    command: '../../../scripts/e2e/web-server.sh',
    url: `http://localhost:${port}/health`,
    env: { PORT: String(port) },
    timeout: 180_000,
    reuseExistingServer: false,
  },
});
