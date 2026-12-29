<!--
  The team: the favourites, then everyone else, each with their presence
  and their extension. A row opens the person; its second button calls
  them, picks up a call that rings there, or while a call runs offers
  Transfer. Whoever is on the call here has none.
-->
<script lang="ts">
	import type { PresenceEntry } from '#lib/api/presence.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { lamp } from '#lib/webcaller/lamp.ts';
	import Avatar from './Avatar.svelte';
	import { emergencyUp } from './emergency-call.ts';
	import { canCall, onTheLine, takesCall, transferable } from './handover.ts';
	import ListState from './ListState.svelte';
	import { colleagueParty } from './party.ts';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import Row from './Row.svelte';
	import Rows from './Rows.svelte';
	import { ui } from './ui.svelte.ts';

	const ownId = $derived(caller.profile?.extension?.id ?? '');
	const favourites = $derived(caller.favourites.filter((c) => c.extension_id !== ownId));
	const others = $derived(caller.others.filter((c) => !caller.isFavourite(c.extension_id)));
	const selected = $derived(ui.selected?.kind === 'party' ? ui.selected.party.extensionId : '');
	const running = $derived(transferable());

	async function pick(c: PresenceEntry) {
		try {
			await caller.pickup(c.number);
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	const numbersOf = (c: PresenceEntry) => [c.number, ...c.numbers.map((n) => n.number)];
	function transfer(c: PresenceEntry) {
		if (!running || onTheLine(numbersOf(c))) return null;
		return { call: running, number: c.number, name: c.name, takes: takesCall(running, c) };
	}
	function action(c: PresenceEntry) {
		if (emergencyUp() || onTheLine(numbersOf(c))) return null;
		const rings = lamp(c).pickup;
		return {
			word: t(rings ? 'webcaller.favourites.pickup' : 'caller.dial.call'),
			label: t(rings ? 'webcaller.favourites.pickup_name' : 'webcaller.favourites.call_name', {
				name: c.name
			}),
			glyph: rings ? ('pickup' as const) : ('call' as const),
			disabled: !canCall(),
			onclick: () => void (rings ? pick(c) : ui.dial(c.number))
		};
	}
</script>

{#snippet row(c: PresenceEntry)}
	{@const p = presenceOf(c)}
	<Row
		title={c.name}
		selected={selected === c.extension_id}
		action={action(c)}
		transfer={transfer(c)}
		onclick={() => ui.open(colleagueParty(c))}
	>
		{#snippet start()}<Avatar name={c.name} number={c.number} />{/snippet}
		{#snippet sub()}<PresenceMark mark={p.mark} label={t(p.key)} />{/snippet}
		{#snippet end()}{c.number}{/snippet}
	</Row>
{/snippet}

{#if caller.colleaguesState === 'loading'}
	<ListState state="loading" />
{:else if caller.colleaguesState === 'error'}
	<ListState
		state="error"
		message={t('webcaller.contacts.colleagues_failed')}
		onretry={() => void caller.loadColleagues()}
	/>
{:else if !caller.others.length}
	<p class="quiet">{t('webcaller.contacts.no_colleagues')}</p>
{:else}
	{#if favourites.length}
		<Rows label={t('webcaller.favourites.title')}>
			{#each favourites as c (c.extension_id)}{@render row(c)}{/each}
		</Rows>
	{/if}
	<Rows label={favourites.length ? t('caller.team.everyone') : ''}>
		{#each others as c (c.extension_id)}{@render row(c)}{/each}
	</Rows>
{/if}

<style>
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
