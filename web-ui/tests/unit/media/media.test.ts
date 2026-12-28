// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import {
	MediaSettings,
	MusicClassPage,
	MusicClassWithFiles,
	MusicDepartmentPage,
	MediaOverridePage
} from '../../../src/lib/api/media.ts';
import { Bridge, BridgeWithCode, BridgeStatus } from '../../../src/lib/api/bridges.ts';
import {
	classNameOk,
	field,
	mediaChange,
	mediaValues,
	moveCodec,
	parseICEEntry,
	profileOf,
	serverOk,
	toggleCodec,
	usageText,
	warningsFor
} from '../../../src/lib/media/media.ts';
import {
	codeLooksRight,
	exposedOk,
	hostOk,
	otherSide,
	prefixOk,
	reachLine
} from '../../../src/lib/bridges/bridges.ts';

const fixtures = path.resolve(__dirname, '../../fixtures/media');
const read = (name: string) => JSON.parse(fs.readFileSync(path.join(fixtures, name), 'utf8')).data;
const settings = v.parse(MediaSettings, read('settings.json'));

describe('media settings', () => {
	test('reads the recorded settings and makes one field per target and setting', () => {
		const values = mediaValues(settings);
		// The seed gives desk phones optional SRTP and a STUN server
		expect(values[field('desk_phone', 'codecs')]).toEqual(['g722', 'alaw', 'ulaw']);
		expect(values[field('desk_phone', 'srtp')]).toBe('optional');
		expect(values[field('web', 'tls')]).toBe('required');
		expect(values.stun_server).toBe('stun.example.net:3478');
		expect(values.turn_password).toBe('');
		expect(values.ice_hosts).toEqual([]);
		expect(profileOf(values, 'adapter')).toEqual(settings.kinds.adapter);
		const mapped = mediaValues({
			...settings,
			ice_host_candidates: [{ local: '192.168.1.10', public: '203.0.113.10', keep_local: true }]
		});
		expect(mapped.ice_hosts).toEqual(['192.168.1.10 = 203.0.113.10']);
		expect(mapped.ice_keep_local).toBe(true);
	});

	test('a save sends whole profiles of the targets that changed and leaves the rest', () => {
		const values = mediaValues(settings);
		values[field('sip', 'dtmf')] = 'info';
		values.tone_zone = 'at';
		values.turn_password = '';
		const out = mediaChange(values, [field('sip', 'dtmf'), 'tone_zone', 'turn_password']);
		expect(Object.keys(out.kinds ?? {})).toEqual(['sip']);
		expect(out.kinds?.sip?.dtmf).toBe('info');
		expect(out.kinds?.sip?.codecs).toEqual(settings.kinds.sip.codecs);
		expect(out.tone_zone).toBe('at');
		// An empty password field keeps the saved one.
		expect('turn_password' in out).toBe(false);
	});

	test('TURN transports go out in a fixed order, with the TLS address', () => {
		const values = mediaValues(settings);
		expect(values.turn_transports).toEqual(['udp', 'tcp']);
		expect(values.turn_tls_server).toBe('');
		values.turn_transports = ['tls', 'udp'];
		values.turn_tls_server = ' turn.example.net:443 ';
		const out = mediaChange(values, ['turn_transports', 'turn_tls_server']);
		expect(out.turn_transports).toEqual(['udp', 'tls']);
		expect(out.turn_tls_server).toBe('turn.example.net:443');
		expect('turn_transports' in mediaChange(values, ['tone_zone'])).toBe(false);
	});

	test('ICE address pairs read only two IPv4 addresses', () => {
		expect(parseICEEntry('192.168.1.10 = 203.0.113.10', true)).toEqual({
			local: '192.168.1.10',
			public: '203.0.113.10',
			keep_local: true
		});
		expect(parseICEEntry('192.168.1.10', false)).toBeNull();
		expect(parseICEEntry('fd00::1 = 203.0.113.10', false)).toBeNull();
		expect(parseICEEntry('192.168.1.300 = 203.0.113.10', false)).toBeNull();
		const values = mediaValues(settings);
		values.ice_hosts = ['10.0.0.5 = 198.51.100.7', 'nonsense'];
		values.ice_keep_local = false;
		expect(mediaChange(values, ['ice_hosts']).ice_host_candidates).toEqual([
			{ local: '10.0.0.5', public: '198.51.100.7', keep_local: false }
		]);
	});

	test('codecs move up and down and come and go', () => {
		expect(moveCodec(['g722', 'alaw', 'ulaw'], 'alaw', -1)).toEqual(['alaw', 'g722', 'ulaw']);
		expect(moveCodec(['g722', 'alaw'], 'g722', -1)).toEqual(['g722', 'alaw']);
		expect(moveCodec(['g722', 'alaw'], 'alaw', 1)).toEqual(['g722', 'alaw']);
		expect(toggleCodec(['g722'], 'opus', true)).toEqual(['g722', 'opus']);
		expect(toggleCodec(['g722', 'opus'], 'g722', false)).toEqual(['opus']);
	});

	test('warnings belong to the group of their target', () => {
		expect(warningsFor(settings, 'desk_phone')).toEqual([]);
		const warned = {
			...settings,
			warnings: [
				{ target: 'desk_phone', code: 'opus_desk_phones', message: 'Opus first' },
				{ target: 'adapter', code: 'adapter_fax', message: 'Fax' }
			]
		};
		expect(warningsFor(warned, 'desk_phone').map((w) => w.code)).toEqual(['opus_desk_phones']);
		expect(warningsFor(warned, 'web')).toEqual([]);
		expect(warningsFor(null, 'adapter')).toEqual([]);
	});

	test('server names take a host and a port', () => {
		expect(serverOk('')).toBe(true);
		expect(serverOk('stun.example.net:3478')).toBe(true);
		expect(serverOk('stun example')).toBe(false);
	});

	test('the recorded overrides read', () => {
		expect(v.parse(MediaOverridePage, read('overrides.json')).items[0]?.target).toBe('device');
	});
});

