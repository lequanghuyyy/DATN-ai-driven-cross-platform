// Renders the desktop and iOS icons plus the iOS launch image from the web Octoflow mark.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';

const mark = readFileSync(new URL('../public/octoflow-mark-dark.svg', import.meta.url)).toString('base64');
const assets = '../ios/App/App/Assets.xcassets';
// iOS masks its own corners and rejects transparency; desktop icons carry their own shape.
const targets = [
  { path: '../../desktop/build/icon.png', size: 1024, mark: 0.72, inset: 0.06, radius: 0.2, transparent: true },
  { path: `${assets}/AppIcon.appiconset/AppIcon-512@2x.png`, size: 1024, mark: 0.8, inset: 0, radius: 0 },
  ...['', '-1', '-2'].map(suffix => ({ path: `${assets}/Splash.imageset/splash-2732x2732${suffix}.png`, size: 2732, mark: 0.16, inset: 0, radius: 0 })),
];
// PLAYWRIGHT_CHANNEL=msedge or chrome reuses an installed browser.
const browser = await chromium.launch({ headless: true, channel: process.env.PLAYWRIGHT_CHANNEL || undefined });
try {
  const page = await browser.newPage({ deviceScaleFactor: 1 });
  for (const target of targets) {
    const px = ratio => `${Math.round(ratio * target.size)}px`;
    await page.setViewportSize({ width: target.size, height: target.size });
    await page.setContent(`<html><body style="margin:0;background:transparent"><div style="position:absolute;inset:${px(target.inset)};border-radius:${px(target.radius)};background:#212121;display:grid;place-items:center"><img alt="Octoflow" src="data:image/svg+xml;base64,${mark}" style="width:${px(target.mark)};height:${px(target.mark)}"></div></body></html>`);
    await page.locator('img').evaluate(image => image.decode());
    await page.screenshot({ path: fileURLToPath(new URL(target.path, import.meta.url)), omitBackground: Boolean(target.transparent) });
  }
  console.log(`Generated ${targets.length} desktop and iOS images.`);
} finally {
  await browser.close();
}
