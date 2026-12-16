import { expect, test, type Page } from '@playwright/test';

const calls = (page: Page) =>
  page.evaluate(
    () =>
      (
        window as unknown as {
          catalogTestCalls: { kind: string; ids: string[] }[];
        }
      ).catalogTestCalls,
  );
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/**', (route) => {
    throw new Error(`Unexpected API request: ${route.request().method()}`);
  });
});
async function open(page: Page, state = '') {
  await page.goto(`/e2e/fixtures/catalog-import.html?state=${state}`);
  await expect(
    page.getByRole('heading', {
      name: 'Từ kế hoạch đã duyệt đến danh mục Core',
    }),
  ).toBeVisible();
}
async function preview(page: Page) {
  await page.getByRole('checkbox', { name: /Áo navy/ }).check();
  await page.getByRole('button', { name: 'Xem trước nhập danh mục (1)' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
}
test('catalogue plan, exact confirmation, receipt and next batch remain usable', async ({ page }, info) => {
  await open(page);
  expect(await calls(page)).toEqual([]);
  const previewButton = page.getByRole('button', {
    name: /Xem trước nhập danh mục/,
  });
  await expect(previewButton).toBeDisabled();
  await page.screenshot({
    path: info.outputPath('catalogue-start.png'),
    fullPage: true,
  });
  await preview(page);
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('INTERNAL-NAVY-M');
  await expect(dialog).toContainText('9007199254740993000');
  await expect(dialog).toContainText('4 liên kết ngoài');
  await expect(dialog).toContainText('Tồn ban đầu của biến thể mới: 0');
  const confirm = dialog.getByRole('button', { name: 'Nhập danh mục đã xem' });
  await expect(confirm).toBeDisabled();
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(dialog.getByRole('checkbox')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(previewButton).toBeFocused();
  await previewButton.click();
  await expect(dialog).toBeVisible();
  await dialog.getByRole('checkbox').check();
  await page.screenshot({
    path: info.outputPath('catalogue-preview.png'),
    fullPage: true,
  });
  await confirm.dblclick();
  await expect(page.getByRole('region', { name: 'Kết quả nhập danh mục' })).toBeVisible();
  expect((await calls(page)).filter((row) => row.kind === 'commit')).toEqual([
    { kind: 'commit', ids: ['catalog-decision-1'], key: expect.any(String) },
  ]);
  await expect(page.getByRole('checkbox', { name: /Áo navy/ })).toBeDisabled();
  await page.screenshot({
    path: info.outputPath('catalogue-receipt.png'),
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Tải lại phiên để tiếp tục' }).click();
  await expect(page.getByRole('checkbox', { name: /Áo đen/ })).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
test('permission and session changes dismiss confirmation with zero commands', async ({ page }, info) => {
  for (const control of ['Thu hồi quyền test', 'Đổi phiên test']) {
    await open(page);
    await preview(page);
    await page.getByRole('dialog').getByRole('checkbox').check();
    // Test-only control simulates an authoritative refresh while a modal is open.
    await page.getByRole('button', { name: control }).dispatchEvent('click');
    await expect(page.getByRole('dialog')).not.toBeVisible();
    expect((await calls(page)).filter((row) => row.kind === 'commit')).toHaveLength(0);
  }
  await page.screenshot({
    path: info.outputPath('catalogue-invalidated.png'),
    fullPage: true,
  });
});
test('expires a visible preview before any commit', async ({ page }) => {
  await page.clock.install();
  await open(page);
  await preview(page);
  await page.getByRole('dialog').getByRole('checkbox').check();
  await page.clock.fastForward(121000);
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await expect(page.getByRole('alert')).toContainText('không còn hiệu lực');
  expect((await calls(page)).filter((row) => row.kind === 'commit')).toHaveLength(0);
});
for (const state of ['blocked', 'loading', 'error', 'unavailable', 'empty']) {
  test(`${state} is readable and never commits`, async ({ page }, info) => {
    await open(page, state);
    if (!['empty', 'unavailable'].includes(state)) {
      await page.getByRole('checkbox', { name: /Áo navy/ }).check();
      await page.getByRole('button', { name: /Xem trước nhập danh mục/ }).click();
    }
    if (state === 'blocked') {
      await expect(page.getByRole('dialog')).toContainText('MAPPING_SCHEMA_LIMIT');
      await expect(page.getByRole('button', { name: 'Nhập danh mục đã xem' })).toBeDisabled();
    }
    if (state === 'error') await expect(page.getByRole('alert')).toContainText('chưa sẵn sàng');
    if (state === 'loading') await expect(page.getByRole('status')).toContainText('Đang chuẩn bị');
    if (state === 'unavailable')
      await expect(page.getByRole('status')).toContainText('Nhập danh mục chưa sẵn sàng');
    if (state === 'empty') await expect(page.getByText(/Chưa có quyết định staging/)).toBeVisible();
    await page.screenshot({
      path: info.outputPath(`catalogue-${state}.png`),
      fullPage: true,
    });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    expect((await calls(page)).filter((row) => row.kind === 'commit')).toHaveLength(0);
  });
}
