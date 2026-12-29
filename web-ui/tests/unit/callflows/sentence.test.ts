/**
 * Steps as sentences with the real English strings: settings in the
 * sentence, prompts by what they say, and the words on the lines.
 */
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { FlowNode } from '../../../src/lib/api/callflows.ts';
import { portLabel } from '../../../src/lib/callflows/labels.ts';
import { sentence, saysLine, type Names } from '../../../src/lib/callflows/sentence.ts';
import { setStrings, t } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const names: Names = {
	prompt: (key) =>
		({
			'hours.closed': 'Our office is closed at the moment.',
			'ivr.option_sales': 'For sales, press {key}.'
		})[key],
	destination: (kind, id) =>
		kind === 'ring_group' && id === '1'
			? 'Support line (600)'
			: kind === 'queue' && id === '7'
				? 'Support queue (801)'
				: kind === 'call_flow' && id === '4'
					? 'Customer check (711)'
					: undefined,
	schedule: (id) => (id === '1' ? 'Head office' : undefined),
	extension: (id) => (id === '1' ? '200 Clara Fernhill' : undefined),
	weekday: (d) => ['', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][d] ?? '',
	list: (items) => items.join(', '),
	either: (items) => items.join(' or '),
	language: (code) => ({ de: 'German', en: 'English' })[code] ?? code
};

const node = (type: string, config: FlowNode['config']): FlowNode => ({
	id: 'n',
	type,
	label: '',
	x: 0,
	y: 0,
	config
});

