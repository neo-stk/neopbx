// @vitest-environment node
/**
 * The console and the server write the same text for the same reader:
 * the kit's format.ts against neopbx-server/humanize/testdata/intl-vectors.json,
 * the vectors the Go package humanize is tested with (every Formats
 * locale, its aliases, and every formatter, on each clock and in several
 * zones). Intl's data changes between ICU releases, even between patch
 * releases (ICU 78.2 writes Korean AM/PM and Swiss French grouping unlike
 * 78.3), so the vectors hold only for the ICU release they were written
 * with. Elsewhere the test skips with a note on a developer's machine and
 * fails in CI (CI is set), so a Node update in CI can't silence it: CI's
 * Node version (.node-version) goes with the vectors' ICU.
 */
import fs from 'node:fs';
import path from 'node:path';
import { afterAll, describe, expect, test } from 'vitest';
import {
	formatBitRate,
	formatBytes,
	formatClock,
	formatDate,
	formatDateTime,
	formatDuration,
	formatList,
	formatMoney,
	formatMonth,
	formatNumber,
	formatPercent,
	formatTime
} from '#lib/i18n/format.ts';
import { i18n } from '#lib/i18n/i18n.svelte.ts';
import { setFormatPrefs } from '#lib/i18n/prefs.svelte.ts';

interface Vector {
	l: string;
	f: string;
	a: unknown[];
	c?: string;
	z?: string;
	w: string;
}

const file = path.resolve(__dirname, '../../../neopbx-server/humanize/testdata/intl-vectors.json');
const { meta, vectors } = JSON.parse(fs.readFileSync(file, 'utf8')) as {
	meta: { icu: string };
	vectors: Vector[];
};
const sameData = process.versions.icu === meta.icu;

/** The module's function for each formatter of the vectors */
const formatters: Record<string, (a: unknown[]) => string> = {
	date: ([at]) => formatDate(at),
	month: ([at]) => formatMonth(at),
	time: ([at]) => formatTime(at),
	timeSec: ([at]) => formatTime(at, { seconds: true }),
	dateTime: ([at]) => formatDateTime(at),
	number: ([v, max]) => formatNumber(v, { maximumFractionDigits: max as number }),
	fixed: ([v, digits]) =>
		formatNumber(v, { minimumFractionDigits: digits as number, maximumFractionDigits: digits as number }),
	int: ([v]) => formatNumber(v, { maximumFractionDigits: 0 }),
	percent: ([v, max]) => formatPercent(v, { digits: max as number }),
	// The vectors give CLDR's digits, which differ from ISO 4217's for a few
	// currencies (HUF, COP, IDR): the amount is the same for both sides
	money: ([minor, code, digits]) => formatMoney(minor as number, code as string, digits as number),
	bytes: ([v]) => formatBytes(v),
	bitRate: ([v]) => formatBitRate(v),
	duration: ([v]) => formatDuration(v),
	clock: ([v]) => formatClock(v),
	list: ([items]) => formatList(items as string[])
};

afterAll(() => {
	setFormatPrefs({ formats: 'auto', clock: 'auto', timeZone: '' });
	i18n.lang = 'en';
});

describe.skipIf(!sameData)(`intl-vectors.json (ICU ${meta.icu})`, () => {
	// The long date is for mails and PDF heads only, millis (a duration
	// under a second in milliseconds) for the command line only, and byteRate
	// (a file's transfer) is nowhere in the console: it has none of them
	const serverOnly = ['longDate', 'millis', 'byteRate'];
	const kinds = [...new Set(vectors.map((v) => v.f))].filter((f) => !serverOnly.includes(f));

	test('every formatter of the vectors has its function', () => {
		expect(kinds.filter((f) => !formatters[f])).toEqual([]);
	});

	test.each(kinds)('%s', (kind) => {
		const format = formatters[kind]!;
		const wrong: string[] = [];
		for (const v of vectors.filter((x) => x.f === kind)) {
			setFormatPrefs({ formats: v.l, clock: v.c ?? 'auto', timeZone: v.z ?? 'UTC' });
			// The words of a duration follow the reader's language: the vectors
			// are for a reader who has the Formats locale's own. words.json is for
			// the others (#2593)
			i18n.lang = v.l.split('-')[0]!;
			const got = format(v.a);
			if (got !== v.w)
				wrong.push(
					`${v.l} ${JSON.stringify(v.a)} ${v.c ?? ''} ${v.z ?? ''}: ${JSON.stringify(got)}, want ${JSON.stringify(v.w)}`
				);
		}
		expect(wrong.slice(0, 20), `${wrong.length} differ`).toEqual([]);
	});
});

describe.skipIf(!sameData)('words in the language of the reader, with the formats of another', () => {
	const words = path.resolve(__dirname, '../../../neopbx-server/humanize/testdata/words.json');
	const { readers } = JSON.parse(fs.readFileSync(words, 'utf8')) as {
		readers: { language: string; formats: string; duration: string; number: string }[];
	};
	test.each(readers)('$language with $formats', (r) => {
		setFormatPrefs({ formats: r.formats, clock: 'auto', timeZone: 'UTC' });
		i18n.lang = r.language;
		expect([formatDuration(7500), formatNumber(1234.5, { maximumFractionDigits: 1 })]).toEqual([
			r.duration,
			r.number
		]);
	});
});

test.runIf(!sameData)('the vectors are for another ICU release', () => {
	const note = `intl-vectors.json is from ICU ${meta.icu}, this Node (${process.version}) has ICU ${process.versions.icu}`;
	// In CI that is an error: the Node of .github/workflows/ci.yml must carry the vectors' ICU
	if (process.env.CI)
		expect.fail(`${note}. Set CI's Node to one with ICU ${meta.icu}, or write the vectors anew.`);
	console.warn(`${note}: not compared`);
});
