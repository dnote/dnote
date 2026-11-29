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

import { test, expect } from '@playwright/test';
import { signUp, logIn } from './helpers';

test('sign out another session', async ({ page, browser }) => {
  const email = await signUp(page);

  // Sign in from a second browser
  const other = await browser.newContext();
  const otherPage = await other.newPage();
  await otherPage.goto('/login');
  await logIn(otherPage, email);
  await expect(otherPage).toHaveURL('/');

  await page.goto('/settings');
  await page.getByRole('link', { name: 'Sessions' }).click();
  await expect(page).toHaveURL('/settings/sessions');

  const rows = page.locator('#T-session-list > li');
  await expect(rows).toHaveCount(2);
  await expect(rows.filter({ hasText: 'This device' })).toHaveCount(1);
  const signOut = rows.filter({ hasNotText: 'This device' }).getByRole('button', { name: /^Sign out/ });

  // Cancelling keeps the session
  let confirmed = false;
  page.once('dialog', async (dialog) => {
    confirmed = true;
    expect(dialog.message()).toMatch(/^Sign out .+\?$/);
    await dialog.dismiss();
  });
  await signOut.click();
  await expect(rows).toHaveCount(2);
  expect(confirmed).toBe(true);

  // Confirming signs it out
  page.once('dialog', (dialog) => dialog.accept());
  await signOut.click();
  await expect(page.getByRole('alert')).toHaveText('Session signed out.');
  await expect(rows).toHaveCount(1);

  // The other browser is signed out
  await otherPage.reload();
  await expect(otherPage).toHaveURL(/\/login/);
  await other.close();
});

test('sign out this device', async ({ page }) => {
  await signUp(page);
  await page.goto('/settings/sessions');

  page.once('dialog', async (dialog) => {
    expect(dialog.message()).toContain('Sign out this device?');
    await dialog.accept();
  });
  await page.locator('#T-session-list > li').getByRole('button', { name: /^Sign out/ }).click();
  await expect(page).toHaveURL(/\/login/);

  await page.goto('/settings/sessions');
  await expect(page).toHaveURL(/\/login/);
});
