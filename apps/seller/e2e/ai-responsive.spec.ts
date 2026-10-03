import { expect, test } from '@playwright/test';

test('AI workbench keeps recommendation provenance responsive', async ({ page }, testInfo) => {
  await page.goto('/ai');
  await expect(page.getByRole('heading', { name: 'AI & Automation' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Mathematical rule guardrail' })).toBeVisible();
  await expect(page.getByLabel('AI recommendation fixtures')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Policy & governance' })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.getByLabel('Tìm recommendation').fill('GATEWAY-SG-01');
  await expect(page.getByText('1 recommendations phù hợp')).toBeVisible();
  await page.getByRole('button', { name: 'Review detail' }).click();
  await expect(page).toHaveURL(/\/ai\/40000000-0000-4000-8000-000000000002$/);
  await expect(page.getByText('Score không được calibrated', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Apply recommendation' })).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  if (testInfo.project.name === 'mobile-390x844') {
    await expect(page.getByText('GATEWAY-SG-01', { exact: false }).first()).toBeVisible();
  }
});
