import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { isDialable, numberInSelection, type Plan } from '../../src/detect.ts';
import { countries } from '../../sources.ts';

// The server's number plans: the server decides by them which dialled
// strings are emergency calls.
const plansDir = path.resolve(
	path.dirname(fileURLToPath(import.meta.url)),
	'../../../../neopbx-server/numbering/countries'
);

type ServerPlan = {
	country: string;
	country_code: string;
	international_prefix: string;
	national_prefix: string;
	anonymous_prefixes?: string[];
	emergency: { numbers: string[]; dialled_prefixes?: string[] };
};

const serverPlans: ServerPlan[] = fs
	.readdirSync(plansDir)
	.filter((f) => f.endsWith('.json'))
	.map((f) => JSON.parse(fs.readFileSync(path.join(plansDir, f), 'utf8')) as ServerPlan);

// What the build puts into the extension (the same function build.ts calls)
const plans = countries() as Plan[];

/**
 * Every form in which the server takes an emergency number of a country, as
 * the server's own code writes them (numbering/testdata/emergency_forms.json,
 * which TestEmergencyFormsFileIsCurrent keeps current, #1361).
 */
const formsByCountry = JSON.parse(
	fs.readFileSync(path.resolve(plansDir, '../testdata/emergency_forms.json'), 'utf8')
) as Record<string, Record<string, string>>;

function serverForms(p: ServerPlan): Set<string> {
	return new Set(Object.keys(formsByCountry[p.country]!));
}

describe('a selected or typed emergency number and the number plans (#1325)', () => {
	it('builds every plan into the extension', () => {
		expect(plans.map((p) => p.country).sort()).toEqual(serverPlans.map((p) => p.country).sort());
	});

	// An emergency call is never refused (P84): every form the server takes
	// goes to the server as it is, also written with spaces ("3651 +33 17"),
	// whatever the browser's language.
	for (const p of serverPlans) {
		it(`${p.country}: every emergency form the server takes is called`, () => {
			const refused: string[] = [];
			for (const home of plans)
				for (const f of serverForms(p))
					for (const text of [f, f.split('').join(' '), `tel:${f}`])
						if (numberInSelection(text, home, plans) !== f || !isDialable(f, plans))
							refused.push(`${text} (${home.country})`);
			expect(refused).toEqual([]);
		});
	}

	it('refuses a plus anywhere else', () => {
		const de = plans.find((p) => p.country === 'DE')!;
		for (const s of ['12+34', '3652+3317', '++4930', '+49+30', '#31#++49112'])
			expect(numberInSelection(s, de, plans), s).toBeNull();
		expect(numberInSelection('3651 +33 17', de, plans)).toBe('3651+3317');
	});
});

describe('the shared cases of what a text means', () => {
	// The rows the web caller, the phone app and the Electron app are held to as well
	const { reads } = JSON.parse(
		fs.readFileSync(path.resolve(plansDir, '../../../web-ui/tests/fixtures/smart-paste.json'), 'utf8')
	) as { reads: { home: string; text: string; selection: string | null }[] };

	it('a selection is called when it is one number, also over a line break only then', () => {
		for (const { home, text, selection } of reads) {
			const plan = plans.find((p) => p.country === home)!;
			expect(numberInSelection(text, plan, plans), `${home}: ${text}`).toBe(selection);
		}
		expect(reads.filter((r) => r.text.includes('\n')).length).toBeGreaterThan(3);
	});
});
