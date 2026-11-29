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

import { test, expect, Page } from '@playwright/test';
import { signUp } from './helpers';

const tokenRows = (page: Page) => page.locator('#T-token-list > li');

// createToken creates a token on the tokens page and returns its value.
async function createToken(page: Page, name: string, scopes: string[]): Promise<string> {
  await page.getByLabel('Name').fill(name);
  for (const box of await page.locator('input[name="scopes"]').all()) {
    await box.setChecked(scopes.includes((await box.getAttribute('value')) || ''));
  }
  await page.getByRole('button', { name: 'Create token' }).click();

  const value = page.locator('#T-new-token-value');
  await expect(value).toHaveText(/^dnote_/);

  return (await value.textContent()) || '';
}

// expectFullWidth checks that inner is about as wide as outer, minus padding.
async function expectFullWidth(page: Page, inner: string, outer: string) {
  const o = (await page.locator(outer).boundingBox())!;
  for (const el of await page.locator(inner).all()) {
    expect(o.width - (await el.boundingBox())!.width).toBeLessThan(60);
  }
}

test('create a token', async ({ page, request }) => {
  await signUp(page);

  // Home links to the tokens page from a card above the notes
  const card = page.locator('#T-home-api-tokens');
  await expect(card).toContainText('No tokens yet.');
  expect((await card.boundingBox())!.y).toBeLessThan((await page.locator('#T-home-empty').boundingBox())!.y);
  await card.getByRole('link', { name: 'Manage tokens' }).click();
  await expect(page).toHaveURL('/settings/tokens');

  const value = await createToken(page, 'laptop', ['read:book', 'add:note']);
  await expect(tokenRows(page)).toHaveCount(1);
  await expect(tokenRows(page).locator('.token-badge')).toHaveText(['add:note', 'read:book']);
  await expect(tokenRows(page).locator('.token-expiry')).toContainText('Expires in');
  await expectFullWidth(page, '#T-new-token .code-block', '#T-new-token');
  await expectFullWidth(page, '.token-scope-help', '#T-create-token-form');

  // Refreshing neither shows the token again nor creates another one
  await page.reload();
  await expect(page.locator('#T-new-token')).toHaveCount(0);
  await expect(page.getByText(value)).toHaveCount(0);
  await expect(tokenRows(page)).toHaveCount(1);

  // The token can use only the scopes that were checked
  const headers = { Authorization: `Bearer ${value}` };
  expect((await request.get('/api/v3/books', { headers })).status()).toBe(200);
  expect((await request.get('/api/v3/notes', { headers })).status()).toBe(403);

  await page.goto('/');
  await expect(card).toContainText('1 token.');
});

test('revoke a token', async ({ page, request }) => {
  await signUp(page);
  await page.goto('/settings/tokens');
  await page.getByLabel('Expiration').selectOption({ label: 'No expiration' });
  const value = await createToken(page, 'old laptop', ['read:book']);
  await expect(tokenRows(page).locator('.token-expiry')).toHaveText('No expiration');
  const headers = { Authorization: `Bearer ${value}` };
  const revoke = tokenRows(page).getByRole('button', { name: 'Revoke old laptop' });

  // Cancelling keeps the token
  page.once('dialog', async (dialog) => {
    expect(dialog.message()).toContain('Revoke old laptop?');
    await dialog.dismiss();
  });
  await revoke.click();
  await expect(tokenRows(page)).toHaveCount(1);

  // Confirming revokes it
  page.once('dialog', (dialog) => dialog.accept());
  await revoke.click();
  await expect(page.getByRole('alert')).toHaveText('Token revoked.');
  await expect(page.locator('#T-token-empty')).toBeVisible();
  expect((await request.get('/api/v3/books', { headers })).status()).toBe(401);

  // The message is shown only once
  await page.reload();
  await expect(page.getByRole('alert')).toHaveCount(0);
});
