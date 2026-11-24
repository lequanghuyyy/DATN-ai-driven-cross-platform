// Records a guided video tour of the AI assistant screens of the Seller App.
//
// It drives the REAL app in Chrome (Playwright), moves a visible cursor, outlines the column or row being explained
// and shows a caption in plain Vietnamese. The numbers in the captions are read from the screen, not typed in, so the
// narration cannot drift from what the viewer sees.
//
//   TOUR_EMAIL=admin@demo.test TOUR_PASSWORD=... node scripts/make-ai-tour.mjs
//
// Needs the API, the Python services and `npm run dev` running (docs/ai/RUN_LOCAL.md) and an administrator account.
// For the failing-channel part of the tour, run `dbtool seed-ai-demo --variants 8 --degrade shop-c` just before.
// The script changes the model choices while it records and puts them back to the defaults when it ends.
import { mkdirSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { chromium } from 'playwright-core';

const BASE = process.env.TOUR_BASE ?? 'http://127.0.0.1:5173';
const API = process.env.TOUR_API ?? 'http://127.0.0.1:8080';
const EMAIL = process.env.TOUR_EMAIL;
const PASSWORD = process.env.TOUR_PASSWORD;
const OUT = path.resolve(process.env.TOUR_OUT ?? '../../docs/ai/video');
// Voice-over. TOUR_TTS_PY points at a Python that has edge-tts installed; without it the video has captions only.
// Only the caption text is sent to the speech service.
const TTS_PY = process.env.TOUR_TTS_PY;
const VOICE = process.env.TOUR_VOICE ?? 'vi-VN-HoaiMyNeural';
const W = 1440;
const H = 810;
if (!EMAIL || !PASSWORD) throw new Error('Set TOUR_EMAIL and TOUR_PASSWORD (an administrator of the running app).');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
// Time a caption stays up. Sized for the speed of the voice (about 9 characters a second), so a line of narration fits its slot.
const readTime = (text) => Math.max(2600, text.length * 78 + 1000);

const CSS = `
#tour-caption{position:fixed;left:50%;bottom:26px;transform:translateX(-50%);width:min(1240px,94vw);z-index:2147483000;
  background:rgba(15,23,42,.94);color:#fff;border-radius:16px;padding:16px 26px;box-shadow:0 10px 40px rgba(0,0,0,.35);
  font:600 25px/1.4 Inter,system-ui,sans-serif;opacity:0;transition:opacity .35s;pointer-events:none}
#tour-step{font:700 14px/1 Inter,system-ui,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:#ffa94d;margin-bottom:8px}
#tour-cursor{position:fixed;left:50%;top:50%;width:26px;height:26px;margin:-13px 0 0 -13px;border-radius:50%;z-index:2147483100;
  background:rgba(255,122,0,.85);border:3px solid #fff;box-shadow:0 2px 10px rgba(0,0,0,.45);pointer-events:none;
  transition:left .7s ease,top .7s ease,transform .15s}
#tour-cursor.press{transform:scale(.6)}
#tour-title{position:fixed;inset:0;z-index:2147483200;display:flex;flex-direction:column;align-items:center;justify-content:center;
  background:linear-gradient(135deg,#0f172a,#1e293b);color:#fff;text-align:center;opacity:0;pointer-events:none;transition:opacity .5s;
  font-family:Inter,system-ui,sans-serif;padding:0 80px}
#tour-title h1{font-size:56px;margin:0 0 18px;font-weight:800}
#tour-title p{font-size:28px;margin:0;color:#cbd5e1;line-height:1.5;white-space:pre-line}
.tour-hl{outline:4px solid #ff7a00!important;outline-offset:2px;background:rgba(255,122,0,.16)!important;border-radius:4px;
  position:relative;z-index:5}
`;

async function install(page) {
  await page.evaluate((css) => {
    if (document.getElementById('tour-root')) return;
    const style = document.createElement('style');
    style.textContent = css;
    document.head.appendChild(style);
    const make = (tag, id, parent) => {
      const el = document.createElement(tag);
      if (id) el.id = id;
      parent.appendChild(el);
      return el;
    };
    // Room under the page, so a short page can still be scrolled until the table is clear of the caption bar.
    document.body.style.paddingBottom = '260px';
    const root = make('div', 'tour-root', document.body);
    const caption = make('div', 'tour-caption', root);
    make('div', 'tour-step', caption);
    make('div', 'tour-text', caption);
    make('div', 'tour-cursor', root);
    const title = make('div', 'tour-title', root);
    make('h1', null, title);
    make('p', null, title);
    // Lookups used by the tour: a table by its (screen-reader) caption, a card by its heading.
    window.tourTable = (cap) => Array.from(document.querySelectorAll('table')).find((t) => (t.querySelector('caption') || {}).textContent?.trim() === cap);
    window.tourFieldset = (heading) => Array.from(document.querySelectorAll('fieldset')).find((f) => (f.querySelector('h3') || {}).textContent === heading);
  }, CSS);
}

let stepLabel = '';
let videoT0 = 0;
let narrationIndex = 0;
const narration = []; // { at: ms since the video started, file }

/** Make the text easier to say: letters of acronyms, product codes, symbols. */
function spoken(text) {
  return text
    .replace(/\bHM-(\d+)-[A-Z-]+/g, (_m, digits) => `mã H M ${digits.split('').join(' ')}`)
    .replace(/\bAI\b/g, 'A I')
    .replace(/\bSES\b/g, 'S E S')
    .replace(/\bLSTM\b/g, 'L S T M')
    .replace(/\bSKU\b/g, 'S K U')
    .replace(/\bPOS\b/g, 'P O S')
    .replace(/\bp95\b/g, 'p chín mươi lăm')
    .replace(/\bshop-([a-z])\b/g, 'shop $1')
    .replace(/(\d)%/g, '$1 phần trăm')
    .replace(/ – /g, ' đến ')
    .replace(/ = /g, ' bằng ')
    .replace(/ trừ /g, ' trừ ')
    .replace(/[“”"]/g, '')
    .replace(/·/g, ',')
    .replace(/\s+/g, ' ');
}

/**
 * Synthesize one line in the BACKGROUND. The recording never waits for the speech service: a slow or failing answer
 * would otherwise freeze the picture. Each line starts at its caption and is fitted into the caption's time afterwards.
 */
function synthesizeLater(text) {
  if (!TTS_PY) return null;
  const base = path.join(tmp, `line_${String(narrationIndex++).padStart(3, '0')}`);
  writeFileSync(`${base}.txt`, spoken(text), 'utf8');
  const attempt = (left) => new Promise((resolve, reject) => {
    const child = spawn(TTS_PY, ['-X', 'utf8', path.resolve('scripts/tts_edge.py'), `${base}.txt`, `${base}.mp3`, VOICE], { stdio: 'ignore' });
    child.on('close', (code) => {
      if (code === 0) resolve(`${base}.mp3`);
      else if (left > 0) attempt(left - 1).then(resolve, reject);
      else reject(new Error(`speech synthesis failed for: ${text}`));
    });
  });
  return attempt(2);
}

async function say(page, text, extra = 0) {
  await page.evaluate(([t, s]) => {
    document.getElementById('tour-text').textContent = t;
    document.getElementById('tour-step').textContent = s;
    document.getElementById('tour-caption').style.opacity = '1';
  }, [text, stepLabel]);
  const slot = readTime(text) + extra;
  const pending = synthesizeLater(text);
  if (pending) narration.push({ at: Date.now() - videoT0, slot, pending });
  await sleep(slot);
}
async function hush(page) {
  await page.evaluate(() => { document.getElementById('tour-caption').style.opacity = '0'; });
  await sleep(450);
}
async function titleCard(page, title, subtitle, ms, speech = '') {
  await page.evaluate(([t, sub]) => {
    const card = document.getElementById('tour-title');
    card.querySelector('h1').textContent = t;
    card.querySelector('p').textContent = sub;
    card.style.opacity = '1';
  }, [title, subtitle]);
  const slot = speech ? Math.max(ms, readTime(speech)) : ms;
  const pending = speech ? synthesizeLater(speech) : null;
  if (pending) narration.push({ at: Date.now() - videoT0, slot, pending });
  await sleep(slot);
  await page.evaluate(() => { document.getElementById('tour-title').style.opacity = '0'; });
  await sleep(600);
}

async function clearHl(page) {
  await page.evaluate(() => document.querySelectorAll('.tour-hl').forEach((e) => e.classList.remove('tour-hl')));
}

/** Scroll so the target sits near the top of the screen, leaving the bottom free for the caption. */
async function scrollTo(page, spec) {
  await page.evaluate((target) => {
    const el = target.selector ? document.querySelector(target.selector)
      : target.table ? window.tourTable(target.table)
        : window.tourFieldset(target.fieldset);
    if (!el) return;
    window.scrollTo({ top: el.getBoundingClientRect().top + window.scrollY - 150, behavior: 'smooth' });
  }, spec);
  await sleep(900);
}

/** Outline one column (header + the first rows) of the table whose caption is `caption`. */
async function hlColumn(page, caption, header, rows = 8) {
  await clearHl(page);
  const found = await page.evaluate(([cap, head, limit]) => {
    const table = window.tourTable(cap);
    if (!table) return false;
    const ths = Array.from(table.querySelectorAll('thead th'));
    const i = ths.findIndex((t) => t.innerText.trim().toLowerCase().startsWith(head.toLowerCase()));
    if (i < 0) return false;
    ths[i].classList.add('tour-hl');
    Array.from(table.querySelectorAll('tbody tr')).slice(0, limit).forEach((tr) => tr.cells[i] && tr.cells[i].classList.add('tour-hl'));
    return true;
  }, [caption, header, rows]);
  if (!found) throw new Error(`column "${header}" not found in table "${caption}"`);
}

/** Outline the row of table `caption` whose text contains `text` (or the first row when text is empty). */
async function hlRow(page, caption, text = '') {
  await clearHl(page);
  const found = await page.evaluate(([cap, wanted]) => {
    const table = window.tourTable(cap);
    if (!table) return false;
    const row = Array.from(table.querySelectorAll('tbody tr')).find((tr) => !wanted || tr.innerText.includes(wanted));
    if (!row) return false;
    Array.from(row.cells).forEach((c) => c.classList.add('tour-hl'));
    return true;
  }, [caption, text]);
  if (!found) throw new Error(`row "${text}" not found in table "${caption}"`);
}

async function hlElement(page, locator) {
  await clearHl(page);
  await locator.evaluate((el) => el.classList.add('tour-hl'));
}

async function rowCells(page, caption, text = '') {
  return page.evaluate(([cap, wanted]) => {
    const table = window.tourTable(cap);
    const row = Array.from(table.querySelectorAll('tbody tr')).find((tr) => !wanted || tr.innerText.includes(wanted));
    return Array.from(row.cells).map((c) => c.innerText.trim());
  }, [caption, text]);
}

async function moveCursor(page, locator) {
  await locator.scrollIntoViewIfNeeded();
  const box = await locator.boundingBox();
  if (!box) return;
  await page.evaluate(([x, y]) => {
    const c = document.getElementById('tour-cursor');
    c.style.left = `${x}px`;
    c.style.top = `${y}px`;
  }, [box.x + box.width / 2, box.y + box.height / 2]);
  await sleep(850);
}
async function click(page, locator) {
  await moveCursor(page, locator);
  await page.evaluate(() => document.getElementById('tour-cursor').classList.add('press'));
  await sleep(160);
  await locator.click();
  await page.evaluate(() => document.getElementById('tour-cursor').classList.remove('press'));
  await sleep(500);
}
async function choose(page, selectLocator, value) {
  await moveCursor(page, selectLocator);
  await selectLocator.selectOption(value);
  await sleep(600);
}

const tab = (page, name) => page.getByRole('tab', { name, exact: true });
/** Switch tab with the caption off, so a caption never describes a screen that has already changed. */
async function goTab(page, name) {
  await hush(page);
  await click(page, tab(page, name));
}
const card = (page, title) => page.locator('fieldset', { has: page.getByRole('heading', { name: title }) });

/** Put the model choices back to the defaults, through the API, whatever happened during the tour. */
async function resetDefaults(playwright) {
  const request = await playwright.request.newContext({ baseURL: API, extraHTTPHeaders: { Origin: BASE } });
  try {
    const login = await request.post('/api/v1/auth/login', { data: { email: EMAIL, password: PASSWORD } });
    if (!login.ok()) return;
    const { csrf_token: csrf } = await login.json();
    for (const [feature, option] of [['demand_forecast', 'auto'], ['allocation', 'fixed'], ['sync_monitor', 'iforest'], ['buffer', 'off']]) {
      await request.put(`/api/v1/ai/settings/${feature}`, { data: { option }, headers: { 'X-CSRF-Token': csrf } });
    }
  } finally {
    await request.dispose();
  }
}

mkdirSync(OUT, { recursive: true });
const tmp = path.join(OUT, '_raw');
rmSync(tmp, { recursive: true, force: true });
mkdirSync(tmp, { recursive: true });

const browser = await chromium.launch({ channel: 'chrome', headless: true });
let videoPath;
try {
  // 1. Sign in off camera, keep the session.
  const loginContext = await browser.newContext({ viewport: { width: W, height: H } });
  const loginPage = await loginContext.newPage();
  await loginPage.goto(`${BASE}/login`);
  await loginPage.getByPlaceholder('you@example.com').fill(EMAIL);
  await loginPage.getByPlaceholder('Nhập mật khẩu').fill(PASSWORD);
  await loginPage.locator('form button[type=submit]').click();
  await loginPage.waitForURL((url) => !url.pathname.startsWith('/login'));
  const storageState = await loginContext.storageState();
  await loginContext.close();

  // 2. Record.
  const context = await browser.newContext({ viewport: { width: W, height: H }, storageState, recordVideo: { dir: tmp, size: { width: W, height: H } } });
  videoT0 = Date.now();
  const page = await context.newPage();
  await page.goto(`${BASE}/ai`);
  await page.getByRole('tab', { name: 'Dự báo', exact: true }).waitFor();
  await install(page);
  await page.waitForSelector('section[aria-label="Dự báo của mô hình"] table', { timeout: 30000 });

  await titleCard(page, 'Hướng dẫn dùng Trợ lý AI', 'OctoFlow · Bán hàng đa kênh', 3500,
    'Xin chào. Đây là hướng dẫn dùng Trợ lý AI của OctoFlow.');

  const goTop = async () => { await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'smooth' })); await sleep(600); };
  const quiet = async (fn) => { await hush(page); await clearHl(page); await fn(); };

  // ---- Tổng quan -------------------------------------------------------------------------------------------------
  stepLabel = 'Tổng quan';
  await hlElement(page, page.getByRole('tablist').first());
  await say(page, 'Trợ lý AI có 5 tab. Hai tab chính là Dự báo và Chia hàng.');
  await hlElement(page, page.locator('section[aria-labelledby="ai-guardrail-title"]'));
  await say(page, 'Nhớ một điều: AI chỉ gợi ý, không tự đổi tồn kho.');
  await clearHl(page);

  // ---- Dự báo ----------------------------------------------------------------------------------------------------
  stepLabel = 'Tab Dự báo';
  await say(page, 'Tab Dự báo trả lời: 7 ngày tới, mỗi sản phẩm bán được khoảng bao nhiêu cái?');
  const F = 'Dự báo của mô hình';
  await scrollTo(page, { selector: 'section[aria-label="Dự báo của mô hình"]' });
  const first = await rowCells(page, F);
  await hlColumn(page, F, 'Sản phẩm');
  await say(page, 'Sản phẩm: mã hàng.');
  await hlColumn(page, F, 'Đã bán');
  await say(page, 'Đã bán 28 ngày qua: số thật, không phải dự đoán.');
  await hlColumn(page, F, 'AI đoán');
  await say(page, 'AI đoán 7 ngày tới: số cái AI dự đoán sẽ bán. Đây là cột quan trọng nhất.');
  await hlColumn(page, F, 'Thường nằm');
  await say(page, 'Thường nằm trong khoảng: mức thấp đến cao hợp lý. Không phải cam kết.');
  await hlColumn(page, F, 'Kho đủ bán');
  await say(page, 'Kho đủ bán: số ngày hàng còn đủ bán theo dự đoán.');
  await hlRow(page, F);
  await say(page, `Ví dụ: ${first[0]} đã bán ${first[1]} cái, AI đoán ${first[2]} cái tuần tới, kho đủ bán ${first[4]}.`);
  await clearHl(page);
  await click(page, page.getByRole('button', { name: 'Hiện chi tiết kỹ thuật' }));
  await say(page, 'Nút Chi tiết kỹ thuật mở thêm cách dự báo và độ tin cậy. Người dùng thường không cần xem.');
  await click(page, page.getByRole('button', { name: 'Ẩn chi tiết kỹ thuật' }));

  // ---- Chia hàng -------------------------------------------------------------------------------------------------
  stepLabel = 'Tab Chia hàng';
  await goTop();
  await goTab(page, 'Chia hàng');
  await hlElement(page, page.locator('section[aria-label="Đề xuất chia hàng theo kênh"] ol'));
  await say(page, 'Tab Chia hàng: một sản phẩm bán trên nhiều kênh thì chia hàng cho từng kênh thế nào? Làm ba bước.');
  await clearHl(page);
  const wanted = await page.locator('#alloc-variant option', { hasText: 'HM-768931-BLACK' }).first().getAttribute('value');
  await choose(page, page.locator('#alloc-variant'), wanted);
  await say(page, 'Chọn sản phẩm, rồi bấm Tạo đề xuất.');
  await click(page, page.getByRole('button', { name: 'Tạo đề xuất' }));
  const P = 'Đề xuất chia hàng theo kênh';
  await page.waitForFunction((cap) => Array.from(document.querySelectorAll('table')).some((t) => (t.querySelector('caption') || {}).textContent === cap), P, { timeout: 20000 });
  await scrollTo(page, { selector: 'section[aria-label="Đề xuất chia hàng theo kênh"] h3' });
  await hlColumn(page, P, 'Tình trạng');
  await say(page, 'Tình trạng kênh: ổn, chập chờn hoặc lỗi.');
  await hlColumn(page, P, 'Đã bán 28');
  await say(page, 'Đã bán 28 ngày: kênh bán nhiều thì được giữ nhiều hàng.');
  await hlColumn(page, P, 'Nên giữ (tỉ lệ)');
  await sleep(1200);
  await hlColumn(page, P, 'Nên giữ (số cái)');
  await say(page, 'Nên giữ: phần trăm và số cái mỗi kênh được giữ. Cộng lại bằng tổng hàng còn bán được.');
  const failing = await page.evaluate((cap) => Array.from(window.tourTable(cap).querySelectorAll('tbody tr')).some((tr) => tr.innerText.includes('Kênh đang lỗi')), P);
  if (failing) {
    await hlRow(page, P, 'Kênh đang lỗi');
    await say(page, 'Kênh này đang lỗi nên nhận 0. Hàng được dồn cho các kênh còn lại.');
  }
  await clearHl(page);
  await click(page, page.getByRole('button', { name: 'Xem trước phân bổ' }));
  const PL = 'Bản xem trước phân bổ';
  await page.waitForFunction((cap) => Array.from(document.querySelectorAll('table')).some((t) => (t.querySelector('caption') || {}).textContent === cap), PL, { timeout: 20000 });
  await scrollTo(page, { table: PL });
  await hlColumn(page, PL, 'Sau khi áp dụng');
  await say(page, 'Xem trước cho biết số hàng mỗi kênh sẽ được giữ. Chưa đẩy gì lên kênh.');
  await clearHl(page);
  const notice = page.getByRole('status').filter({ hasText: 'Chưa thể áp dụng' });
  if (await notice.count()) {
    await hlElement(page, notice.first());
    await say(page, 'Bản demo dùng kênh mô phỏng nên báo chưa áp dụng được. Với kênh thật thì thực thi được.');
    await clearHl(page);
  }
  await hlElement(page, page.getByRole('button', { name: 'Mở trang tồn kho để duyệt và thực thi' }));
  await say(page, 'Muốn áp dụng thật: mở trang tồn kho, quản trị viên bấm Thực thi.');
  await clearHl(page);

  // ---- Chọn mô hình ----------------------------------------------------------------------------------------------
  stepLabel = 'Tab Chọn mô hình';
  await goTop();
  await goTab(page, 'Chọn mô hình');
  await page.getByRole('heading', { name: 'Chọn mô hình cho từng tính năng' }).waitFor();
  const forecastCard = card(page, 'Dự báo bán hàng');
  await scrollTo(page, { fieldset: 'Dự báo bán hàng' });
  await hlElement(page, forecastCard);
  await say(page, 'Tab Chọn mô hình: mỗi tính năng AI có vài cách làm. Bạn chọn cách nào thì hệ thống dùng cách đó.');
  await clearHl(page);
  await click(page, forecastCard.locator('label', { hasText: 'LSTM nhỏ' }).locator('input'));
  await click(page, forecastCard.getByRole('button', { name: 'Lưu lựa chọn' }));
  await forecastCard.getByText('Đang dùng: LSTM nhỏ').waitFor();
  await hlElement(page, forecastCard.getByText('Đang dùng: LSTM nhỏ'));
  await say(page, 'Ví dụ chọn LSTM rồi lưu. Chỉ quản trị viên đổi được, và mọi thay đổi đều được ghi lại.');
  await clearHl(page);
  // back to the default forecast, and the readable monitor for the next part: no narration
  await hush(page);
  await click(page, forecastCard.locator('label', { hasText: 'Tự chọn theo cổng của shop' }).locator('input'));
  await click(page, forecastCard.getByRole('button', { name: 'Lưu lựa chọn' }));
  await forecastCard.getByText('Đang dùng: Tự chọn theo cổng của shop').waitFor();
  const monitorCard = card(page, 'Giám sát đồng bộ');
  await click(page, monitorCard.locator('label', { hasText: 'Độ trễ và tỉ lệ lỗi từng kênh' }).locator('input'));
  await click(page, monitorCard.getByRole('button', { name: 'Lưu lựa chọn' }));
  await monitorCard.getByText('Đang dùng: Độ trễ và tỉ lệ lỗi từng kênh').waitFor();

  // ---- Giám sát --------------------------------------------------------------------------------------------------
  stepLabel = 'Tab Giám sát đồng bộ';
  await goTop();
  await goTab(page, 'Giám sát đồng bộ');
  const M = 'Độ trễ và tỉ lệ lỗi theo kênh';
  await page.waitForFunction((cap) => Array.from(document.querySelectorAll('table')).some((t) => (t.querySelector('caption') || {}).textContent === cap), M, { timeout: 30000 });
  await scrollTo(page, { table: M });
  await say(page, 'Tab Giám sát cho biết việc cập nhật tồn lên các kênh có ổn không. Mỗi dòng là một kênh.');
  await hlColumn(page, M, 'Trạng thái');
  await say(page, 'Trạng thái: Ổn, Theo dõi, Báo động hoặc Không hoạt động.');
  await hlColumn(page, M, 'Tỉ lệ lỗi');
  await say(page, 'Tỉ lệ lỗi: từ 50 phần trăm là báo động.');
  await hlColumn(page, M, 'Độ trễ p95 mức nền');
  await say(page, 'Độ trễ được so với mức bình thường của chính kênh đó.');
  const alarm = await page.evaluate((cap) => Array.from(window.tourTable(cap).querySelectorAll('tbody tr')).some((tr) => tr.innerText.includes('Báo động')), M);
  if (alarm) {
    await hlRow(page, M, 'Báo động');
    await say(page, 'Kênh này đang báo động nên không được chia hàng ở tab Chia hàng.');
  }
  await clearHl(page);
  // back to the default monitor: no narration
  await hush(page);
  await goTop();
  await goTab(page, 'Chọn mô hình');
  await page.getByRole('heading', { name: 'Chọn mô hình cho từng tính năng' }).waitFor();
  const monitorCard2 = card(page, 'Giám sát đồng bộ');
  await click(page, monitorCard2.locator('label', { hasText: 'Isolation Forest + luật' }).locator('input'));
  await click(page, monitorCard2.getByRole('button', { name: 'Lưu lựa chọn' }));
  await monitorCard2.getByText('Đang dùng: Isolation Forest + luật').waitFor();

  await titleCard(page, 'Tóm lại', 'Dự báo: AI đoán tuần tới bán bao nhiêu\nChia hàng: AI gợi ý mỗi kênh giữ bao nhiêu\nAI chỉ gợi ý, không tự đổi tồn kho', 4500,
    'Tóm lại. Xem Dự báo, dùng Chia hàng để xem gợi ý, rồi quản trị viên duyệt. AI chỉ gợi ý.');

  videoPath = await page.video().path();
  await context.close();
} finally {
  await browser.close();
  const pw = await import('playwright-core');
  await resetDefaults(pw);
}

