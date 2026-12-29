// @vitest-environment node
/**
 * The logic of the remote sites pages: the checks of the gateway's settings
 * match the server's, and a site offers only the devices it may take.
 */
import { describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { REFUSAL_REASONS, SITE_STATES } from '../../../src/lib/api/sites.ts';
import {
	deviceChoices,
	gatewayParts,
	portOk,
	rangeOk,
	REASON_KEY,
	settingsErrors,
	STATE_KEY
} from '../../../src/lib/sites/sites.ts';

const strings = en as unknown as Record<string, Record<string, string>>;
const has = (key: string) => {
	const [area, name] = key.split('.') as [string, string];
	return typeof strings[area]?.[name] === 'string';
};

describe('ports and ranges', () => {
	test('a port is 1 to 65535, and 0 only where it turns something off', () => {
		expect(portOk('5060')).toBe(true);
		expect(portOk(' 65535 ')).toBe(true);
		expect(portOk('0')).toBe(false);
		expect(portOk('0', true)).toBe(true);
		expect(portOk('65536')).toBe(false);
		expect(portOk('50a')).toBe(false);
		expect(portOk('')).toBe(false);
	});

	test('the audio ports are a range above 1023 with at least four ports', () => {
		expect(rangeOk('20000-20999')).toBe(true);
		expect(rangeOk(' 20000 - 20003 ')).toBe(true);
		expect(rangeOk('20000-20002')).toBe(false);
		// A call takes an even port and the next one
		expect(rangeOk('20001-20004')).toBe(false);
		expect(rangeOk('20001-20005')).toBe(true);
		expect(rangeOk('1000-2000')).toBe(false);
		expect(rangeOk('20000-70000')).toBe(false);
		expect(rangeOk('20000')).toBe(false);
	});
});

describe('settingsErrors', () => {
	const good = {
		sip_port: '5060',
		media_ports: '20000-20999',
		provisioning_port: '3377',
		provisioning_http_port: '0'
	};

	test('the defaults hold', () => {
		expect(settingsErrors(good)).toEqual({});
	});

	test('each field says what is wrong with it', () => {
		expect(
			settingsErrors({
				sip_port: '0',
				media_ports: 'x',
				provisioning_port: '70000',
				provisioning_http_port: '-1'
			})
		).toEqual({
			sip_port: 'sites.port_invalid',
			media_ports: 'sites.range_invalid',
			provisioning_port: 'sites.port_off_invalid',
			provisioning_http_port: 'sites.port_off_invalid'
		});
	});

	test('a range saved with room for one call may stay, another one may not', () => {
		const old = { ...good, media_ports: '20001-20004' };
		expect(settingsErrors(old, '20001-20004')).toEqual({});
		expect(settingsErrors(old, '20000-20999')).toEqual({ media_ports: 'sites.range_invalid' });
		expect(settingsErrors(old)).toEqual({ media_ports: 'sites.range_invalid' });
	});

	test('two listeners on one port clash, a port that is off does not', () => {
		expect(settingsErrors({ ...good, provisioning_port: '5060' })).toEqual({
			provisioning_port: 'sites.ports_clash'
		});
		expect(settingsErrors({ ...good, provisioning_http_port: '3377' })).toEqual({
			provisioning_http_port: 'sites.ports_clash'
		});
		expect(settingsErrors({ ...good, provisioning_port: '0', provisioning_http_port: '0' })).toEqual({});
	});

	test('every key it answers is an English string', () => {
		const all = settingsErrors({
			sip_port: '',
			media_ports: '',
			provisioning_port: 'x',
			provisioning_http_port: 'x'
		});
		const clash = settingsErrors({ ...good, provisioning_port: '5060' });
		for (const key of [...Object.values(all), ...Object.values(clash)]) expect(has(key!), key).toBe(true);
	});
});

describe('deviceChoices', () => {
	const devices = [
		{ id: '1', name: 'Desk phone', kind: 'desk_phone' as const, extension_id: '10', department_id: 'a' },
		{ id: '2', name: 'Web caller', kind: 'web' as const, extension_id: '10', department_id: 'a' },
		{ id: '3', name: 'App', kind: 'app' as const, extension_id: '11', department_id: 'a' },
		{ id: '4', name: 'Fax adapter', kind: 'adapter' as const, extension_id: '12', department_id: 'b' },
		{ id: '5', name: 'Door', kind: 'sip' as const, extension_id: '99', department_id: 'a' }
	];
	const extensions = [
		{ id: '10', number: '210', name: 'Lena Meyer' },
		{ id: '11', number: '9', name: 'Reception' },
		{ id: '12', number: '1000', name: 'Fax' }
	];

	test('a site of every department takes desk phones, adapters and SIP devices, by number', () => {
		expect(deviceChoices(devices, extensions, { department_id: null })).toEqual([
			{ id: '5', number: '', label: 'Door', kind: 'sip' },
			{ id: '1', number: '210', label: '210 Lena Meyer, Desk phone', kind: 'desk_phone' },
			{ id: '4', number: '1000', label: '1000 Fax, Fax adapter', kind: 'adapter' }
		]);
	});

	test("a department's site takes only that department's devices", () => {
		expect(deviceChoices(devices, extensions, { department_id: 'b' }).map((c) => c.id)).toEqual(['4']);
	});
});

test('the gateway line leaves out what is not known', () => {
	expect(
		gatewayParts({ gateway_host: 'office-pi', gateway_version: '0.0.80', gateway_arch: 'arm64' })
	).toEqual(['office-pi', '0.0.80', 'arm64']);
	expect(gatewayParts({ gateway_host: '', gateway_version: '0.0.80', gateway_arch: '' })).toEqual(['0.0.80']);
});

test('every state and refusal reason the server sends has an English string', () => {
	for (const s of SITE_STATES) expect(has(STATE_KEY[s]), s).toBe(true);
	for (const r of REFUSAL_REASONS) expect(has(REASON_KEY[r]), r).toBe(true);
});
