import { test, expect } from '@playwright/test';
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/**', () => {
    throw new Error('Fixture must not call operational API');
  });
});
test('count 50→47, separate keyboard confirmation, provider BLOCKED and no double command', async ({
  page,
}, info) => {
  await page.goto('/e2e/fixtures/wizard.html');
  await page.getByRole('checkbox',{name:'Chọn SKU CORE-M'}).check();
  await page.getByLabel('Số đếm CORE-M').fill('50');
  await page.getByRole('button', { name: 'Xem trước kiểm kê và quota' }).click();
  await expect(page.getByRole('region', { name: 'Kế hoạch trước sau' })).toContainText(
    'Tồn trước 0 → sau 47',
  );
  await page.screenshot({ path: info.outputPath('wizard-count.png'), fullPage: true });
  await page.getByRole('checkbox', { name: /Tôi đã xem phạm vi/ }).check();
  await page.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(dialog.getByRole('button', { name: 'Xác nhận tác động đã xem' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('button', { name: 'Đóng hộp thoại' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(page.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' })).toBeFocused();
  await page.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' }).click();
  await page.screenshot({ path: info.outputPath('wizard-confirm.png') });
  await dialog.getByRole('button', { name: 'Xác nhận tác động đã xem' }).dblclick();
  await expect(page.getByRole('heading', { name: 'BLOCKED' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Theo dõi chuyển giao' })).toContainText(
    'CHECKOUT_CONTROL_UNAVAILABLE',
  );
  expect(
    await page.evaluate(
      () => ((window as any).wizardCalls as string[]).filter((c) => c === 'confirm').length,
    ),
  ).toBe(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
test('stale plan cannot send confirm', async ({ page }) => {
  await page.goto('/e2e/fixtures/wizard.html?testState=stale');
  await page.getByRole('checkbox',{name:'Chọn SKU CORE-M'}).check();
  await page.getByLabel('Số đếm CORE-M').fill('50');
  await page.getByRole('button', { name: 'Xem trước kiểm kê và quota' }).click();
  await page.getByRole('checkbox', { name: /Tôi đã xem phạm vi/ }).check();
  await page.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' }).click();
  await page.getByRole('button', { name: 'Xác nhận tác động đã xem' }).click();
  await expect(page.getByRole('alert')).toContainText('cũ');
  expect(
    await page.evaluate(() => ((window as any).wizardCalls as string[]).includes('confirm')),
  ).toBe(false);
});
test('partial reload reads checkpoint then explicit resume only', async ({ page }, info) => {
  await page.goto('/e2e/fixtures/wizard.html?testState=partial&handoffExecution=20000000-0000-4000-8000-000000000071');
  await expect(page.getByRole('heading', { name: 'PARTIAL' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { name: 'PARTIAL' })).toBeVisible();
  await page.getByRole('button', { name: 'Tiếp tục execution hiện hành' }).click();
  await expect
    .poll(() =>
      page.evaluate(
        () => ((window as any).wizardCalls as string[]).filter((c) => c === 'resume').length,
      ),
    )
    .toBe(1);
  await page.screenshot({ path: info.outputPath('wizard-partial.png'), fullPage: true });
});
test('read-only, empty and network gap stay honest', async ({ page }, info) => {
  await page.goto('/e2e/fixtures/wizard.html?testState=readonly');
  await expect(page.getByLabel('Số đếm CORE-M')).toBeDisabled();
  await page.goto('/e2e/fixtures/wizard.html?testState=empty');
  await expect(page.getByRole('button', { name: 'Xem trước kiểm kê và quota' })).toBeDisabled();
  await page.goto('/e2e/fixtures/wizard.html?testState=network');
  await expect(page.getByRole('alert')).toContainText('Mất mạng');
  await page.screenshot({ path: info.outputPath('wizard-network.png'), fullPage: true });
});

test('wizard OctoFlow contrast tokens remain readable', async ({ page }, info) => {
  await page.goto('/e2e/fixtures/wizard.html');
  const ratios = await page.evaluate(() => {
    const css = getComputedStyle(document.documentElement);
    const lum = (key: string) => {
      const hex = css.getPropertyValue(key).trim().replace('#', '');
      const x = [0, 2, 4]
        .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
        .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
      return x[0]! * 0.2126 + x[1]! * 0.7152 + x[2]! * 0.0722;
    };
    return [
      ['--color-on-surface', '--color-surface'],
      ['--color-graphite', '--color-surface'],
      ['--brown', '--color-surface'],
    ].map(([a, b]) => {
      const x = lum(a!),
        y = lum(b!);
      return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    });
  });
  for (const r of ratios) expect(r).toBeGreaterThanOrEqual(4.5);
  await info.attach('contrast', { body: JSON.stringify(ratios), contentType: 'application/json' });
});

test('24-UI-R2 wrong execution response is rejected on reload',async({page})=>{
 await page.goto('/e2e/fixtures/wizard.html?testState=partial&handoffExecution=20000000-0000-4000-8000-000000000999');
 await expect(page.getByRole('alert')).toContainText('sai phạm vi');
 await expect(page.getByRole('heading',{name:'ACTIVE'})).toHaveCount(0);
 await expect(page.getByRole('button',{name:'Tiếp tục execution hiện hành'})).toHaveCount(0);
 expect(await page.evaluate(()=>((window as any).wizardCalls as string[]).includes('resume'))).toBe(false);
});
