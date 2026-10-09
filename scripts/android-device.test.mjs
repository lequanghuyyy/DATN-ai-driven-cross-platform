import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseAdbDevices, parseJavaMajor, selectDevice, validateNativeApi } from './android-device.mjs';

test('rejects empty, insecure, loopback and credential-bearing mobile API origins', () => {
  for (const bad of ['', ' ', 'http://api.example.test', 'https://localhost', 'https://localhost.',
    'https://127.0.0.1', 'https://127.12.0.1:8080', 'https://[::1]',
    'capacitor://localhost', 'https://user:pass@api.example.test',
    'https://api.example.test/api', 'https://api.example.test/?key=1',
    'https://api.example.test/#frag', 'not a url']) {
    assert.notEqual(validateNativeApi(bad), null, 'Must reject: ' + bad);
  }
});

test('accepts production-equivalent public HTTPS API origins', () => {
  assert.equal(validateNativeApi('https://api.example.test'), null);
  assert.equal(validateNativeApi('https://api.example.test:8443/'), null);
});

test('parses authorized, unauthorized and offline ADB USB/TCP devices', () => {
  const devices = parseAdbDevices('List of devices attached\nR58M12345 device product:something\n192.0.2.5:5555 offline\nABC unauthorized\n');
  assert.deepEqual(devices, [
    { serial: 'R58M12345', status: 'device' },
    { serial: '192.0.2.5:5555', status: 'offline' },
    { serial: 'ABC', status: 'unauthorized' },
  ]);
});

test('refuses ambiguous, unauthorized and disconnected devices', () => {
  const many = [{ serial: 'PHONE-A', status: 'device' }, { serial: 'PHONE-B', status: 'device' }];
  assert.throws(() => selectDevice(many), /Nhiều thiết bị/);
  assert.equal(selectDevice(many, 'PHONE-B'), 'PHONE-B');
  assert.throws(() => selectDevice(many, 'MISSING'), /không tìm thấy/);
  assert.throws(() => selectDevice([{ serial: 'PHONE-A', status: 'unauthorized' }]), /Chưa có thiết bị/);
});

test('detects installed Java major versions for preflight', () => {
  assert.equal(parseJavaMajor('openjdk version "21.0.6" 2025-01-21'), 21);
  assert.equal(parseJavaMajor('openjdk 23.0.2 2025-01-21'), 23);
  assert.equal(parseJavaMajor('java version "1.8.0_421"'), 8);
  assert.equal(parseJavaMajor('broken'), null);
});
