import { app, BrowserWindow, dialog, ipcMain, Menu, shell } from 'electron';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { startGateway } from './gateway.mjs';
import { loadApiOrigin, saveApiOrigin } from './settings.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const settingsPage = join(here, 'settings.html');
const mac = process.platform === 'darwin';
let gateway;
let apiOrigin;
let mainWindow = null;
let settingsWindow = null;

const secure = { contextIsolation: true, nodeIntegration: false, sandbox: true };
const settingsFile = () => join(app.getPath('userData'), 'settings.json');

function openExternal(raw) {
  try { if (new URL(raw).protocol === 'https:') void shell.openExternal(raw); } catch { /* not a link */ }
}

function createMainWindow() {
  mainWindow = new BrowserWindow({ width: 1366, height: 860, minWidth: 380, minHeight: 600, title: 'OctoFlow', backgroundColor: '#ffffff', webPreferences: secure });
  const { webContents } = mainWindow;
  webContents.setWindowOpenHandler(({ url }) => { openExternal(url); return { action: 'deny' }; });
  webContents.on('will-navigate', (event, url) => {
    if (new URL(url).origin !== gateway.origin) { event.preventDefault(); openExternal(url); }
  });
  webContents.session.setPermissionRequestHandler((_contents, permission, allow) => allow(permission === 'clipboard-sanitized-write'));
  mainWindow.on('closed', () => { mainWindow = null; });
  void mainWindow.loadURL(gateway.origin);
}

function openSettings() {
  if (settingsWindow) return settingsWindow.focus();
  settingsWindow = new BrowserWindow({
    width: 480, height: 300, resizable: false, minimizable: false, maximizable: false, title: 'Địa chỉ máy chủ',
    ...(mainWindow ? { parent: mainWindow } : {}), webPreferences: { ...secure, preload: join(here, 'settings-preload.cjs') },
  });
  settingsWindow.setMenuBarVisibility(false);
  settingsWindow.webContents.on('will-navigate', event => event.preventDefault());
  settingsWindow.on('closed', () => { settingsWindow = null; });
  void settingsWindow.loadFile(settingsPage);
}

function fromSettings(event) {
  if (event.senderFrame?.url !== pathToFileURL(settingsPage).href) throw new Error('Forbidden');
}

ipcMain.handle('server:get', event => { fromSettings(event); return apiOrigin; });
ipcMain.handle('server:set', async (event, raw) => {
  fromSettings(event);
  const previous = apiOrigin;
  try { apiOrigin = saveApiOrigin(settingsFile(), raw); } catch (error) { return { error: error.message }; }
  // A session cookie belongs to the server that issued it; never send it to another one.
  if (apiOrigin !== previous && mainWindow) await mainWindow.webContents.session.clearStorageData({ storages: ['cookies'] });
  void mainWindow?.loadURL(gateway.origin);
  settingsWindow?.close();
  return {};
});

function buildMenu() {
  const server = { label: 'Địa chỉ máy chủ…', accelerator: 'CmdOrCtrl+,', click: openSettings };
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(mac ? [{ label: 'OctoFlow', submenu: [{ role: 'about' }, server, { type: 'separator' }, { role: 'hide' }, { role: 'quit' }] }]
      : [{ label: 'Ứng dụng', submenu: [server, { type: 'separator' }, { role: 'quit', label: 'Thoát' }] }]),
    { role: 'editMenu', label: 'Chỉnh sửa' },
    { label: 'Hiển thị', submenu: [
      { role: 'reload', label: 'Tải lại' }, { role: 'resetZoom', label: 'Cỡ gốc' }, { role: 'zoomIn', label: 'Phóng to' },
      { role: 'zoomOut', label: 'Thu nhỏ' }, { role: 'togglefullscreen', label: 'Toàn màn hình' },
      ...(app.isPackaged ? [] : [{ role: 'toggleDevTools' }]),
    ] },
  ]));
}

async function launch() {
  apiOrigin = loadApiOrigin(settingsFile(), process.env.OCTOFLOW_API_URL);
  gateway = await startGateway({ root: join(here, '..', 'renderer'), getTarget: () => apiOrigin, port: 47615 });
  buildMenu();
  createMainWindow();
}

if (!app.requestSingleInstanceLock()) app.quit();
else {
  app.on('second-instance', () => {
    if (!mainWindow) return;
    if (mainWindow.isMinimized()) mainWindow.restore();
    mainWindow.focus();
  });
  app.on('window-all-closed', () => { if (!mac) app.quit(); });
  app.on('activate', () => { if (gateway && !mainWindow) createMainWindow(); });
  app.on('will-quit', () => gateway?.close());
  // Electron only becomes ready after this module finishes loading; a top-level await would deadlock.
  app.whenReady().then(launch).catch(error => { dialog.showErrorBox('OctoFlow', error.message); app.exit(1); });
}
