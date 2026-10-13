import { expect, test } from '@playwright/test';

test('inventory detail preserves source boundaries and responsive layout', async ({ page }, testInfo) => {
  await page.goto('/inventory/SHOE-001-BLK-42');

  // The dossier header still comes from the fixture; the four canonical numbers do not. Both
  // facts are asserted, because a screen showing one without the other is the case worth
  // catching: a live balance above a fixture name would read as one product record.
  await expect(page.getByLabel('Stock snapshot')).toBeVisible();
  await expect(page.getByLabel('Trạng thái dữ liệu')).toContainText('canonical');
  await expect(page.getByRole('heading', { name: 'Inventory level & velocity history' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Inventory movement timeline' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Channel inventory' })).toBeVisible();
  await expect(page.getByText('PostgreSQL row locking', { exact: false })).toBeVisible();
  // The adjustment form is a real write, so it appears only when the canonical balance
  // actually loaded. Writing stock the screen is not displaying is what its absence prevents.
  const adjustment = page.getByLabel('Điều chỉnh tồn kho');
  if (await adjustment.count()) {
    // Submitting without a reason must refuse rather than write. An adjustment is the only
    // way to remove stock with nothing else explaining it, so the reason is the audit trail.
    await adjustment.getByRole('button', { name: 'Ghi điều chỉnh' }).click();
    await expect(adjustment.getByRole('alert')).toContainText('Cần nhập lý do');
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  // Scoped by name rather than by role alone: the hold ledger added a second table to this
  // screen, and a bare getByRole('table') is a strict-mode violation the moment a second one
  // appears — which is exactly the kind of breakage this spec exists to catch.
  const ledgerTable = page.getByRole('table', { name: 'Sổ giữ chỗ đọc từ Go API' });
  if (testInfo.project.name === 'mobile-390x844') {
    await expect(ledgerTable).toBeHidden();
    await expect(page.locator('article').filter({ hasText: 'Order #ORD-8921' }).first()).toBeVisible();
  } else {
    await expect(ledgerTable).toBeVisible();
  }
});
