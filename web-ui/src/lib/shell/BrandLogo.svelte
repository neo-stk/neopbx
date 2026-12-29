<!--
  The NeoPBX logo, from the files of the branding repository
  (static/img/brand, copied unchanged from neo-stk/branding neopbx/svg):
  the version for the background the console shows, light or dark.

  name: the app name. "NeoPBX" (or empty) draws the full logo; any other
  name draws the mark followed by that name as text.
  mark: draw the mark alone (where it is tight; below 24 px use the mark).
  The full logo is labelled with the name; the mark alone is decoration.

  A logo file that does not load (the server restarts, #2372) shows the
  name as text instead of a broken image, and loads again every 5 seconds.
-->
<script lang="ts">
	import { link } from '#lib/nav.ts';
	import { theme } from '#lib/state/theme.svelte.ts';

	let {
		name = 'NeoPBX',
		mark = false,
		onBackground
	}: { name?: string; mark?: boolean; onBackground?: 'light' | 'dark' } = $props();

	const trimmed = $derived(name.trim());
	const full = $derived(!mark && (!trimmed || trimmed.toLowerCase() === 'neopbx'));
	const background = $derived(onBackground ?? (theme.shown === 'dark' ? 'dark' : 'light'));
	const src = $derived(link(`/img/brand/${full ? 'logo' : 'mark'}-on-${background}.svg`));

	/** The file did not load; attempt counts the tries, each a new image. */
	let failed = $state(false);
	let attempt = $state(0);
	let retry: ReturnType<typeof setTimeout> | undefined;

	$effect(() => {
		void src;
		failed = false;
		clearTimeout(retry);
	});
	$effect(() => () => clearTimeout(retry));

	function fail() {
		failed = true;
		clearTimeout(retry);
		retry = setTimeout(() => attempt++, 5000);
	}
</script>

{#key `${src} ${attempt}`}
	{#if full}
		<img
			class={['brand-logo', 'brand-logo-full', failed && 'brand-logo-failed']}
			{src}
			alt={failed ? '' : trimmed || 'NeoPBX'}
			onerror={fail}
			onload={() => (failed = false)}
		/>
	{:else}
		<img
			class={['brand-logo', 'brand-logo-mark', failed && 'brand-logo-failed']}
			{src}
			alt=""
			onerror={fail}
			onload={() => (failed = false)}
		/>
	{/if}
{/key}
{#if full && failed}
	<span class="brand-name">{trimmed || 'NeoPBX'}</span>
{:else if !full && !mark}
	<span class="brand-name">{trimmed}</span>
{/if}

<style>
	.brand-logo {
		display: block;
		flex: none;
	}
	/* Fills the width the parent gives it; the height follows */
	.brand-logo-full {
		width: 100%;
		height: auto;
	}
	.brand-logo-mark {
		width: 24px;
		height: 24px;
	}
	/* A file that did not load: no broken image, the name stands instead */
	.brand-logo-failed {
		display: none;
	}
	/* An inline block: a link around the logo does not underline the name */
	.brand-name {
		display: inline-block;
		overflow: hidden;
		color: var(--text);
		font-weight: 700;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
