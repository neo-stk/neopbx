/**
 * Puts routes.json next to the build's index.html: every page of the app with
 * the pattern SvelteKit matches its path against (groups left out, [param],
 * [[optional]] and [...rest] as SvelteKit reads them). The server answers an
 * address that matches none of them with status 404, and the app shows its
 * not-found page there. It also takes out what the build keeps only compressed.
 */
import fs from 'node:fs';
import path from 'node:path';
import type { Adapter, Builder } from '@sveltejs/kit';

export interface RouteEntry {
	/** The route's folder under src/routes, e.g. "/(console)/extensions/[id]" */
	id: string;
	/** RegExp source matched against the decoded path without the base */
	pattern: string;
}

export function routeEntries(routes: Builder['routes']): RouteEntry[] {
	return routes.map((r) => ({ id: r.id, pattern: r.pattern.source }));
}

/**
 * Leaves of each file of 1 MB and more that compresses, as WebAssembly does,
 * only the .gz: the server unpacks it for a browser that cannot take that.
 */
export function onlyPacked(dir: string, least = 1 << 20): string[] {
	const gone: string[] = [];
	for (const name of fs.readdirSync(dir, { recursive: true, encoding: 'utf8' })) {
		const file = path.join(dir, name);
		if (!name.endsWith('.wasm') || fs.statSync(file).size < least || !fs.existsSync(file + '.gz')) continue;
		fs.rmSync(file);
		fs.rmSync(file + '.br', { force: true });
		gone.push(name);
	}
	return gone;
}

/** The adapter, then routes.json in its output folder (the adapter empties it first) */
export function withRoutesList(adapter: Adapter, dir: string): Adapter {
	return {
		...adapter,
		async adapt(builder) {
			await adapter.adapt(builder);
			const list = routeEntries(builder.routes);
			fs.writeFileSync(path.join(dir, 'routes.json'), JSON.stringify(list, null, '\t') + '\n');
			builder.log.minor(`Wrote routes.json (${list.length} pages)`);
			onlyPacked(dir);
		}
	};
}
