// @vitest-environment node
/**
 * What the live chat pages decide without a browser: the sites a widget
 * answers, the form and the changes the widget sheet sends, a visitor's
 * state and the short name of a browser.
 */
import { describe, expect, test } from 'vitest';
import type { Visitor, Widget } from '../../../src/lib/api/livechat.ts';
import {
	DEFAULT_LIMITS,
	bodyOf,
	changesOf,
	cleanTexts,
	formFromWidget,
	limitValue,
	offerCallValue,
	originLooksRight,
	originsFromText,
	visitorFilesValue,
	visitorState
} from '../../../src/lib/livechat/widgets.ts';

const widget: Widget = {
	id: '4',
	department_id: '1',
	name: 'Website',
	public_key: 'pk',
	enabled: true,
	destination: { kind: 'queue', id: '2' },
	call_enabled: false,
	call_destination: null,
	schedule_id: '',
	language: '',
	allowed_origins: ['https://www.fernhill.example'],
	look: {
		color: '#1f5fbf',
		position: 'end',
		style: 'bubble',
		theme: 'auto',
		show_on_mobile: true,
		agent_display: 'real',
		agent_name: '',
		agent_picture: 'agreed',
		font: 'system',
		animation: 'none'
	},
	icon_version: null,
	texts: { de: { title: 'Hallo', greeting_online: '', greeting_offline: '', privacy_notice: '' } },
	prechat: { name: 'optional', email: 'optional', phone: 'off' },
	offline_form: true,
	offline_mail_to: '',
	ratings_enabled: true,
	transcript_enabled: true,
	challenge: 'proof_of_work',
	limits: { ...DEFAULT_LIMITS },
	visitor_files_mb_per_day: 200,
	offer_call_after_seconds: 0,
	created_at: '2026-12-06T10:00:00.000Z',
	updated_at: '2026-12-06T10:00:00.000Z'
};

describe('sites', () => {
	test('one per line, by commas or spaces, without a trailing slash and without repeats', () => {
		expect(
			originsFromText('https://a.example/\nhttps://b.example, https://a.example  http://localhost:5173')
		).toEqual(['https://a.example', 'https://b.example', 'http://localhost:5173']);
		expect(originsFromText('  \n ')).toEqual([]);
	});

	test('https sites, and http only for this machine', () => {
		expect(originLooksRight('https://www.fernhill.example')).toBe(true);
		expect(originLooksRight('https://www.fernhill.example:8443')).toBe(true);
		expect(originLooksRight('http://localhost:5173')).toBe(true);
		expect(originLooksRight('http://www.fernhill.example')).toBe(false);
		expect(originLooksRight('https://www.fernhill.example/contact')).toBe(false);
		expect(originLooksRight('https://*.fernhill.example')).toBe(false);
		expect(originLooksRight('https://user@fernhill.example')).toBe(false);
		expect(originLooksRight('www.fernhill.example')).toBe(false);
	});
});

describe('limits', () => {
	test('whole numbers within the bounds the server checks', () => {
		expect(limitValue('messages_per_minute', '20')).toBe(20);
		expect(limitValue('messages_per_minute', ' 60 ')).toBe(60);
		expect(limitValue('messages_per_minute', '61')).toBeNull();
		expect(limitValue('messages_per_minute', '0')).toBeNull();
		expect(limitValue('max_call_seconds', '59')).toBeNull();
		expect(limitValue('calls_per_hour', '2.5')).toBeNull();
		expect(limitValue('calls_per_hour', '')).toBeNull();
		expect(limitValue('chats_per_day', '1000')).toBe(1000);
		expect(limitValue('chats_per_day', '1001')).toBeNull();
		expect(limitValue('widget_chats_per_day', '10000')).toBe(10000);
		expect(limitValue('widget_chats_per_day', '0')).toBeNull();
	});
});

describe('files from visitors', () => {
	test('whole MB from 0, which takes no files, to 10000', () => {
		expect(visitorFilesValue('0')).toBe(0);
		expect(visitorFilesValue(' 10000 ')).toBe(10000);
		expect(visitorFilesValue('10001')).toBeNull();
		expect(visitorFilesValue('-1')).toBeNull();
		expect(visitorFilesValue('1.5')).toBeNull();
		expect(visitorFilesValue('')).toBeNull();
	});

	test('a new widget takes 200 MB a day, and a change sends the new number', () => {
		expect(formFromWidget(null, '3', 'de').visitor_files).toBe('200');
		const f = formFromWidget(widget, '1', 'en');
		f.visitor_files = '0';
		expect(changesOf(widget, f)).toEqual({ visitor_files_mb_per_day: 0 });
	});
});

