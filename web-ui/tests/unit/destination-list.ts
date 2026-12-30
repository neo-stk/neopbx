import { fireEvent, screen } from '@testing-library/svelte';
import { vi } from 'vitest';
import type { DestinationOption } from '../../src/lib/api/trunks.ts';

export const place = (kind: string, id: string, number: string, name: string): DestinationOption => ({
	kind,
	id,
	number,
	name,
	department_id: '1'
});

/** Answers the lists of destinations as the server does: by kind, reference and search, a page at a time */
export function serveDestinations(all: readonly DestinationOption[]): string[] {
	const asked: string[] = [];
	vi.stubGlobal('fetch', (path: string) => {
		asked.push(path);
		const q = new URL(path, 'https://pbx.test').searchParams;
		const [kinds, refs, word] = [q.getAll('kind'), q.getAll('ref'), (q.get('q') ?? '').toLowerCase()];
		const [limit, offset] = [Number(q.get('limit')), Number(q.get('offset'))];
		const fits = all.filter(
			(o) =>
				(!kinds.length || kinds.includes(o.kind)) &&
				(!refs.length || refs.includes(`${o.kind}:${o.id}`)) &&
				`${o.number} ${o.name}`.toLowerCase().includes(word)
		);
		const data = { items: fits.slice(offset, offset + limit), total: fits.length, limit, offset };
		return Promise.resolve(
			new Response(JSON.stringify({ success: true, data }), {
				headers: { 'Content-Type': 'application/json' }
			})
		);
	});
	return asked;
}

/** Opens a picker and reads what it offers */
export async function offered(field: HTMLElement): Promise<(string | null)[]> {
	await fireEvent.click(field);
	await screen.findAllByRole('option', { hidden: false });
	return vi.waitFor(() => {
		const list = document.getElementById(field.getAttribute('aria-controls') ?? '');
		const options = [...(list?.querySelectorAll('[role="option"]') ?? [])].map((o) =>
			(o.textContent ?? '').trim()
		);
		if (!options.length) throw new Error('no options yet');
		return options;
	});
}

export async function choose(field: HTMLElement, name: string): Promise<void> {
	await offered(field);
	await fireEvent.click(screen.getByRole('option', { name }));
}
