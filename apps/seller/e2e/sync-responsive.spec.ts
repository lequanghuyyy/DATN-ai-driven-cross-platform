import { expect, test } from '@playwright/test';

test('sync reconciliation tape stays inspectable at desktop and mobile widths', async ({ page }) => {
  await page.goto('/sync');
  await expect(page.getByRole('heading', { name: 'Sync Center' })).toBeVisible();
  await expect(page.getByLabel('Sync runtime boundary')).toContainText('NOT DEPLOYED');
  await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('typed fixture');
  await expect(page.getByRole('button', { name: 'Global resync' })).toBeDisabled();

  await page.getByLabel('Tìm sync event').fill('ACC-BELT-BLK-M');
  await expect(page.getByLabel('Kết quả sync fixture')).toContainText('1 fixture events phù hợp');
  await expect(page.getByLabel('Sync event fixture ledger')).toContainText('— → 12 · supplied');
  await page.getByRole('button', { name: /Inspect/ }).last().click();
  await expect(page.getByLabel('Sync event fixture ledger')).toContainText('Missing mapping is fixture evidence.');

  await page.getByRole('tab', { name: 'Errors · 3' }).click();
  await page.getByRole('button', { name: 'Reset filters' }).click();
  await expect(page.getByLabel('Kết quả sync fixture')).toContainText('3 fixture events phù hợp');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
