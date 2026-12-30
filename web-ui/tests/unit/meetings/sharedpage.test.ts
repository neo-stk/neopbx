/** The tools on the page a meeting looks at together (SharedPage.svelte) */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ShownAnswer } from '../../../src/lib/api/meetings.ts';
import SharedPage from '../../../src/lib/meetings/SharedPage.svelte';
import { SharedView } from '../../../src/lib/meetings/shown.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

afterEach(cleanup);

/** A view of a whiteboard that this person shows, or somebody else */
async function board(mine: boolean): Promise<SharedView> {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	const answer: ShownAnswer = {
		pdf: true,
		shown: {
			id: '7',
			kind: 'board',
			name: '',
			pages: 1,
			page: 1,
			may_turn: mine,
			may_draw: true,
			strokes: []
		}
	};
	const same = async () => answer;
	const view = new SharedView({
		read: same,
		board: same,
		file: same,
		end: same,
		turn: same,
		erase: same,
		draw: async () => Promise.reject(new Error('not drawn here')),
		picture: async () => new Blob()
	});
	await view.refresh();
	return view;
}

test('the eraser stays on while others draw', async () => {
	const view = await board(false);
	render(SharedPage, { view });
	const eraser = await screen.findByRole('button', { name: en.meet.erase });
	await fireEvent.click(eraser);
	const stroke = { id: '9', mine: false, color: 0, width: 0, points: [0, 0, 100, 100] };
	view.update({ kind: 'stroke', shown: '7', page: 1, stroke });
	await expect.poll(() => document.querySelectorAll('.lines path').length).toBe(1);
	expect(eraser.getAttribute('aria-pressed')).toBe('true');
});

test('whoever shows something during a recording reads that it is not in it', async () => {
	const said = () => screen.queryByText(en.meet.show_not_recorded) !== null;
	const { rerender } = render(SharedPage, { view: await board(true), recorded: false });
	expect(said()).toBe(false);
	await rerender({ recorded: true });
	expect(said()).toBe(true);
	await rerender({ view: await board(false) });
	expect(said()).toBe(false);
});
