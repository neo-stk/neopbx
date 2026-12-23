/**
 * What the build takes from the server's files: the texts of the
 * extension in every language, and the number plans of every country.
 */

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const langDir = path.join(root, 'neopbx-server/console/static/files/lang');
const countryDir = path.join(root, 'neopbx-server/numbering/countries');

type Tree = { [k: string]: string | Tree };

/** The texts of a prefix ("extension", "apps") of one language file, flat. */
function textsOf(tree: Tree, prefixes: string[]): Record<string, string> {
	const out: Record<string, string> = {};
	const walk = (node: Tree, at: string) => {
		for (const [k, v] of Object.entries(node)) {
			const key = at ? `${at}.${k}` : k;
			if (typeof v === 'string') out[key] = v;
			else walk(v, key);
		}
	};
	for (const p of prefixes) if (tree[p] && typeof tree[p] === 'object') walk(tree[p] as Tree, p);
	return out;
}

/** The texts of the prefixes extension and apps, by language, then by key. */
export function strings(): Record<string, Record<string, string>> {
	const table: Record<string, Record<string, string>> = {};
	for (const f of fs.readdirSync(langDir).filter((x) => x.endsWith('.json'))) {
		const tree = JSON.parse(fs.readFileSync(path.join(langDir, f), 'utf8')) as Tree;
		table[f.slice(0, -5)] = textsOf(tree, ['extension', 'apps']);
	}
	return table;
}

/** What the detection needs of each country's number plan. */
export function countries(): unknown[] {
	return fs
		.readdirSync(countryDir)
		.filter((f) => f.endsWith('.json'))
		.sort()
		.map((f) => {
			const c = JSON.parse(fs.readFileSync(path.join(countryDir, f), 'utf8')) as Record<string, unknown>;
			const { country, country_code, international_prefix, national_prefix } = c;
			return {
				country,
				country_code,
				international_prefix,
				national_prefix,
				national_number_min_digits: c.national_number_min_digits,
				national_number_max_digits: c.national_number_max_digits,
				anonymous_prefixes: c.anonymous_prefixes ?? [],
				mobile_prefixes: c.mobile_prefixes ?? [],
				not_public_prefixes: c.not_public_prefixes ?? [],
				emergency_and_help: [
					...(c.emergency as { numbers: string[] }).numbers,
					...((c.help_lines ?? []) as { number: string }[]).map((h) => h.number)
				]
			};
		});
}
