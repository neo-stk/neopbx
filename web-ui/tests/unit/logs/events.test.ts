// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { formatPrefs } from '#lib/i18n/prefs.svelte.ts';
import { eventQuery, eventsViewFromParams, eventsViewSearch, levelTone } from '#lib/logs/events.ts';

describe('the event log view', () => {
	it('reads known levels and sources only', () => {
		const v = eventsViewFromParams(
			new URLSearchParams('level=fatal&source=trunk&search=%20main%20&from=2026-12-01&page=2')
		);
		expect(v).toEqual({ level: '', source: 'trunk', search: 'main', from: '2026-12-01', to: '', page: 2 });
		expect(eventsViewSearch(v)).toBe('?source=trunk&search=main&from=2026-12-01&page=2');
	});

	it('asks for whole days in the time zone of the reader', () => {
		formatPrefs.timeZone = 'Europe/Berlin';
		const q = eventQuery({
			level: 'error',
			source: '',
			search: '',
			from: '2026-12-01',
			to: '2026-12-01',
			page: 1
		});
		expect(q).toEqual({ level: 'error', from: '2026-11-30T23:00:00.000Z', to: '2026-12-01T23:00:00.000Z' });
	});

	it('gives each level its tone', () => {
		expect(levelTone('error')).toBe('danger');
		expect(levelTone('warning')).toBe('warning');
		expect(levelTone('info')).toBe('neutral');
	});
});
