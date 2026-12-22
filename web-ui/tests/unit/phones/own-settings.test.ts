/** The phone's own settings between the sheet's form and the API */
import { describe, expect, test } from 'vitest';
import type { PhoneSettings } from '../../../src/lib/api/phones.ts';
import { ownSettingsOf, readPaging, withOwnSettings } from '../../../src/lib/phones/own-settings.ts';
import phone from '../../fixtures/phones/phone.json';

const ALL = ['phonebook', 'firmware', 'syslog', 'vlan', 'lldp', 'paging', 'key_transfer'];
const settings = phone.data.settings as unknown as PhoneSettings;

describe('readPaging', () => {
	test('reads an address with its port and a name per line', () => {
		expect(readPaging('239.1.1.1:5000 All rooms\n\n 239.1.1.2:5001 ')).toEqual([
			{ address: '239.1.1.1:5000', label: 'All rooms' },
			{ address: '239.1.1.2:5001', label: '' }
		]);
	});
	test.each(['192.168.1.1:5000', '239.1.1.1', '239.1.1.1:0', '239.1.1.999:5000', 'All rooms'])(
		'refuses %s',
		(line) => expect(readPaging(line)).toBeNull()
	);
});

describe('withOwnSettings', () => {
	test('a form nobody touched changes nothing', () => {
		const full: PhoneSettings = {
			...settings,
			phonebook: { url: 'https://pbx.example.com/book.xml', name: 'Fernhill', refresh_seconds: 7200 },
			firmware: { url: 'https://pbx.example.com/t54w.rom', version: '96.86.0.100' },
			syslog: { host: '192.168.1.9', port: 1514, transport: 'tcp', level: 4 },
			vlan_priority: 5,
			lldp: false,
			paging: [{ address: '239.1.1.1:5000', label: 'All rooms' }],
			key_transfer: 'attended'
		};
		expect(withOwnSettings(full, ownSettingsOf(full), ALL)).toEqual(full);
		expect(withOwnSettings(settings, ownSettingsOf(settings), ALL)).toEqual(settings);
	});
	test('a setting the model does not carry keeps what it was', () => {
		const before = { ...settings, firmware: { url: 'https://pbx.example.com/a.rom', version: '' } };
		const form = { ...ownSettingsOf(before), firmware_url: '', syslog_host: '192.168.1.9' };
		const after = withOwnSettings(before, form, ['syslog']);
		expect(after.firmware).toEqual(before.firmware);
		expect(after.syslog).toEqual({ host: '192.168.1.9', port: 514, transport: 'udp', level: 6 });
	});
});
