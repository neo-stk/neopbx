// @vitest-environment node
/**
 * The lint rule local/no-literal-ui-text: text people read comes from the
 * language files. A word written into markup, or into an attribute people
 * read (aria-label, title, placeholder, alt, label), is reported; text
 * from t(), symbols alone, and elements marked translate="no" are not.
 */
import { RuleTester } from 'eslint';
import svelteParser from 'svelte-eslint-parser';
import { afterAll, describe, it } from 'vitest';
import rule from '../../eslint-rules/no-literal-ui-text.ts';

// Not in the type definitions, but read by RuleTester
(RuleTester as unknown as { afterAll: typeof afterAll }).afterAll = afterAll;
RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;

const tester = new RuleTester({ languageOptions: { parser: svelteParser } });

tester.run('no-literal-ui-text', rule, {
	valid: [
		{ code: `<p>{t('home.empty')}</p>`, filename: 'a.svelte' },
		{ code: `<button aria-label={t('common.close')}>×</button>`, filename: 'a.svelte' },
		{ code: `<span>–</span><span>: </span>`, filename: 'a.svelte' },
		{ code: `<span translate="no">NeoPBX</span>`, filename: 'a.svelte' },
		{ code: `<span translate="no"><b>NeoPBX</b> 0.0.2</span>`, filename: 'a.svelte' },
		{ code: `<div class="kit-row" id="calls"></div>`, filename: 'a.svelte' },
		{ code: `<script>const word = 'Hello';</script>`, filename: 'a.svelte' },
		{ code: `<style>.x::after { content: 'Hello'; }</style>`, filename: 'a.svelte' }
	],
	invalid: [
		{ code: `<p>Nothing to show.</p>`, filename: 'a.svelte', errors: [{ messageId: 'text' }] },
		{
			code: `<button aria-label="Close">×</button>`,
			filename: 'a.svelte',
			errors: [{ messageId: 'attr' }]
		},
		{
			code: `<input placeholder="Search" title="Find a page" />`,
			filename: 'a.svelte',
			errors: [{ messageId: 'attr' }, { messageId: 'attr' }]
		},
		{ code: `<img src="/x.png" alt="Logo" />`, filename: 'a.svelte', errors: [{ messageId: 'attr' }] },
		{
			code: `<p>{t('a.b')} and more</p>`,
			filename: 'a.svelte',
			errors: [{ messageId: 'text' }]
		}
	]
});