describe('the offer of a call', () => {
	test('0, which offers none, or whole seconds from 30 to 1800', () => {
		expect(offerCallValue('0')).toBe(0);
		expect(offerCallValue(' 30 ')).toBe(30);
		expect(offerCallValue('1800')).toBe(1800);
		expect(offerCallValue('29')).toBeNull();
		expect(offerCallValue('1801')).toBeNull();
		expect(offerCallValue('-30')).toBeNull();
		expect(offerCallValue('90.5')).toBeNull();
		expect(offerCallValue('')).toBeNull();
	});

	test('unchanged limits in the server’s order stay out, and only a limit changed sends only limits', () => {
		// The server writes the limits in its own order, not the sheet's
		const limits = Object.fromEntries(Object.entries(DEFAULT_LIMITS).reverse()) as typeof DEFAULT_LIMITS;
		const served = { ...widget, limits };
		const f = formFromWidget(served, '1', 'en');
		expect(changesOf(served, f)).toEqual({});
		f.limits.chats_per_day = '9';
		expect(changesOf(served, f)).toEqual({ limits: { ...DEFAULT_LIMITS, chats_per_day: 9 } });
	});

	test('a new widget offers none; with calls on a change sends the seconds, and calls turned off take it along', () => {
		expect(formFromWidget(null, '3', 'de').offer_call).toBe('0');
		const f = formFromWidget(widget, '1', 'en');
		f.offer_call = '90';
		expect(changesOf(widget, f)).toEqual({});
		f.call_enabled = true;
		f.call_destination = { kind: 'queue', id: '2' };
		expect(changesOf(widget, f)).toEqual({
			call_enabled: true,
			call_destination: { kind: 'queue', id: '2' },
			offer_call_after_seconds: 90
		});
		const on = {
			...widget,
			call_enabled: true,
			call_destination: { kind: 'queue', id: '2' },
			offer_call_after_seconds: 90
		};
		const g = formFromWidget(on, '1', 'en');
		expect(g.offer_call).toBe('90');
		g.call_enabled = false;
		expect(changesOf(on, g)).toEqual({ call_enabled: false, offer_call_after_seconds: 0 });
	});
});

describe('the widget sheet', () => {
	test('a new widget starts with the defaults and the console language for its texts', () => {
		const f = formFromWidget(null, '3', 'de');
		expect(f.department_id).toBe('3');
		expect(f.texts_language).toBe('de');
		expect(f.challenge).toBe('proof_of_work');
		expect(f.limits.calls_per_hour).toBe(String(DEFAULT_LIMITS.calls_per_hour));
		expect(bodyOf({ ...f, name: ' Shop ' }).name).toBe('Shop');
	});

	test('texts of a language that are all empty are not sent', () => {
		expect(
			cleanTexts({
				de: { title: ' Hallo ', greeting_online: '', greeting_offline: '', privacy_notice: '' },
				fr: { title: ' ', greeting_online: '', greeting_offline: '', privacy_notice: '' }
			})
		).toEqual({ de: { title: 'Hallo', greeting_online: '', greeting_offline: '', privacy_notice: '' } });
	});

	test('a change sends only what differs from the widget', () => {
		const f = formFromWidget(widget, '1', 'en');
		expect(changesOf(widget, f)).toEqual({});
		f.origins = 'https://www.fernhill.example\nhttps://shop.fernhill.example';
		f.limits.calls_per_hour = '5';
		f.texts.en = { title: '', greeting_online: '', greeting_offline: '', privacy_notice: '' };
		expect(changesOf(widget, f)).toEqual({
			allowed_origins: ['https://www.fernhill.example', 'https://shop.fernhill.example'],
			limits: { ...DEFAULT_LIMITS, calls_per_hour: 5 }
		});
	});
});

describe('visitors', () => {
	const v = { offline: false, ended_at: null, active: true } as unknown as Visitor;
	test('a visitor is on the site, gone, ended, or left a message', () => {
		expect(visitorState(v)).toBe('active');
		expect(visitorState({ ...v, active: false })).toBe('away');
		expect(visitorState({ ...v, ended_at: '2026-12-06T10:00:00.000Z' })).toBe('ended');
		expect(visitorState({ ...v, offline: true, ended_at: '2026-12-06T10:00:00.000Z' })).toBe('offline');
	});
});
