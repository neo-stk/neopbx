/** The page's address for tests that go from one conversation to the next: $app/state and $app/navigation. */
class Page {
	url = $state.raw(new URL('http://localhost/chat'));
}
export const page = new Page();
export async function goto(to: string): Promise<void> {
	// Replaced whole, never changed in place
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	page.url = new URL(to, page.url);
}
