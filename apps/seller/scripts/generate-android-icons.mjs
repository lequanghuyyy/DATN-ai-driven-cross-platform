import { readFileSync, mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';

const mark = readFileSync(new URL('../public/octoflow-mark-dark.svg', import.meta.url), 'utf8');
const source = `data:image/svg+xml;base64,${Buffer.from(mark).toString('base64')}`;
const resources = new URL('../android/app/src/main/res/', import.meta.url);
const densities = { mdpi: 1, hdpi: 1.5, xhdpi: 2, xxhdpi: 3, xxxhdpi: 4 };
const browser = await chromium.launch({ headless: true });

try {
  const page = await browser.newPage({ deviceScaleFactor: 1 });
  for (const [density, scale] of Object.entries(densities)) {
    const directory = new URL(`mipmap-${density}/`, resources);
    mkdirSync(directory, { recursive: true });
    for (const name of ['ic_launcher', 'ic_launcher_round', 'ic_launcher_foreground']) {
      const adaptive = name === 'ic_launcher_foreground';
      const size = Math.round((adaptive ? 108 : 48) * scale);
      const markSize = adaptive ? 84 / 108 * size : size;
      await page.setViewportSize({ width: size, height: size });
      await page.setContent(`<html><body style="margin:0;width:100vw;height:100vh;display:grid;place-items:center;background:${adaptive ? 'transparent' : '#212121'}"><img alt="Octoflow" src="${source}" style="width:${markSize}px;height:${markSize}px"></body></html>`);
      await page.locator('img').evaluate(image => image.decode());
      await page.screenshot({ path: fileURLToPath(new URL(`${name}.png`, directory)), omitBackground: adaptive });
    }
  }
  console.log('Generated Android launcher icons in five densities from the web Octoflow mark.');
} finally {
  await browser.close();
}
