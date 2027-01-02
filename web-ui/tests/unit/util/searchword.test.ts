/**
 * The search field of a list and the word in the address (searchWord): a
 * letter typed while the page still goes to the word before stays, and Back
 * changes the field.
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import SearchWordHost from './SearchWordHost.svelte';

const nav = vi.hoisted(() => ({ before: (_: unknown): void => undefined }));
vi.mock('$app/navigation', () => ({ beforeNavigate: (fn: (n: unknown) => void) => (nav.before = fn) }));
vi.mock('$app/state', () => ({ page: { url: new URL('https://pbx.example/admin/people') } }));

const send = vi.fn();
const field = () => screen.getByRole<HTMLInputElement>('textbox', { name: 'Search' });
const type = (value: string) => fireEvent.input(field(), { target: { value } });
const wait = () => vi.advanceTimersByTimeAsync(300);

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
	vi.useRealTimers();
	send.mockClear();
});

test('a letter typed while the page goes to the word before stays and is sent', async () => {
	const { rerender } = render(SearchWordHost, { address: '', send });
	await type('ab');
	await wait();
	expect(send).toHaveBeenLastCalledWith('ab');
	await type('abc');
	await rerender({ address: 'ab' });
	expect(field().value).toBe('abc');
	await wait();
	expect(send).toHaveBeenLastCalledWith('abc');
	// Also when the page only now gets to an older word
	await type('abcd');
	await wait();
	await rerender({ address: 'abc' });
	expect(field().value).toBe('abcd');
	expect(send).toHaveBeenCalledTimes(3);
});

test('a field emptied while the page goes to its word empties the list too', async () => {
	const { rerender } = render(SearchWordHost, { address: '', send });
	await type('ab');
	await wait();
	await type('');
	await rerender({ address: 'ab' });
	await wait();
	expect(field().value).toBe('');
	expect(send).toHaveBeenLastCalledWith('');
});

test('Back puts the word of the address into the field and sends nothing', async () => {
	const { rerender } = render(SearchWordHost, { address: '', send });
	await type('ab');
	await wait();
	await rerender({ address: 'ab' });
	send.mockClear();
	await rerender({ address: '' });
	expect(field().value).toBe('');
	await rerender({ address: 'ab' });
	expect(field().value).toBe('ab');
	await wait();
	expect(send).not.toHaveBeenCalled();
});

test('a row opened right after typing is not left again', async () => {
	render(SearchWordHost, { address: '', send });
	await type('ab');
	nav.before({ to: { url: new URL('https://pbx.example/admin/people/7') } });
	await wait();
	expect(send).not.toHaveBeenCalled();
});