describe('music on hold', () => {
	test('a class says what plays it in words', () => {
		const classes = v.parse(MusicClassPage, read('classes.json')).items;
		const departments = v.parse(MusicDepartmentPage, read('departments.json')).items;
		const names = new Map(departments.map((d) => [d.department_id, d.name]));
		const labels = {
			default: 'Default',
			department: (n: string) => `Department ${n}`,
			queue: (n: string) => `Queue ${n}`,
			discord: (n: string) => `Discord channel ${n}`,
			flow: (n: string) => `Call flow ${n}`
		};
		const words = Object.fromEntries(classes.map((c) => [c.name, usageText(c, names, labels)]));
		expect(words).toEqual({
			default: ['Default'],
			'fernhill-lobby': [],
			'fernhill-sales': ['Department Sales']
		});
		expect(
			usageText(
				{ in_use: ['queue:Support: first line', 'discord_channel:Lounge', 'call_flow:Night', 'parking:3'] },
				names,
				labels
			)
		).toEqual(['Queue Support: first line', 'Discord channel Lounge', 'Call flow Night', 'parking:3']);
		const lobby = v.parse(MusicClassWithFiles, read('class.json'));
		expect(lobby.file_list.map((f) => [f.position, f.title])).toEqual([
			[1, 'Morning theme'],
			[2, 'Evening theme']
		]);
	});

	test('class names follow the server rule', () => {
		expect(classNameOk('fernhill-lobby')).toBe(true);
		expect(classNameOk('Lobby')).toBe(false);
		expect(classNameOk('class-1')).toBe(false);
		expect(classNameOk('general')).toBe(false);
	});
});

describe('bridges', () => {
	test('a bridge limited to a department does not say it reaches every number (#471)', () => {
		const names = (id: string) => ({ '3': 'Sales' })[id];
		expect(reachLine({ exposed: '', department_id: '3' }, names)).toEqual({
			key: 'bridges.reaches_department',
			values: { department: 'Sales' }
		});
		expect(reachLine({ exposed: '', department_id: '9' }, names)).toEqual({
			key: 'bridges.reaches_one_department'
		});
		expect(reachLine({ exposed: '400-499', department_id: '3' }, names)).toEqual({
			key: 'bridges.reaches',
			values: { numbers: '400-499' }
		});
		expect(reachLine({ exposed: '', department_id: null }, names)).toEqual({ key: 'bridges.reaches_all' });
	});

	test('the recorded bridges, a code and a status read', () => {
		const b = v.parse(Bridge, read('bridge.json'));
		expect(otherSide(b, 'registers here')).toBe('registers here');
		expect(otherSide({ ...b, mode: 'register', host: 'pbx-a.example.net', port: 5061 }, '')).toBe(
			'pbx-a.example.net:5061'
		);
		expect(v.parse(BridgeWithCode, { ...read('bridge.json'), pairing_code: 'npbx1-abc' }).pairing_code).toBe(
			'npbx1-abc'
		);
		// The test stack runs without Asterisk
		expect(v.parse(BridgeStatus, read('bridge-status.json'))).toMatchObject({
			asterisk: 'off',
			link: 'unknown'
		});
	});

	test('the form checks the prefix, the numbers, the host and the code', () => {
		expect(prefixOk('8')).toBe(true);
		expect(prefixOk('08')).toBe(false);
		expect(prefixOk('81234')).toBe(false);
		expect(exposedOk('200-299, 301')).toBe(true);
		expect(exposedOk('299-200')).toBe(false);
		expect(exposedOk('20-299')).toBe(false);
		expect(exposedOk('sales')).toBe(false);
		expect(hostOk('pbx-a.example.net')).toBe(true);
		expect(hostOk('127.0.0.1')).toBe(false);
		expect(codeLooksRight('npbx1-eyJtb2RlIjoicmVnaXN0ZXIifQ')).toBe(true);
		expect(codeLooksRight('hello')).toBe(false);
	});
});
