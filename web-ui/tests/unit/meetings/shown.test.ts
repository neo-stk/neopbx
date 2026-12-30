/**
 * What a meeting looks at together: the lines each browser shows stay the
 * server's, whatever comes first, and the drawing helpers.
 */
import { expect, test, vi } from 'vitest';
import type { Shown, ShownAnswer, Stroke } from '../../../src/lib/api/meetings.ts';
import { isNews, pathOf, pointAt, strokeAt, wayTo } from '../../../src/lib/meetings/drawing.ts';
import { SharedView, type ShownDeps } from '../../../src/lib/meetings/shown.svelte.ts';

const shape = { color: 1, width: 0, points: [0, 0, 1000, 1000] };
const line = (id: string, mine = false): Stroke => ({ id, mine, ...shape });
const board = (strokes: Stroke[] = [], more: Partial<Shown> = {}): ShownAnswer => ({
	pdf: true,
	shown: {
		id: '7',
		kind: 'board',
		name: '',
		pages: 1,
		page: 1,
		may_turn: true,
		may_draw: true,
		strokes,
		...more
	}
});
/** A server's answer the test gives when it wants */
function later<T>() {
	let give: (v: T) => void = () => undefined;
	let refuse: (err: Error) => void = () => undefined;
	const answer = new Promise<T>((a, b) => ((give = a), (refuse = b)));
	return { answer, give, refuse };
}
const deps = (over: Partial<ShownDeps> = {}): ShownDeps => ({
	read: async () => board(),
	board: async () => board(),
	file: async () => board(),
	end: async () => ({ pdf: true, shown: null }),
	turn: async () => board(),
	draw: async () => line('9', true),
	erase: async () => board(),
	picture: async () => new Blob(),
	...over
});
const ids = (view: SharedView) => view.now?.strokes.map((s) => s.id);

test('a line of one’s own shows once, whether the room or the answer brings it first', async () => {
	for (const roomFirst of [true, false]) {
		const drawn = later<Stroke>();
		const view = new SharedView(deps({ draw: () => drawn.answer }));
		await view.refresh();
		const done = view.draw(shape);
		expect(view.now?.strokes).toHaveLength(1);
		const say = () => view.update({ kind: 'stroke', shown: '7', page: 1, stroke: line('9') });
		if (roomFirst) say();
		drawn.give(line('9', true));
		await done;
		if (!roomFirst) say();
		expect(view.now?.strokes).toEqual([line('9', true)]);
	}
});

test('a line the server refuses goes again', async () => {
	const view = new SharedView(deps({ draw: async () => Promise.reject(new Error('no room')) }));
	await view.refresh();
	await expect(view.draw(shape)).rejects.toThrow('no room');
	expect(ids(view)).toEqual([]);
});

test('a line drawn while the page is read is not lost', async () => {
	const first = later<ShownAnswer>();
	const read = vi.fn<ShownDeps['read']>().mockResolvedValueOnce(board()).mockReturnValueOnce(first.answer);
	const view = new SharedView(deps({ read }));
	await view.refresh();
	const reading = view.refresh();
	view.update({ kind: 'stroke', shown: '7', page: 1, stroke: line('9') });
	// The answer is from before the line; the next one has it
	read.mockResolvedValueOnce(board([line('9')]));
	first.give(board());
	await reading;
	expect(ids(view)).toEqual(['9']);
	expect(read).toHaveBeenCalledTimes(3);
});

test('an answer that is older than what the room said is read again', async () => {
	const erased = later<ShownAnswer>();
	const read = vi.fn<ShownDeps['read']>().mockResolvedValue(board([line('1', true), line('2')]));
	const view = new SharedView(deps({ read, erase: () => erased.answer }));
	await view.refresh();
	const done = view.erase(line('1', true));
	expect(ids(view)).toEqual(['2']);
	view.update({ kind: 'stroke', shown: '7', page: 1, stroke: line('3') });
	read.mockResolvedValue(board([line('2'), line('3')]));
	erased.give(board([line('2')]));
	await done;
	await vi.waitFor(() => expect(ids(view)).toEqual(['2', '3']));
});

test('nobody takes off a line that is not theirs, unless they show it', async () => {
	const erase = vi.fn(async () => board([line('1')], { may_turn: false }));
	const view = new SharedView(deps({ read: async () => board([line('1')], { may_turn: false }), erase }));
	await view.refresh();
	await view.erase(line('1'));
	expect(ids(view)).toEqual(['1']);
	expect(erase).not.toHaveBeenCalled();
});

test('undo takes off one’s own last line', async () => {
	const erase = vi.fn(async () => board());
	const view = new SharedView(
		deps({ read: async () => board([line('1', true), line('2', true), line('3')]), erase })
	);
	await view.refresh();
	await view.undo();
	expect(erase).toHaveBeenCalledWith('7', '2');
});

test('undo right after drawing takes off the line once the server has it', async () => {
	const drawn = later<Stroke>();
	const erase = vi.fn(async () => board());
	const view = new SharedView(deps({ draw: () => drawn.answer, erase }));
	await view.refresh();
	const drawing = view.draw(shape);
	const undone = view.undo();
	expect(ids(view)).toEqual([]);
	expect(erase).not.toHaveBeenCalled();
	drawn.give(line('9', true));
	await Promise.all([drawing, undone]);
	expect(erase).toHaveBeenCalledWith('7', '9');
	expect(ids(view)).toEqual([]);
});

test('where the pointer is, in the page’s own measure', () => {
	const page = { left: 100, top: 50, width: 500 };
	expect(pointAt(page, 350, 100)).toEqual([5000, 1000]);
	expect(pointAt(page, -9000, 50)).toEqual([-1000, 0]);
	expect(isNews([100, 100], 105, 105)).toBe(false);
	expect(isNews([100, 100], 130, 100)).toBe(true);
	expect(isNews([], 1, 1)).toBe(true);
});

test('a line is a dot, straight or rounded, and is found where it runs', () => {
	expect(pathOf([5, 6])).toBe('M5 6L5 6');
	expect(pathOf([0, 0, 10, 0])).toBe('M0 0L10 0');
	expect(pathOf([0, 0, 10, 0, 20, 20])).toBe('M0 0Q10 0 15 10L20 20');
	const long = { ...line('1'), points: [0, 0, 8000, 0] };
	const over = { ...line('2'), points: [4000, 0, 4000, 4000] };
	expect(strokeAt([long, over], 4000, 20)?.id).toBe('2');
	expect(strokeAt([long, over], 2000, 60)?.id).toBe('1');
	expect(strokeAt([long, over], 2000, 900)).toBeUndefined();
});

test('a quick stroke of the eraser misses no line on its way', () => {
	const thin = { ...line('1'), width: 0, points: [0, 5000, 8000, 5000] };
	const way = wayTo([4000, 100], [4000, 9900]);
	expect(way.at(-1)).toEqual([4000, 9900]);
	expect(way.some(([x, y]) => strokeAt([thin], x, y))).toBe(true);
});
