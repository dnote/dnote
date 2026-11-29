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
import { signUp, logIn, logOut } from './helpers';

test('sign up, log out, and log in', async ({ page }) => {
  const email = await signUp(page);

  // The account menu shows who is logged in
  await page.locator('#T-account-menu').click();
  await expect(page.locator('.account-dropdown-email')).toHaveText(email);
  await page.keyboard.press('Escape');

  await logOut(page);

  // A page that needs login sends you to log in, then back
  await page.goto('/settings/tokens');
  await expect(page).toHaveURL(/\/login\?referrer=/);
  await logIn(page, email);
  await expect(page).toHaveURL('/settings/tokens');
});