if (videoPath) {
  const raw = path.join(OUT, 'huong-dan-tro-ly-ai.webm');
  renameSync(videoPath, raw);
  const mp4 = path.join(OUT, 'huong-dan-tro-ly-ai.mp4');
  const args = ['-y', '-i', raw];
  if (narration.length > 0) {
    // 1. wait for every voice and fit it into its caption's time
    const lines = [];
    for (const item of narration) {
      const file = await item.pending;
      const probe = spawnSync('ffprobe', ['-v', 'error', '-show_entries', 'format=duration', '-of', 'default=nw=1:nk=1', file], { encoding: 'utf8' });
      const ms = Math.round(parseFloat(probe.stdout) * 1000);
      // A line that would run past its caption is sped up a little (at most 1.3x) so it ends with the caption.
      const tempo = Math.min(1.3, Math.max(1, ms / Math.max(1000, item.slot - 350)));
      lines.push({ at: item.at, file, tempo, ms });
    }
    // kept next to the video, so a failure below can be redone without recording again
    writeFileSync(path.join(OUT, 'narration-timeline.json'), JSON.stringify(lines.map(({ at, file, tempo, ms }) => ({ at, file: path.basename(file), tempo, ms })), null, 2), 'utf8');

    // 2. mix all the voices into ONE audio file (sample-accurate), separately from the video
    const wav = path.join(tmp, 'narration.wav');
    const mixArgs = ['-y'];
    lines.forEach((line) => mixArgs.push('-i', line.file));
    const chains = lines.map((line, i) => `[${i}:a]aresample=44100,atempo=${line.tempo.toFixed(3)},adelay=${Math.max(0, line.at)}|${Math.max(0, line.at)}[a${i}]`);
    const labels = lines.map((_line, i) => `[a${i}]`).join('');
    const graph = `${chains.join(';')};${labels}amix=inputs=${lines.length}:normalize=0:dropout_transition=0,volume=1.6[aout]`;
    const scriptFile = path.join(tmp, 'mix.txt');
    writeFileSync(scriptFile, graph, 'utf8');
    mixArgs.push('-filter_complex_script', scriptFile, '-map', '[aout]', '-ar', '44100', '-ac', '1', wav);
    const mix = spawnSync('ffmpeg', mixArgs, { stdio: 'inherit' });
    if (mix.status !== 0) throw new Error('ffmpeg could not mix the narration');
    args.push('-i', wav, '-map', '0:v', '-map', '1:a', '-c:a', 'aac', '-b:a', '128k');
  }
  args.push('-vf', 'scale=1280:720', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-crf', '21', '-movflags', '+faststart', mp4);
  const run = spawnSync('ffmpeg', args, { stdio: 'inherit' });
  if (run.status !== 0) throw new Error('ffmpeg could not build the final video');
  rmSync(raw, { force: true });
  rmSync(tmp, { recursive: true, force: true });
  rmSync(path.join(OUT, 'narration-timeline.json'), { force: true });
  console.log('video:', mp4, narration.length > 0 ? `(voice-over: ${narration.length} lines)` : '(captions only)');
}
