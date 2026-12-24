// @vitest-environment node
/**
 * Settings › General and › Network: the page's values from the server's
 * answers (the recorded fixtures) and only the changed fields back.
 */
import { expect, test } from 'vitest';
import type { GeneralSettings, NetworkSettings } from '../../../src/lib/api/settings.ts';
import {
	accountChange,
	cidrOk,
	generalChange,
	generalValues,
	needsRestart,
	networkChange,
	networkValues,
	portOk
} from '../../../src/lib/settings/tabs/server-values.ts';
import general from '../../fixtures/settings/general.json';
import network from '../../fixtures/settings/network.json';

test('the general values from the answer, and only what changed back, trimmed', () => {
	const v = generalValues(general.data as GeneralSettings, true);
	expect(v).toEqual({
		multi_company: true,
		server_name: 'Fernhill IT head office',
		default_language: 'en',
		time_zone: 'Europe/Berlin',
		default_formats: 'de-DE',
		default_clock: ''
	});
	expect(generalChange({ ...v, server_name: ' Branch ' }, ['server_name', 'multi_company'])).toEqual({
		server_name: 'Branch'
	});
	expect(generalChange(v, ['multi_company'])).toBeNull();
});

test('the network values, and the request names only the changed fields', () => {
	const v = networkValues(network.data as NetworkSettings);
	expect(v.local_networks).toEqual(['192.168.10.0/24', '10.20.0.0/16']);
	v.local_networks.push(' 172.16.0.0/12 ', '');
	expect(networkChange({ ...v, sip_port: 5070 }, ['sip_port', 'local_networks'])).toEqual({
		sip_port: 5070,
		local_networks: ['192.168.10.0/24', '10.20.0.0/16', '172.16.0.0/12']
	});
	expect(networkChange({ ...v, sip_ipv6: 'on' }, ['sip_ipv6'])).toEqual({ sip_ipv6: 'on' });
	expect(networkChange(v, [])).toEqual({});
});

test('which changes need a restart of Asterisk', () => {
	expect(needsRestart(['sip_port'])).toBe(true);
	// A reload takes the NAT settings (#2980)
	expect(needsRestart(['external_address', 'local_networks'])).toBe(false);
	expect(needsRestart(['sip_ipv6'])).toBe(true);
	expect(needsRestart(['rtp_port_start', 'rtp_port_end'])).toBe(false);
});

test('ports and networks', () => {
	// Asterisk cannot listen below 1024 (#218)
	expect([portOk(1023), portOk(1024)]).toEqual([false, true]);
	expect([portOk(1), portOk(65535), portOk(0), portOk(65536), portOk(5060.5), portOk('x')]).toEqual([
		false,
		true,
		false,
		false,
		false,
		false
	]);
	expect(['192.168.1.0/24', '10.0.0.0/8', 'fd00::/8'].every(cidrOk)).toBe(true);
	expect(['192.168.1.0', '300.1.1.1/24', '10.0.0.0/33', 'office', 'fd00::/129'].some(cidrOk)).toBe(false);
});

test('the account settings send only what changed, the token switch too', () => {
	const v = {
		public_url: ' https://pbx.example.org ',
		multi_company: false,
		api_tokens_change_sign_in: true
	};
	expect(accountChange(v, ['api_tokens_change_sign_in'])).toEqual({ api_tokens_change_sign_in: true });
	expect(accountChange({ ...v, api_tokens_change_sign_in: false }, ['api_tokens_change_sign_in'])).toEqual({
		api_tokens_change_sign_in: false
	});
	expect(accountChange(v, ['public_url', 'server_name'])).toEqual({ public_url: 'https://pbx.example.org' });
	expect(accountChange(v, ['server_name'])).toBeNull();
});
