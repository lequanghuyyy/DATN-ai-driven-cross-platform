const { contextBridge, ipcRenderer } = require('electron');
contextBridge.exposeInMainWorld('server', {
  get: () => ipcRenderer.invoke('server:get'),
  set: origin => ipcRenderer.invoke('server:set', origin),
});
