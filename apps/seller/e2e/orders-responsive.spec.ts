import { expect, test } from '@playwright/test';

test('order management filters and previews remain responsive', async ({ page }, testInfo) => {
  await page.goto('/orders');
  await expect(page.getByRole('heading', { name: 'Quản lý đơn hàng' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Omnichannel order ledger' })).toBeVisible();
  await expect(page.getByLabel('Chi tiết ORD-DEMO-001')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Batch fulfill' })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.getByLabel('Tìm kiếm order ledger').fill('BOTL-AERO-750');
  await expect(page.getByText('1 fixture orders phù hợp')).toBeVisible();
  await expect(page.locator('code:visible', { hasText: 'BOTL-AERO-750' }).first()).toBeVisible();

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByRole('table')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Chi tiết' }).first()).toBeVisible();
  } else {
    await expect(page.getByRole('table')).toBeVisible();
  }
});
