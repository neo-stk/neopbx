/**
 * Recent shows a colleague's picture with the call's arrow on its corner
 * (#1102); everyone else, and a colleague until the picture has loaded,
 * keeps the plain arrow.
 */
import { fireEvent, render } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import RecentMark from '../../../src/lib/caller/RecentMark.svelte';
import { avatarDirectory, resetAvatarDirectory } from '../../../src/lib/state/avatars.svelte.ts';

vi.mock('#lib/api/client.ts', async (original) => ({
	...(await original<typeof import('#lib/api/client.ts')>()),
	api: vi.fn(() => new Promise(() => {}))
}));

afterEach(() => resetAvatarDirectory());

test("a colleague's picture shows with the arrow on its corner once loaded", async () => {
	avatarDirectory.numbers.set('201', '7');
	avatarDirectory.versions.set('7', 'v2');
	const { container } = render(RecentMark, { kind: 'missed', number: '201' });
	const img = container.querySelector('img');
	expect(img?.getAttribute('src')).toBe('/api/users/7/avatar?v=v2&size=small');
	expect(container.querySelector('.corner')).toBeNull();
	await fireEvent.load(img!);
	expect(container.querySelector('.np-recent-mark.shown')).not.toBeNull();
	expect(container.querySelector('.corner')).not.toBeNull();
});

test('someone without a picture, or outside, keeps the arrow', () => {
	const none = render(RecentMark, { kind: 'incoming', number: '202' });
	expect(none.container.querySelector('img')).toBeNull();
	const outside = render(RecentMark, { kind: 'outgoing', number: '' });
	expect(outside.container.querySelector('img')).toBeNull();
	expect(outside.container.querySelector('.np-recent-mark')).not.toBeNull();
});
