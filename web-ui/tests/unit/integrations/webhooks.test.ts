// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { EventType } from '#lib/api/webhooks.ts';
import { component, type Schema } from '../helpers/openapi.ts';
import {
	GROUP_KEY,
	apiURL,
	eventsSocketURL,
	formatNetworks,
	groupEvents,
	headerLines,
	mayRedeliver,
	mcpURL,
	parseNetworks,
	prettyJSON,
	webhookState
} from '#lib/integrations/webhooks.ts';

const ev = (type: string, group: string, subscribable = true): EventType => ({
	type,
	group,
	subscribable,
	description: type,
	example: {}
});

describe('webhooks', () => {
	test('every group of the catalogue has a name, in the order the server lists them', () => {
		const group = (component('EventType').properties as Schema).group as Schema;
		expect(Object.keys(GROUP_KEY)).toEqual(group.enum);
	});

	test('a delivery whose body the server hid offers no redelivery', () => {
		expect(mayRedeliver(true, { body_hidden: false })).toBe(true);
		expect(mayRedeliver(true, { body_hidden: true })).toBe(false);
		expect(mayRedeliver(false, { body_hidden: false })).toBe(false);
	});

	test('a webhook says whether it runs, why the server paused it, or that it is off', () => {
		expect(webhookState({ enabled: true, paused_reason: '', presence_stopped: false })).toBe('running');
		expect(webhookState({ enabled: true, paused_reason: '', presence_stopped: true })).toBe(
			'presence_stopped'
		);
		expect(webhookState({ enabled: false, paused_reason: 'failures', presence_stopped: false })).toBe(
			'paused_failures'
		);
		expect(webhookState({ enabled: false, paused_reason: 'gone', presence_stopped: false })).toBe(
			'paused_gone'
		);
		expect(webhookState({ enabled: false, paused_reason: '', presence_stopped: false })).toBe('off');
	});

	test('the catalogue keeps its order in groups and can leave out the test event', () => {
		const types = [
			ev('call.started', 'calls'),
			ev('device.registration', 'devices'),
			ev('call.ended', 'calls'),
			ev('webhook.test', 'webhooks', false)
		];
		const all = groupEvents(types);
		expect(all.map((g) => g.group)).toEqual(['calls', 'devices', 'webhooks']);
		expect(all[0]?.types.map((t) => t.type)).toEqual(['call.started', 'call.ended']);
		expect(groupEvents(types, true).map((g) => g.group)).toEqual(['calls', 'devices']);
	});

	test('allowed networks read from lines and commas', () => {
		expect(parseNetworks(' 10.20.0.0/16\n\n192.168.5.10, fd00::/8 ')).toEqual([
			'10.20.0.0/16',
			'192.168.5.10',
			'fd00::/8'
		]);
		expect(formatNetworks(['10.0.0.0/8', '192.168.1.1'])).toBe('10.0.0.0/8\n192.168.1.1');
	});

	test('JSON is indented for reading and other text stays as it is', () => {
		expect(prettyJSON('{"a":1}')).toBe('{\n  "a": 1\n}');
		expect(prettyJSON('Bad Gateway')).toBe('Bad Gateway');
		expect(prettyJSON({ b: [1] })).toBe('{\n  "b": [\n    1\n  ]\n}');
	});

	test('headers are sorted lines', () => {
		expect(headerLines({ 'X-NeoPBX-Event': 'call.ended', 'Content-Type': 'application/json' })).toBe(
			'Content-Type: application/json\nX-NeoPBX-Event: call.ended'
		);
	});

	test('the API and the MCP endpoint live on the console origin', () => {
		expect(apiURL('https://pbx.example.com')).toBe('https://pbx.example.com/api');
		expect(mcpURL('https://pbx.example.com')).toBe('https://pbx.example.com/api/mcp');
	});

	test('the events socket lives on the console origin', () => {
		expect(eventsSocketURL('https://pbx.example.com')).toBe('wss://pbx.example.com/ws/api-events');
		expect(eventsSocketURL('http://localhost:3376')).toBe('ws://localhost:3376/ws/api-events');
	});
});
