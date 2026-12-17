/**
 * A queue's intro and comfort prompts are picked from the catalogue's
 * prompts by what they say (#2301).
 */
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { Prompt } from '../../../src/lib/callflows/names.ts';
import PromptOrder from '../../../src/lib/media/PromptOrder.svelte';
import { queuePromptChoices } from '../../../src/lib/media/prompts.ts';

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));
afterEach(() => cleanup());

const prompt = (key: string, group: string, text: string, vars: string[] = []): Prompt => ({
	key,
	group,
	texts: [{ form: '', text }],
	vars: vars.map((name) => ({ name }))
});
const PROMPTS = [
	prompt('queue.welcome', 'queue', 'Welcome to our queue.'),
	prompt('queue.still_busy', 'queue', 'All agents are still busy.'),
	prompt('queue.position', 'queue', 'You are caller {position}.', ['position']),
	prompt('general.thanks', 'general', 'Thank you for waiting.'),
	prompt('say.one', 'say', 'one')
];

describe('the prompts a queue can play', () => {
	test('those of the queue and general groups without placeholders, by what they say', () => {
		expect(queuePromptChoices(PROMPTS, [])).toEqual([
			{ value: 'queue.still_busy', label: 'All agents are still busy.' },
			{ value: 'general.thanks', label: 'Thank you for waiting.' },
			{ value: 'queue.welcome', label: 'Welcome to our queue.' }
		]);
	});

	test('keep a prompt the queue plays already that is none of them', () => {
		expect(queuePromptChoices(PROMPTS, ['custom.hello', '']).map((c) => c.value)).toContain('custom.hello');
	});
});

describe('the comfort prompts in order', () => {
	const choices = queuePromptChoices(PROMPTS, []);

	test('show the others at once while none is chosen', () => {
		render(PromptOrder, { props: { id: 'comfort', value: [], choices, onchange: vi.fn() } });
		expect(screen.getByRole('list', { name: 'More prompts' })).toBeInTheDocument();
	});

	test('list the chosen ones first and add another at the end', async () => {
		const onchange = vi.fn();
		render(PromptOrder, { props: { id: 'comfort', value: ['general.thanks'], choices, onchange } });
		const chosen = screen.getByRole('list', { name: 'Comfort prompts in order' });
		expect(within(chosen).getByRole('checkbox', { name: 'Thank you for waiting.' })).toBeChecked();
		// The others wait behind Add a prompt while one is chosen
		expect(screen.queryByRole('list', { name: 'More prompts' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Add a prompt' }));
		const more = screen.getByRole('list', { name: 'More prompts' });
		await fireEvent.click(within(more).getByRole('checkbox', { name: 'All agents are still busy.' }));
		expect(onchange).toHaveBeenLastCalledWith(['general.thanks', 'queue.still_busy']);
	});

	test('move one up and take one out', async () => {
		const onchange = vi.fn();
		render(PromptOrder, {
			props: { id: 'comfort', value: ['general.thanks', 'queue.welcome'], choices, onchange }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Move Welcome to our queue. up' }));
		expect(onchange).toHaveBeenLastCalledWith(['queue.welcome', 'general.thanks']);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Thank you for waiting.' }));
		expect(onchange).toHaveBeenLastCalledWith(['queue.welcome']);
	});
});
