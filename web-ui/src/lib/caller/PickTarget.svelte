<!--
  The body of Transfer and Add a person: a field that finds a colleague or
  takes a number, and the colleagues with their presence as choices. A
  colleague who does not take calls (do not disturb) stays in the list,
  greyed out, unless the emergency service may be on the call (`callBack`):
  such a call rings them too. `picked` is what the person chose: a
  colleague's number or the typed number.
-->
<script module lang="ts">
	export interface Target {
		number: string;
		name: string;
		/** In do not disturb, for a call that may be a call-back: only the call itself rings them, no call from this phone */
		quiet?: boolean;
	}
</script>

<script lang="ts">
	import type { PresenceEntry } from '#lib/api/presence.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { cleanNumber } from '#lib/webcaller/dial.ts';
	import Avatar from './Avatar.svelte';
	import Glyph from './Glyph.svelte';
	import Option from './Option.svelte';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import SearchField from './SearchField.svelte';

	interface Props {
		colleagues: readonly PresenceEntry[];
		picked: Target | null;
		callBack?: boolean;
		onpick: (target: Target | null) => void;
	}

	let { colleagues, picked, callBack = false, onpick }: Props = $props();

	let query = $state('');
	const q = $derived(query.trim().toLowerCase());
	const typed = $derived(cleanNumber(query));
	const list = $derived(
		colleagues.filter((c) => !q || `${c.name} ${c.number}`.toLowerCase().includes(q)).slice(0, 50)
	);
	const typedIsColleague = $derived(!!typed && list.some((c) => c.number === typed));
</script>

<SearchField
	bind:value={query}
	label={t('caller.pick.find')}
	placeholder={t('caller.pick.find')}
	oninput={() => {
		const n = cleanNumber(query);
		if (n && !colleagues.some((c) => c.number === n)) onpick({ number: n, name: '' });
		else if (picked && !picked.name) onpick(null);
	}}
/>
<div class="np-rows" role="radiogroup" aria-label={t('caller.pick.colleagues')}>
	{#if typed && !typedIsColleague}
		<Option
			title={formatPhone(typed)}
			checked={picked?.number === typed}
			onpick={() => onpick({ number: typed, name: '' })}
		>
			{#snippet start()}<Glyph name="call" />{/snippet}
		</Option>
	{/if}
	{#each list as c (c.extension_id)}
		{@const p = presenceOf(c)}
		<Option
			title={c.name}
			checked={picked?.number === c.number}
			unavailable={p.mark === 'dnd' && !callBack}
			onpick={() => onpick({ number: c.number, name: c.name, quiet: callBack && c.status === 'dnd' })}
		>
			{#snippet start()}<Avatar name={c.name} number={c.number} size="s" />{/snippet}
			{#snippet sub()}<PresenceMark mark={p.mark} label={t(p.key)} />{/snippet}
			{#snippet end()}{c.number}{/snippet}
		</Option>
	{:else}
		{#if !typed}<p class="quiet">{t('caller.pick.nobody')}</p>{/if}
	{/each}
</div>

<style>
	.np-rows {
		min-height: 0;
		overflow: auto;
		border-top: 1px solid var(--np-line);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) 0;
		color: var(--np-ink-2);
	}
</style>
