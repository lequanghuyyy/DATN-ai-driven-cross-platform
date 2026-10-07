import { afterEach, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  isNative: vi.fn(() => false), getItem: vi.fn(), setItem: vi.fn(), removeItem: vi.fn(),
  setKeyPrefix: vi.fn(), setSynchronize: vi.fn(), setDefaultKeychainAccess: vi.fn(),
}));
vi.mock('@capacitor/core', () => ({ Capacitor: { isNativePlatform: mocks.isNative } }));
vi.mock('@aparajita/capacitor-secure-storage', () => ({
  KeychainAccess: { whenUnlockedThisDeviceOnly: 1 },
  SecureStorage: {
    getItem: mocks.getItem, setItem: mocks.setItem, removeItem: mocks.removeItem,
    setKeyPrefix: mocks.setKeyPrefix, setSynchronize: mocks.setSynchronize,
    setDefaultKeychainAccess: mocks.setDefaultKeychainAccess,
  },
}));

import { loadNativeSessionToken, saveNativeSessionToken } from './native-session-storage';

afterEach(() => vi.clearAllMocks());

it('never falls back to localStorage on the web', async () => {
  const localSpy = vi.spyOn(Storage.prototype, 'setItem');
  await expect(loadNativeSessionToken()).resolves.toBe('');
  await expect(saveNativeSessionToken('secret')).rejects.toThrow('unavailable on the web');
  expect(localSpy).not.toHaveBeenCalled();
  expect(mocks.setItem).not.toHaveBeenCalled();
  localSpy.mockRestore();
});
