import { Capacitor } from '@capacitor/core';
import { KeychainAccess, SecureStorage } from '@aparajita/capacitor-secure-storage';

const sessionKey = 'opaque-session';
let configured: Promise<void> | null = null;

export function isNativeSession(): boolean {
  return Capacitor.isNativePlatform();
}

async function configure(): Promise<void> {
  if (!isNativeSession()) throw new Error('Native secure storage is unavailable on the web.');
  configured ??= (async () => {
    await SecureStorage.setKeyPrefix('datt-auth_');
    await SecureStorage.setSynchronize(false);
    await SecureStorage.setDefaultKeychainAccess(KeychainAccess.whenUnlockedThisDeviceOnly);
  })();
  return configured;
}

export async function loadNativeSessionToken(): Promise<string> {
  if (!isNativeSession()) return '';
  await configure();
  return await SecureStorage.getItem(sessionKey) ?? '';
}

export async function saveNativeSessionToken(token: string): Promise<void> {
  await configure();
  await SecureStorage.setItem(sessionKey, token);
}

export async function removeNativeSessionToken(): Promise<void> {
  if (!isNativeSession()) return;
  await configure();
  await SecureStorage.removeItem(sessionKey);
}
