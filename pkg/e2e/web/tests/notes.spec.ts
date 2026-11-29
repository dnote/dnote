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

const noteItems = (page: Page) => page.locator('.note-list .note-item');
const bookLink = (page: Page, name: string) => page.locator('#T-books-card').getByRole('link', { name: new RegExp(`^${name} `) });

async function createBook(page: Page, name: string): Promise<string> {
  const res = await page.request.post('/api/v3/books', { data: { name } });
  expect(res.ok()).toBe(true);
  return (await res.json()).book.uuid;
}

async function createNote(page: Page, bookUUID: string, content: string) {
  const res = await page.request.post('/api/v3/notes', { data: { book_uuid: bookUUID, content } });
  expect(res.ok()).toBe(true);
}

test.describe('browse', () => {
  test.use({ timezoneId: 'Asia/Seoul', locale: 'en-US' });

  test('open a note and filter by book', async ({ page }) => {
    await signUp(page);
    const golang = await createBook(page, 'golang');
    const js = await createBook(page, 'js');
    await createNote(page, golang, '# Errors\n\nUse `errors.Is` to compare **wrapped** errors.');
    await createNote(page, js, 'Use prettier to format code.');

    await page.goto('/');
    await expect(noteItems(page)).toHaveCount(2);

    // Opening a note shows it in full, rendered as markdown
    await noteItems(page).filter({ hasText: 'Errors' }).click();
    const body = page.locator('#T-note-body');
    await expect(body.getByRole('heading', { name: 'Errors' })).toBeVisible();
    await expect(body.locator('code')).toHaveText('errors.Is');
    await expect(body.locator('strong')).toHaveText('wrapped');

    // The time is in the browser's time zone, with how long ago on hover
    const time = page.locator('#T-note time');
    const expected = new Intl.DateTimeFormat('en-US', {
      timeZone: 'Asia/Seoul', year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit',
    }).format(new Date((await time.getAttribute('datetime'))!));
    await expect(time).toHaveText(expected);
    await expect(time).toHaveAttribute('title', /ago|Just now/);

    await page.getByRole('link', { name: 'Back' }).click();
    await expect(page).toHaveURL('/');
    await expect(noteItems(page)).toHaveCount(2);

    // A book lists only its notes, and the note view keeps the book
    await bookLink(page, 'js').click();
    await expect(page.locator('#T-book-heading')).toHaveText('js');
    await expect(noteItems(page)).toHaveCount(1);
    await noteItems(page).click();
    await expect(page.locator('#T-book-heading')).toHaveText('js');
    await page.getByRole('link', { name: 'Back' }).click();
    await expect(noteItems(page)).toHaveCount(1);

    await page.getByRole('link', { name: 'Show all notes' }).click();
    await expect(page).toHaveURL('/');
    await expect(page.locator('#T-book-heading')).toHaveCount(0);
    await expect(noteItems(page)).toHaveCount(2);
  });
});

test('search notes', async ({ page }) => {
  await signUp(page);
  const golang = await createBook(page, 'golang');
  const js = await createBook(page, 'js');
  await createNote(page, golang, 'format code with gofmt');
  await createNote(page, js, 'format code with prettier');
  await createNote(page, js, 'closures capture variables');

  await page.goto('/');
  const search = page.getByRole('searchbox', { name: 'Search notes' });
  await search.fill('format');
  await search.press('Enter');

  await expect(page.getByRole('heading', { name: '2 results' })).toBeVisible();
  await expect(noteItems(page)).toHaveCount(2);
  await expect(noteItems(page).locator('mark').first()).toHaveText('format');

  // Searching in a book only finds its notes
  await bookLink(page, 'js').click();
  await page.getByRole('searchbox', { name: 'Search in this book' }).fill('format');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.getByRole('heading', { name: '1 result' })).toBeVisible();
  await expect(noteItems(page)).toHaveText([/prettier/]);

  // Clearing the search keeps the book
  await page.getByRole('link', { name: 'Clear search' }).click();
  await expect(page.getByRole('heading', { name: 'Recent notes' })).toBeVisible();
  await expect(page.locator('#T-book-heading')).toHaveText('js');
  await expect(page.getByRole('searchbox', { name: 'Search in this book' })).toHaveValue('');
  await expect(noteItems(page)).toHaveCount(2);
});
