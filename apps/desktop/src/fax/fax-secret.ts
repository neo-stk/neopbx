import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import type { Sealer } from '../config.ts';

export function faxSecretStore(file: string, storage: Sealer) {
	return {
		load(): string {
			try {
				const saved = JSON.parse(fs.readFileSync(file, 'utf8')) as { sealed?: unknown; data?: unknown };
				if (typeof saved.data !== 'string') return '';
				return saved.sealed === true ? storage.decryptString(Buffer.from(saved.data, 'base64')) : saved.data;
			} catch {
				return '';
			}
		},
		save(secret: string): void {
			if (!secret) {
				fs.rmSync(file, { force: true });
				return;
			}
			const sealed = storage.isEncryptionAvailable();
			const data = sealed ? storage.encryptString(secret).toString('base64') : secret;
			fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
			const temporary = `${file}.${randomUUID()}.tmp`;
			try {
				fs.writeFileSync(temporary, JSON.stringify({ sealed, data }), { flag: 'wx', mode: 0o600 });
				fs.renameSync(temporary, file);
			} finally {
				fs.rmSync(temporary, { force: true });
			}
		}
	};
}
