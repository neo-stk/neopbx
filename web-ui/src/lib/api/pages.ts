/**
 * Every item of a list route, page after page: the server caps a page at
 * 500, and a page that showed only the first 500 would leave the rest out
 * without saying so (#378).
 */

export const PAGE_LIMIT = 500;

export async function allItems<T>(
	fetchPage: (limit: number, offset: number) => Promise<{ items: T[]; total: number }>
): Promise<T[]> {
	const out: T[] = [];
	for (;;) {
		const page = await fetchPage(PAGE_LIMIT, out.length);
		out.push(...page.items);
		// A short page is the last, also from a server that ignores the offset
		if (page.items.length < PAGE_LIMIT || out.length >= page.total) return out;
	}
}
