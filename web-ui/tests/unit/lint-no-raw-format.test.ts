// @vitest-environment node
/**
 * The lint rule format/no-raw-format: outside src/lib/i18n/format.ts and
 * the files it allows by name, nothing formats dates, times, numbers or
 * sizes for people on its own.
 */
import { RuleTester } from 'eslint';
import svelteParser from 'svelte-eslint-parser';
import tsEslint from 'typescript-eslint';
import { afterAll, describe, it } from 'vitest';
import rule from '../../eslint-rules/no-raw-format.ts';

// Not in the type definitions, but read by RuleTester
(RuleTester as unknown as { afterAll: typeof afterAll }).afterAll = afterAll;
RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;

const ts = new RuleTester({ languageOptions: { parser: tsEslint.parser } });
const svelte = new RuleTester({ languageOptions: { parser: svelteParser } });
const route = 'src/routes/(console)/x/+page.svelte';
const lib = 'src/lib/x/y.ts';

ts.run('no-raw-format', rule, {
	valid: [
		{ code: `formatNumber(v, { maximumFractionDigits: 1 });`, filename: lib },
		{
			code: `const n = Number(v.toFixed(2)); const m = parseFloat(v.toFixed(1)); const k = +v.toFixed(3);`,
			filename: lib
		},
		{
			code: `const d = new Date(Date.now() - 1000); const e = new Date(0); const f = new Date(ms);`,
			filename: lib
		},
		{ code: `const d = new Date();`, filename: lib },
		{ code: `type O = Intl.DateTimeFormatOptions; const s = d.toISOString();`, filename: lib },
		{ code: `const s = d.toISOString().slice(0, 19);`, filename: lib },
		// The module itself and the files allowed by name
		{ code: `new Intl.NumberFormat('en').format(v); v.toFixed(1);`, filename: 'src/lib/i18n/format.ts' },
		{
			code: `d.toISOString().slice(0, 10); new Intl.DateTimeFormat('en');`,
			filename: 'src/lib/remote/recording/watermark.ts'
		},
		{ code: `d.toLocaleTimeString();`, filename: 'src/lib/remote/client/mock-desktops.ts' },
		// Amounts given to texts: formatted, text, or not an amount
		{
			code: `t('x.count', { count: formatNumber(list.length), n: formatNumber(i + 1) }); tn('a', 'b', list.length, { total: formatNumber(all.length) });`,
			filename: lib
		},
		{ code: `t('x.port', { port: 5000, year: d.getFullYear(), id: row.id });`, filename: lib },
		{ code: `t('x.days', { days: dayWords }); tf('x.y', '{count}', { count: label });`, filename: lib },
		{ code: `formatTime(at, { seconds: true }); other('x', { count: list.length });`, filename: lib }
	],
	invalid: [
		{ code: `const t = when.toLocaleString();`, filename: lib, errors: [{ messageId: 'locale' }] },
		{
			code: `const t = when.toLocaleDateString('de', {});`,
			filename: lib,
			errors: [{ messageId: 'locale' }]
		},
		{ code: `const t = when.toLocaleTimeString();`, filename: lib, errors: [{ messageId: 'locale' }] },
		{ code: `const f = new Intl.NumberFormat();`, filename: lib, errors: [{ messageId: 'intl' }] },
		{
			code: `const l = new Intl.ListFormat(i18n.lang, { type: 'conjunction' });`,
			filename: lib,
			errors: [{ messageId: 'intl' }]
		},
		{ code: `const z = Intl.supportedValuesOf('timeZone');`, filename: lib, errors: [{ messageId: 'intl' }] },
		{
			code: `const ok = Intl.DateTimeFormat.supportedLocalesOf(['de']);`,
			filename: lib,
			errors: [{ messageId: 'intl' }]
		},
		{ code: `const s = value.toFixed(1) + ' %';`, filename: lib, errors: [{ messageId: 'toFixed' }] },
		{
			code: `const d = new Date('2026-12-02 14:03:05');`,
			filename: lib,
			errors: [{ messageId: 'dateText' }]
		},
		{ code: 'const d = new Date(`${day}T00:00:00`);', filename: lib, errors: [{ messageId: 'dateText' }] },
		{ code: `const d = new Date(day + 'T12:00:00Z');`, filename: lib, errors: [{ messageId: 'dateText' }] },
		{
			code: `const d = new Date(String(row.created_at));`,
			filename: lib,
			errors: [{ messageId: 'dateText' }]
		},
		{
			code: `const day = new Date().toISOString().slice(0, 10);`,
			filename: lib,
			errors: [{ messageId: 'utcDay' }]
		},
		{
			code: `const day = d.toISOString().substring(0, 10);`,
			filename: lib,
			errors: [{ messageId: 'utcDay' }]
		},
		{ code: `const day = d.toISOString().split('T')[0];`, filename: lib, errors: [{ messageId: 'utcDay' }] },
		{ code: `t('x.count', { count: list.length });`, filename: lib, errors: [{ messageId: 'rawAmount' }] },
		{
			code: `tf('x.n', 'Display {n}', { n: idx + 1 });`,
			filename: lib,
			errors: [{ messageId: 'rawAmount' }]
		},
		{
			code: `t('x.days', { days: 30 }); t('x.left', { left: Math.max(0, s), total: r.deleted?.length ?? 0 });`,
			filename: lib,
			errors: [{ messageId: 'rawAmount' }, { messageId: 'rawAmount' }, { messageId: 'rawAmount' }]
		},
		{
			code: `tn('one', 'other', n, { total: all.length, step: Number(s) });`,
			filename: lib,
			errors: [{ messageId: 'rawAmount' }, { messageId: 'rawAmount' }]
		}
	]
});

svelte.run('no-raw-format in Svelte files', rule, {
	valid: [
		{
			code: `<script>import { formatNumber } from '#lib/i18n/format.ts';</script><p>{formatNumber(v)}</p>`,
			filename: route
		}
	],
	invalid: [
		{ code: `<p>{value.toFixed(1)} %</p>`, filename: route, errors: [{ messageId: 'toFixed' }] },
		{
			code: `<script>const f = new Intl.NumberFormat();</script>`,
			filename: route,
			errors: [{ messageId: 'intl' }]
		},
		{
			code: `<span title={at.toLocaleString()}>x</span>`,
			filename: route,
			errors: [{ messageId: 'locale' }]
		},
		{
			code: `<p>{t('chat.member_count', { count: people.length })}</p>`,
			filename: route,
			errors: [{ messageId: 'rawAmount' }]
		}
	]
});
