/**
 * The call sheet's facts: a call that was never answered says so, and one
 * that is still up has no end, in words instead of a blank row.
 */
import fs from 'node:fs';
import path from 'node:path';
import { render, screen, cleanup, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const fixture = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../fixtures/calls/call.json'), 'utf8')
).data;
const answered = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../fixtures/calls/call-answered.json'), 'utf8')
).data;

let current: unknown = fixture;
vi.mock('../../../src/lib/api/calls.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/calls.ts')>()),
	getCall: vi.fn(async () => current)
}));

beforeEach(() =>
	setStrings('en', 'ltr', {
		calls: {
			answered_at: 'Answered',
			ended_at: 'Ended',
			not_answered: 'Not answered',
			sheet_title: '{from} to {to}'
		}
	})
);
afterEach(() => cleanup());

const names = { extension: () => '', trunk: () => '', department: () => '' };

/** The value cell next to a fact's label */
function fact(label: string): HTMLElement {
	const term = screen.getAllByText(label).find((el) => el.tagName === 'DT');
	if (!term) throw new Error(`no fact ${label}`);
	return term.nextElementSibling as HTMLElement;
}

async function show(call: unknown) {
	current = call;
	const CallSheet = (await import('../../../src/routes/(console)/supervisor/calls/CallSheet.svelte')).default;
	render(CallSheet, { props: { call: call as never, names, onclose: () => {} } });
}

test('a call nobody answered says "Not answered"', async () => {
	await show(fixture);
	expect(await within(fact('Answered')).findByText('Not answered')).toBeInTheDocument();
});

test('a call that is still up shows a dash for its end, and its answer time', async () => {
	await show({ ...answered, ended_at: null });
	expect(within(fact('Answered')).queryByText('Not answered')).toBeNull();
	expect(fact('Answered').querySelector('time')).not.toBeNull();
	expect(fact('Ended').querySelector('time')).toBeNull();
	expect(fact('Ended').textContent?.trim()).not.toBe('');
});

test('a leg that sent its quality shows the level, the reason and the worst ten seconds', async () => {
	const en = JSON.parse(
		fs.readFileSync(
			path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
			'utf8'
		)
	);
	setStrings('en', 'ltr', en);
	await show(answered);
	const level = await screen.findByTestId('leg-quality');
	expect(level).toHaveAttribute('data-level', 'fair');
	expect(level).toHaveTextContent('Fair connection: high packet loss');
	expect(fact('Worst 10 seconds')).toHaveTextContent('From 1:36: score 2.41, high packet loss');
	expect(fact('Time at each level')).toHaveTextContent('Good 62%, fair 24%, poor 14%');
	// Only the leg with a summary gets a section
	expect(screen.getAllByTestId('leg-quality')).toHaveLength(1);
});

test('a call without a summary has no quality section', async () => {
	await show(fixture);
	await screen.findByText('Not answered');
	expect(screen.queryByTestId('leg-quality')).toBeNull();
});

test('a queue call that asked the caller to agree shows its recording and queue steps in words', async () => {
	const en = JSON.parse(
		fs.readFileSync(
			path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
			'utf8'
		)
	);
	setStrings('en', 'ltr', en);
	const seg = (kind: string, result: string, from: string, to: string) => ({
		...answered.segments[0],
		kind,
		result,
		started_at: `2026-12-04T08:${from}.000Z`,
		ended_at: `2026-12-04T08:${to}.000Z`
	});
	await show({
		...answered,
		segments: [
			seg('queue', 'answered', '01:13', '01:15'),
			seg('queue_offer', 'answered', '01:15', '01:17'),
			seg('recording', 'agreed', '01:17', '01:23'),
			seg('recording', 'not_agreed', '01:17', '01:23'),
			seg('recording_paused', 'resumed', '02:00', '02:10')
		]
	});
	const list = await screen.findByRole('list', { name: 'Steps' });
	const text = list.textContent ?? '';
	for (const words of [
		'Queue',
		'Offered to an agent',
		'Recording',
		'caller agreed',
		'caller did not agree',
		'Recording paused',
		'resumed'
	]) {
		expect(text).toContain(words);
	}
	for (const raw of ['queue_offer', 'not_agreed', 'recording_paused']) {
		expect(text).not.toContain(raw);
	}
});