describe('sentence', () => {
	test('shows what the caller hears during a request or lookup', () => {
		for (const kind of ['http_request', 'lookup']) {
			expect(saysLine(node(kind, {}), names, t)).toBe('');
			expect(saysLine(node(kind, { while_waiting: [{ text: 'One moment.' }] }), names, t)).toBe(
				'While waiting, say “One moment.”'
			);
		}
	});

	test('puts the settings into the sentence', () => {
		expect(sentence(node('play', { prompts: [{ prompt: 'hours.closed' }] }), names, t)).toBe(
			'Say “Our office is closed at the moment.”'
		);
		expect(
			sentence(
				node('transfer', { target: 'destination', destination: { kind: 'ring_group', id: '1' } }),
				names,
				t
			)
		).toBe('Put the call through to Support line (600)');
		expect(sentence(node('transfer', { target: 'destination', destination: null }), names, t)).toBe(
			'Put the call through (no destination chosen yet)'
		);
		expect(sentence(node('office_hours', { schedule_id: '1' }), names, t)).toBe(
			'Check the office hours: Head office'
		);
		expect(
			sentence(
				node('date_time', { times: [{ days: [1, 2, 3, 4, 5], from: '08:00', to: '18:00' }] }),
				names,
				t
			)
		).toBe('Check whether it is Mon to Fri 08:00 to 18:00');
		expect(sentence(node('input', { min_digits: 4, max_digits: 10, variable: 'order' }), names, t)).toBe(
			'Ask for 4 to 10 digits and keep them in order'
		);
		expect(sentence(node('record', { max_seconds: 120, variable: 'message' }), names, t)).toBe(
			'Record a message of up to 2 minutes and keep it in message'
		);
	});

	test('a prompt says its placeholders with their values', () => {
		expect(
			sentence(node('play', { prompts: [{ prompt: 'ivr.option_sales', vars: { key: "'1'" } }] }), names, t)
		).toBe('Say “For sales, press 1.”');
		expect(
			sentence(node('play', { prompts: [{ prompt: 'ivr.option_sales', vars: { key: 'k' } }] }), names, t)
		).toBe('Say “For sales, press k.”');
	});

	test('the queue check names the queue, and its ways say what the agents are doing', () => {
		const q = node('queue_status', { queue_id: '7' });
		expect(sentence(q, names, t)).toBe('Check the queue Support queue (801)');
		expect(sentence(node('queue_status', { queue_id: '' }), names, t)).toBe(
			'Check a queue (none chosen yet)'
		);
		expect(['available', 'busy', 'nobody'].map((p) => portLabel(q, p))).toEqual([
			'Agent free',
			'All busy',
			'Nobody logged in'
		]);
	});

	test('the agent login says what it does to which queues, and its ways whether the caller is an agent there', () => {
		const login = node('agent_login', { action: 'login', queue_id: '7' });
		expect(sentence(login, names, t)).toBe('Log the caller in to the queue Support queue (801)');
		expect(sentence(node('agent_login', { action: 'logout', queue_id: '' }), names, t)).toBe(
			'Log the caller out of all their queues'
		);
		expect(sentence(node('agent_login', { action: 'login', queue_id: '' }), names, t)).toBe(
			'Log the caller in to all their queues'
		);
		expect(sentence(node('agent_login', { action: 'logout', queue_id: '7' }), names, t)).toBe(
			'Log the caller out of the queue Support queue (801)'
		);
		expect(portLabel(login, 'done')).toBe('Done');
		expect(portLabel(login, 'not_agent')).toBe('Not an agent there');
	});

	test('the recording step says whether the call is recorded', () => {
		expect(sentence(node('record_call', { record: 'yes' }), names, t)).toBe(
			'Record the call once someone answers'
		);
		expect(sentence(node('record_call', { record: 'no' }), names, t)).toBe('Do not record the conversation');
	});

	test('the message steps say what goes where', () => {
		expect(
			sentence(node('send_sms', { to: '{{caller.number}}', text: 'Your order\nhas shipped' }), names, t)
		).toBe('SMS to the caller: Your order has shipped');
		expect(sentence(node('send_sms', { to: '+493023125017', text: 'Call us back' }), names, t)).toBe(
			'SMS to +493023125017: Call us back'
		);
		expect(sentence(node('send_sms', { to: '{{caller.number}}', text: '' }), names, t)).toBe(
			'Send an SMS (no text yet)'
		);
		const long = 'x'.repeat(100);
		expect(sentence(node('chat_post', { text: long }), names, t)).toBe(
			`Post in the team chat: ${'x'.repeat(79)}…`
		);
		expect(sentence(node('webhook_event', { event: 'order_checked', variables: [] }), names, t)).toBe(
			'Tell the webhooks order_checked'
		);
		expect(sentence(node('webhook_event', { event: '', variables: [] }), names, t)).toBe(
			'Tell the webhooks (no name yet)'
		);
	});

	test('a sub-flow names the flow it runs, and its way back reads as going back', () => {
		const sub = node('sub_flow', { flow_id: '4', inputs: ['order'], outputs: ['state'] });
		expect(sentence(sub, names, t)).toBe('Run the flow Customer check (711)');
		expect(sentence(node('sub_flow', { flow_id: '', inputs: [], outputs: [] }), names, t)).toBe(
			'Run another flow (none chosen yet)'
		);
		expect(portLabel(sub, 'done')).toBe('Came back');
		expect(portLabel(node('loop', { count: 3 }), 'done')).toBe('After the last round');
		expect(sentence(node('go_back', {}), names, t)).toBe('Go back to the flow that ran this one');
	});

	test('the tag and the name shown read in the sentence', () => {
		expect(sentence(node('tag_call', { tag: ' order line ' }), names, t)).toBe('Tag the call: order line');
		expect(sentence(node('tag_call', { tag: '' }), names, t)).toBe('Tag the call (no tag yet)');
		expect(sentence(node('show_caller_as', { name: 'VIP {{caller.name}}' }), names, t)).toBe(
			'Show the call as: VIP {{caller.name}}'
		);
	});

	test('a lookup names where it looks', () => {
		expect(sentence(node('lookup', { provider: 'phonebook', number: 'caller.number' }), names, t)).toBe(
			'Look up caller.number in the phonebook'
		);
		expect(sentence(node('lookup', { provider: 'providers', number: 'caller.number' }), names, t)).toBe(
			'Look up caller.number with the lookup providers'
		);
	});

	test('the language step names the language', () => {
		expect(sentence(node('set_language', { language: 'de' }), names, t)).toBe('Speak German from here');
	});

	test('what a step says is its second line, unless the sentence is about saying', () => {
		expect(saysLine(node('disconnect', { prompts: [{ text: 'Goodbye' }] }), names, t)).toBe('Says “Goodbye”');
		expect(saysLine(node('play', { prompts: [{ text: 'Hi' }] }), names, t)).toBe('');
	});

	test('a line says when it is taken: the key, the condition in words or its own name, never an id', () => {
		expect(portLabel(node('menu', { options: ['1'] }), '1')).toBe('Presses 1');
		expect(portLabel(node('menu', { options: ['1'] }), 'invalid')).toBe('Wrong key');
		expect(portLabel(node('input', {}), 'invalid')).toBe('Wrong entry');
		const check = (label: string, when: string) =>
			node('condition', { branches: [{ id: 'branch_2', label, when }] });
		expect(portLabel(check('', "starts_with(caller.number, '+49')"), 'branch_2')).toBe(
			"The caller's number starts with +49"
		);
		expect(portLabel(check('From Germany', 'true'), 'branch_2')).toBe('From Germany');
		expect(portLabel(check('', ''), 'branch_2')).toBe('No condition yet');
	});

	test('a branch keeps its own name when its id is the way of another component', () => {
		const stock = node('condition', {
			branches: [
				{ id: 'unavailable', label: 'Stock sold out', when: 'true' },
				{ id: 'no_answer', label: '', when: "starts_with(caller.number, '+49')" }
			]
		});
		expect(portLabel(stock, 'unavailable')).toBe('Stock sold out');
		expect(portLabel(stock, 'no_answer')).toBe("The caller's number starts with +49");
		expect(portLabel(stock, 'else')).toBe('Otherwise');
		expect(portLabel(node('discord', {}), 'unavailable')).toBe('Not reachable');
	});
});
