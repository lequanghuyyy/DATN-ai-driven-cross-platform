import { expect, test } from '@playwright/test';

test('editorial report brief remains scoped and responsive', async ({ page }) => {
  await page.goto('/reports');
  await expect(page.getByRole('heading', { name: 'Reports & Intelligence' })).toBeVisible();
  await expect(page.getByLabel('Report provenance')).toContainText('Last 7 days · fixture snapshot');
  await expect(page.getByRole('button', { name: 'Export CSV' })).toBeDisabled();

  await page.getByRole('button', { name: 'Last 30 days' }).click();
  await expect(page.getByLabel('Supplied report metrics')).toContainText('11,420');

  await page.getByRole('tab', { name: 'Inventory' }).click();
  await page.getByLabel('Channel evidence').selectOption('shopee');
  await page.getByLabel('SKU category').selectOption('apparel');
  await expect(page.getByRole('tabpanel')).toContainText('Silk Crepe Tailored Shirt');
  await expect(page.getByRole('tabpanel')).toContainText('ATS supplied');

  await page.getByRole('tab', { name: 'Synchronization' }).click();
  await expect(page.getByLabel('Gateway report fixtures')).toContainText('Not deployed');
  await expect(page.getByRole('button', { name: 'Open Sync Center' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
