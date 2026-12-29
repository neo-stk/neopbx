<!--
  The contacts in one list: the person's own and the company's, or one of
  the two as the menu above it says (ContactsMenu); then its name stands
  over the list. A row opens the contact; its second button calls them, or
  while a call runs offers Transfer.
-->
<script lang="ts">
	import type { PhonebookEntry, PhonebookScope } from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { firstNumber } from '#lib/webcaller/contacts.ts';
	import Avatar from './Avatar.svelte';
	import Btn from './Btn.svelte';
	import { emergencyUp } from './emergency-call.ts';
	import { bookVersion, contacts } from './contacts.svelte.ts';
	import { canCall, onTheLine, takesCall, transferable } from './handover.ts';
	import ListState from './ListState.svelte';
	import { entryParty } from './party.ts';
	import Row from './Row.svelte';
	import Rows from './Rows.svelte';
	import { ui } from './ui.svelte.ts';

	let { scope }: { scope: PhonebookScope | '' } = $props();

	$effect(() => {
		void bookVersion.at;
		void contacts.load(scope);
	});

	const selected = $derived(ui.selected?.kind === 'party' ? (ui.selected.party.entry?.id ?? '') : '');
	const running = $derived(transferable());

	function detail(e: PhonebookEntry): string {
		const n = firstNumber(e) || (e.numbers[0]?.number ?? '');
		return joinParts(
			[e.company !== e.display_name ? e.company : '', n ? formatPhone(n) : ''].filter(Boolean)
		);
	}
	function action(e: PhonebookEntry) {
		const n = firstNumber(e);
		if (!n || emergencyUp() || onTheLine(e.numbers.map((x) => x.number))) return null;
		return {
			word: t('caller.dial.call'),
			label: t('webcaller.favourites.call_name', { name: e.display_name }),
			glyph: 'call' as const,
			disabled: !canCall(),
			onclick: () => void ui.dial(n)
		};
	}
	function transfer(e: PhonebookEntry) {
		const n = firstNumber(e);
		if (!running || !n || onTheLine(e.numbers.map((x) => x.number))) return null;
		return { call: running, number: n, name: e.display_name, takes: takesCall(running, null) };
	}
</script>

{#if contacts.state === 'loading'}
	<ListState state="loading" />
{:else if contacts.state === 'error'}
	<ListState state="error" message={contacts.error} onretry={() => void contacts.load(scope)} />
{:else}
	<Rows
		label={scope ? t(scope === 'company' ? 'webcaller.contacts.company' : 'webcaller.contacts.personal') : ''}
	>
		{#each contacts.entries as e (e.id)}
			<Row
				title={e.display_name}
				detail={detail(e)}
				selected={selected === e.id}
				action={action(e)}
				transfer={transfer(e)}
				onclick={() => ui.open(entryParty(e))}
			>
				{#snippet start()}<Avatar name={e.display_name} />{/snippet}
			</Row>
		{:else}
			<p class="quiet">
				{t(scope === 'company' ? 'webcaller.contacts.empty_company' : 'webcaller.contacts.empty_personal')}
			</p>
		{/each}
	</Rows>
	{#if contacts.total > contacts.entries.length}
		<Btn variant="text" onclick={() => void contacts.more()}>{t('account.events_more')}</Btn>
	{/if}
{/if}

<style>
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
