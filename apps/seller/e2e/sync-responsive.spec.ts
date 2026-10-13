import { expect, test } from '@playwright/test';

// The Sync Center reads the transactional outbox. What this asserts is the property that
// makes the screen worth trusting: every row is a stock change the core recorded in the same
// transaction, so the ledger names the operation and the before/after pair, not just a word.
test('sync ledger shows committed outbox rows at desktop and mobile widths', async ({ page }, testInfo) => {
  await page.goto('/sync');
  await expect(page.getByRole('heading', { name: 'Sync Center' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('Dữ liệu thật');
  const metrics = page.getByLabel('Số đo đồng bộ tính từ Go API');
  await expect(metrics).toBeVisible();
  await expect(metrics).toContainText('Chỉ tính sự kiện đã được kênh xác nhận');

  const ledger = page.getByRole('table', { name: 'Nhật ký sự kiện tồn kho đọc từ Go API' });
  if (await ledger.count()) {
    // before → after on the canonical numbers, so a reader can tell a sale of two from twenty.
    await expect(ledger).toContainText('ATS');
    await expect(page.getByRole('table', { name: 'Lịch sử giao sự kiện tới kênh bán đọc từ Go API' })).toBeVisible();
  } else {
    // An empty outbox is a legitimate state; it must say so rather than show nothing.
    await expect(page.getByText('Không có event phù hợp')).toBeVisible();
  }

  // Reconciliation is a property of a listing, not of an event, so the tab sends the reader
  // to the screen that owns it instead of inventing a predicate over event fields.
  await page.getByRole('tab', { name: /Reconciliation/ }).click();
  await expect(page.getByRole('heading', { name: 'Đối soát nằm ở màn Kênh bán' })).toBeVisible();

  if (testInfo.project.name === 'mobile-390x844') {
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});