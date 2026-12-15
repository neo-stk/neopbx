import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { FaxClient, faxLink } from '../../src/fax/fax-client.ts';
import { programPath } from '../../src/fax/fax-printer-link.ts';
import { faxSetupAction, faxSetupFailure } from '../../src/fax/fax-view.ts';
import { policyPath, readPolicy } from '../../src/managed-policy.ts';

it('gives a redirected profile its own guidance instead of offering elevation again', () => {
	expect(faxSetupFailure('profile_mismatch')).toEqual({ state: 'profile-mismatch' });
	expect(faxSetupFailure('printer unavailable')).toEqual({ state: 'failed', message: 'printer unavailable' });
});

describe("the administrator's policy", () => {
	it('turns the fax printer off with fax_printer false, and anything else is no policy', () => {
		expect(readPolicy('x', () => '{"fax_printer": false}')).toEqual({ faxPrinter: false });
		expect(readPolicy('x', () => '{"fax_printer": "no"}')).toEqual({});
		expect(readPolicy('x', () => 'not json')).toEqual({});
		expect(readPolicy('x', () => {
			throw new Error('missing');
		})).toEqual({});
		expect(policyPath('win32', { ProgramData: 'D:\\Data' })).toBe('D:\\Data\\NeoPBX\\policy.json');
		expect(policyPath('linux', {})).toBe('/etc/neopbx/desktop-policy.json');
	});
});


describe('the phone system as the fax printer asks it', () => {
	type Call = { url: string; init?: RequestInit };
	const fake = (answers: Record<string, { status?: number; body: unknown }>) => {
		const calls: Call[] = [];
		const fetch = async (url: string, init?: RequestInit) => {
			calls.push({ url, init });
			const key = Object.keys(answers).find((k) => url.includes(k));
			const a = key ? answers[key]! : { status: 404, body: { success: false, error: 'Not found.', code: 'not_found' } };
			return new Response(JSON.stringify(a.body), { status: a.status ?? 200, headers: { 'Content-Type': 'application/json' } });
		};
		return { calls, client: new FaxClient('https://pbx.fernhill.example', fetch) };
	};

	it('asks for the boxes the person may send from and keeps only well-formed ones', async () => {
		const { calls, client } = fake({
			'/api/fax/boxes': { body: { success: true, data: { items: [{ id: '3', name: 'Office fax', fax_number: '+493023125009' }, { id: 'x', name: 'Bad' }], total: 2 } } }
		});
		expect(await client.boxes()).toEqual([{ id: '3', name: 'Office fax', fax_number: '+493023125009' }]);
		expect(calls[0]!.url).toContain('sendable=true');
	});
});

describe('the printer program', () => {
	it('is found next to the packaged app, in the build folder while developing, or where NEOPBX_FAX_PRINTER says', () => {
		const base = { packaged: true, resources: '/opt/NeoPBX/resources', appDir: '/src/apps/desktop', env: {}, arch: 'x64' };
		expect(programPath({ ...base, platform: 'linux' })).toBe(path.join('/opt/NeoPBX/resources', 'fax-printer', 'neopbx-fax-printer'));
		expect(programPath({ ...base, platform: 'win32' })).toBe(path.join('/opt/NeoPBX/resources', 'fax-printer', 'neopbx-fax-printer.exe'));
		expect(programPath({ ...base, packaged: false, platform: 'darwin', arch: 'arm64' })).toBe(
			path.join('/src/apps/desktop', 'build', 'fax-printer', 'mac-arm64', 'neopbx-fax-printer')
		);
		expect(programPath({ ...base, env: { NEOPBX_FAX_PRINTER: '/tmp/p' }, platform: 'linux' })).toBe('/tmp/p');
	});
});

describe("a sent fax's notification", () => {
	it('opens that fax in its box on the Fax tab', () => {
		expect(faxLink('7', '41')).toBe('/phone/fax?box=7&fax=41');
		expect(faxLink('7&x=1', '41')).toBe('/phone/fax?box=7%26x%3D1&fax=41');
	});
});

describe('the one action Settings offers for the printer', () => {
	it('sets up a printer that waits for the administrator\'s move, and none that is simply ready', () => {
		expect(faxSetupAction({ state: 'ready', name: 'NeoPBX Fax', move: true })).toBe('setup');
		expect(faxSetupAction({ state: 'ready', name: 'NeoPBX Fax' })).toBeNull();
		expect(faxSetupAction({ state: 'needs-admin' })).toBe('setup');
		expect(faxSetupAction({ state: 'stuck', name: 'NeoPBX Fax' })).toBe('remove');
		expect(faxSetupAction({ state: 'signed-out' })).toBeNull();
	});
});
