<!--
  The contacts in one list: the person's own and the company's, or with the
  filter above it one of the two. A row opens the contact; its second button calls them, or while
  a call runs hands that call to them.
-->
<script lang="ts">
	import type { PhonebookEntry, PhonebookScope } from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { firstNumber } from '#lib/webcaller/contacts.ts';
	import Avatar from './Avatar.svelte';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import { bookVersion, contacts } from './contacts.svelte.ts';
	import { canCall, transferable, transferFromRow } from './handover.ts';
	import ListState from './ListState.svelte';
	import { entryParty } from './party.ts';
	import Row from './Row.svelte';
	import Rows from './Rows.svelte';
	import { ui } from './ui.svelte.ts';

	let { scope, onscope }: { scope: PhonebookScope | ''; onscope: (s: PhonebookScope | '') => void } =
		$props();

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
		if (!n) return null;
		const name = e.display_name;
		return running
			? {
					word: t('caller.call.transfer'),
					label: t('caller.person.transfer_to', { name }),
					glyph: 'transfer' as const,
					onclick: () => void transferFromRow(running, n, name)
				}
			: {
					word: t('caller.dial.call'),
					label: t('webcaller.favourites.call_name', { name }),
					glyph: 'call' as const,
					disabled: !canCall(),
					onclick: () => void ui.dial(n)
				};
	}
</script>

<Chips
	label={t('webcaller.nav.contacts')}
	options={[
		{ value: '', label: t('webcaller.history.all') },
		{ value: 'personal', label: t('webcaller.contacts.personal') },
		{ value: 'company', label: t('webcaller.contacts.company') }
	]}
	value={scope}
	onchange={onscope}
/>
{#if contacts.state === 'loading'}
	<ListState state="loading" />
{:else if contacts.state === 'error'}
	<ListState state="error" message={contacts.error} onretry={() => void contacts.load(scope)} />
{:else}
	<Rows>
		{#each contacts.entries as e (e.id)}
			<Row
				title={e.display_name}
				detail={detail(e)}
				selected={selected === e.id}
				action={action(e)}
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
