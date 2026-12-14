import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { expect, it, vi } from 'vitest';
import { faxSecretStore } from '../../src/fax/fax-secret.ts';

it('replaces the saved value atomically and keeps the previous file if replacement fails', () => {
	const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-store-'));
	const file = path.join(dir, 'secret.json');
	const storage = {
		isEncryptionAvailable: () => true,
		encryptString: (text: string) => Buffer.from(text),
		decryptString: (data: Buffer) => data.toString()
	};
	const store = faxSecretStore(file, storage);
	try {
		store.save('first');
		const previous = path.join(dir, 'previous');
		fs.linkSync(file, previous);
		store.save('second');
		expect(faxSecretStore(previous, storage).load()).toBe('first');
		expect(store.load()).toBe('second');
		if (process.platform !== 'win32') expect(fs.statSync(file).mode & 0o777).toBe(0o600);
		vi.spyOn(fs, 'renameSync').mockImplementationOnce(() => { throw new Error('write refused'); });
		expect(() => store.save('third')).toThrow('write refused');
		expect(store.load()).toBe('second');
		expect(fs.readdirSync(dir).sort()).toEqual(['previous', 'secret.json']);
		store.save('');
		expect(fs.existsSync(file)).toBe(false);
	} finally {
		vi.restoreAllMocks();
		fs.rmSync(dir, { recursive: true, force: true });
	}
});
