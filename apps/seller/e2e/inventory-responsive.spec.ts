import { expect, test } from '@playwright/test';

test('inventory management keeps its ledger usable across viewports', async ({ page }, testInfo) => {
  await page.goto('/inventory');

  await expect(page.getByRole('heading', { name: 'Quản lý tồn kho' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Inventory Allocation Engine' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Canonical inventory ledger' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Canonical SKU snapshot inspector' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  // Searching for a SKU that is genuinely in this database. The prototype's own SKU is not,
  // so the old assertion could only ever have been passing against the fixture.
  await page.getByLabel('Tìm kiếm ledger').fill('SHOE-001-BLK-42');
  await expect(page.locator('code:visible', { hasText: 'SHOE-001-BLK-42' }).first()).toBeVisible();

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Snapshot API' }).first()).toBeVisible();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
