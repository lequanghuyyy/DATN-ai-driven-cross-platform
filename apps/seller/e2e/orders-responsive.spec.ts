import { expect, test } from '@playwright/test';

// The order ledger reads the core. This spec is about the ledger and its layout at both
// viewports; the lifecycle WRITE controls live on the order detail screen and are covered by
// the unit tests, which can assert the reason gate without cancelling a real order.
test('order ledger reads the core and stays responsive', async ({ page }, testInfo) => {
  await page.goto('/orders');
  await expect(page.getByRole('heading', { name: 'Quản lý đơn hàng' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('Dữ liệu thật');
  await expect(page.getByLabel('Chỉ số đơn hàng tính từ Go API')).toBeVisible();

  // Each row carries a reference the core assigned, not a prototype id. On mobile the ledger
  // renders as cards, so the row count is a desktop-only claim.
  if (testInfo.project.name !== 'mobile-390x844') {
    expect(await page.getByRole('row').count()).toBeGreaterThan(1);
  }
  // The preview affordance is a desktop-table affordance; mobile renders the same rows as
  // cards with a Chi tiết control, which the branch below already covers.
  if (testInfo.project.name !== 'mobile-390x844') {
    await expect(page.getByRole('button', { name: /^Preview / }).first()).toBeVisible();
  }

  // Batch actions have no endpoint behind them, so the control states that rather than
  // offering a button that would fail on every press.
  await expect(page.getByRole('button', { name: 'Batch fulfill' })).toBeDisabled();

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: /Chi tiết/ }).first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});