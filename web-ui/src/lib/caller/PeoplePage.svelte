<!--
  People: the team with its presence, or the contacts, and beside the list
  the page of whoever is picked.
-->
<script lang="ts">
	import type { PhonebookScope } from '#lib/api/phonebook.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import ContactList from './ContactList.svelte';
	import ContactsMenu from './ContactsMenu.svelte';
	import ListTabs from './ListTabs.svelte';
	import PersonSide from './PersonSide.svelte';
	import Split from './Split.svelte';
	import TeamList from './TeamList.svelte';
	import { ui } from './ui.svelte.ts';

	interface Props {
		list: 'team' | 'contacts';
		/** The one phonebook the contacts show, '' for both */
		scope?: PhonebookScope | '';
		onscope?: (scope: PhonebookScope | '') => void;
	}

	let { list: shown, scope = '', onscope = () => undefined }: Props = $props();
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.menu.people')}</h1>
<Split
	label={t(shown === 'team' ? 'caller.tabs.team' : 'webcaller.nav.contacts')}
	open={ui.selected?.kind === 'party'}
>
	{#snippet list()}
		<ListTabs
			label={t('caller.menu.people')}
			options={[
				{ value: 'team', label: t('caller.tabs.team'), href: link('/phone/team') },
				{ value: 'contacts', label: t('webcaller.nav.contacts'), href: link('/phone/contacts') }
			]}
			value={shown}
		>
			{#snippet end()}{#if shown === 'contacts'}<ContactsMenu {scope} {onscope} />{/if}{/snippet}
		</ListTabs>
		{#if shown === 'team'}<TeamList />{:else}<ContactList {scope} />{/if}
	{/snippet}
	{#snippet side()}<PersonSide />{/snippet}
</Split>
