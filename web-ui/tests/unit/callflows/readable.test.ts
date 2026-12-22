/**
 * Sentences a person reads without the expression language (#1015): names
 * stand apart from the sentence, templates read as words.
 */
import { beforeEach, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { FlowNode } from '../../../src/lib/api/callflows.ts';
import { readable, sentence, type Names } from '../../../src/lib/callflows/sentence.ts';
import { setStrings, t } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const names: Names = {
	prompt: () => undefined,
	destination: () => undefined,
	schedule: (id) => (id === '1' ? 'Head office' : undefined),
	extension: () => undefined,
	weekday: (d) => String(d),
	list: (items) => items.join(', '),
	either: (items) => items.join(' or '),
	language: (code) => code
};

const node = (type: string, config: FlowNode['config']): FlowNode => ({
	id: 'n',
	type,
	label: '',
	x: 0,
	y: 0,
	config
});

test('a name stands apart from its sentence', () => {
	expect(sentence(node('office_hours', { schedule_id: '1' }), names, t)).toBe(
		'Check the office hours: Head office'
	);
});

test('templates read as words', () => {
	expect(
		sentence(
			node('email', {
				to: 'office@fernhill.example',
				subject: 'Message from {{caller.number}} about {{ order }}',
				body: ''
			}),
			names,
			t
		)
	).toBe("Mail office@fernhill.example: Message from the caller's number about order");
	expect(readable('{{caller.name}} called {{call.did}}', t)).toBe(
		"the caller's name called the number dialled"
	);
});

test('messages read as words too', () => {
	const sms = sentence(
		node('send_sms', { to: '+493023125456', text: 'Call back {{caller.number}}' }),
		names,
		t
	);
	expect(sms).toContain("Call back the caller's number");
	expect(sms).not.toContain('{{');
	const chat = sentence(node('chat_post', { text: '{{caller.name}} waits' }), names, t);
	expect(chat).toContain("the caller's name waits");
});
