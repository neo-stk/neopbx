import { afterEach, describe, expect, test, vi } from 'vitest';

const asked = vi.hoisted(() => ({ answers: [] as boolean[], messages: [] as string[] }));
vi.mock('#lib/ui/dialogs.svelte.ts', () => ({
	confirm: async (o: { message: string }) => {
		asked.messages.push(o.message);
		return asked.answers.shift() ?? false;
	}
}));

import { askAndDelete } from '#lib/recordings/delete.ts';

const copy = { target_id: '2', target: 'NAS', file: 'recordings/a1.wav' };
const stays = {
	success: false,
	error: 'Its copy recordings/a1.wav on NAS stays.',
	code: 'recording_archive_copy_stays',
	data: { copy, leave_copy: 'NAS/recordings/a1.wav' }
};

/** The server: the copy stays unless the request names it */
function serve(): string[] {
	const left: string[] = [];
	vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
		const url = new URL(String(input), location.origin);
		if (init?.method !== 'DELETE') return Response.json({ success: true, data: { csrf_token: 'x' } });
		const leave = url.searchParams.get('leave_copy') ?? '';
		left.push(leave);
		return leave === stays.data.leave_copy
			? Response.json({ success: true, data: { copy_left: copy } })
			: Response.json(stays, { status: 502 });
	});
	return left;
}

afterEach(() => {
	vi.unstubAllGlobals();
	asked.answers = [];
	asked.messages = [];
});

describe('deleting a recording whose copy cannot be removed', () => {
	test('asks again with the copy named and sends back the one it asked about', async () => {
		const left = serve();
		asked.answers = [true, true];
		expect(await askAndDelete('a1')).toBe('deleted');
		expect(left).toEqual(['', 'NAS/recordings/a1.wav']);
		expect(asked.messages[1]).toContain(stays.error);
	});

	test('keeps it when the second answer is no', async () => {
		const left = serve();
		asked.answers = [true, false];
		expect(await askAndDelete('a1')).toBe('kept');
		expect(left).toEqual(['']);
	});
});
