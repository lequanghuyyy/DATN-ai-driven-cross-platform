// Tooling compatibility only: not an iOS build or runtime test.
import { createRequire } from 'node:module';
import { expect, it } from 'vitest';

const require = createRequire(import.meta.url);

it('the patched UUID dependency keeps xcode project ID generation working', () => {
  const xcode = require('xcode');
  const project = xcode.project('not-read-in-this-test.pbxproj');
  project.hash = { project: { objects: {} } };
  const identifiers = new Set<string>();
  for (let index = 0; index < 100; index += 1) {
    const id: string = project.generateUuid();
    expect(id).toMatch(/^[A-F0-9]{24}$/);
    identifiers.add(id);
  }
  expect(identifiers.size).toBe(100);
});
