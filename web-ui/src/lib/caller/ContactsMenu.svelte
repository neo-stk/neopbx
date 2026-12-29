<!--
  What the contacts offer besides the list: New contact, and behind the
  menu which book the list shows, and import and export for that book (the
  own one while it shows both). Whoever may change the company's book imports into it.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { exportAddress, importPhonebook, type PhonebookScope } from '#lib/api/phonebook.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Btn from './Btn.svelte';
	import { bookVersion } from './contacts.svelte.ts';
	import IconBtn from './IconBtn.svelte';
	import { numberParty } from './party.ts';
	import Sheet from './Sheet.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	let { scope, onscope }: { scope: PhonebookScope | ''; onscope: (scope: PhonebookScope | '') => void } =
		$props();
	const BOOKS: { id: PhonebookScope | ''; key: string }[] = [
		{ id: '', key: 'webcaller.history.all' },
		{ id: 'personal', key: 'webcaller.contacts.personal' },
		{ id: 'company', key: 'webcaller.contacts.company' }
	];

	const uid = $props.id();
	let open = $state(false);
	let button = $state<HTMLButtonElement | null>(null);

	/** The book import and export mean: the one that is shown, else one's own */
	const book = $derived<PhonebookScope>(scope || 'personal');
	const mayImport = $derived(book === 'personal' || can('phonebook.edit'));

	const add = () => ui.open({ ...numberParty(''), key: 'new' }, true);

	let importOpen = $state(false);
	let file = $state<File | null>(null);
	let importing = $state(false);
	let error = $state('');

	async function run() {
		if (!file) {
			error = t('webcaller.contacts.import_choose');
			return;
		}
		importing = true;
		error = '';
		try {
			const res = await importPhonebook(book, file);
			importOpen = false;
			const first = res.skipped[0];
			ui.say(
				tn('webcaller.contacts.imported_one', 'webcaller.contacts.imported_other', res.created, {
					count: formatNumber(res.created)
				}) +
					(first
						? ' ' +
							tn('webcaller.contacts.skipped_one', 'webcaller.contacts.skipped_other', res.skipped.length, {
								count: formatNumber(res.skipped.length),
								line: first.line,
								reason: first.message
							})
						: '')
			);
			bookVersion.at++;
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.import_failed');
		} finally {
			importing = false;
		}
	}
</script>

{#if viewport.layout === 'wide'}
	<Btn variant="plain" glyph="person_add" onclick={add}>{t('caller.person.new')}</Btn>
{:else}
	<IconBtn label={t('caller.person.new')} glyph="person_add" onclick={add} />
{/if}
<IconBtn
	bind:element={button}
	label={t('webcaller.contacts.more')}
	glyph="more"
	haspopup="menu"
	expanded={open}
	onclick={() => (open = !open)}
/>
<Menu
	bind:open
	anchor={button}
	align="end"
	id={`${uid}-contacts`}
	label={t('webcaller.contacts.more')}
	onclose={(ret) => {
		if (ret) button?.focus();
	}}
>
	{#each BOOKS as b (b.id)}
		<MenuItem type="radio" checked={scope === b.id} onselect={() => onscope(b.id)}>{t(b.key)}</MenuItem>
	{/each}
	<MenuDivider />
	{#if mayImport}
		<MenuItem
			haspopup="dialog"
			onselect={() => {
				file = null;
				error = '';
				importOpen = true;
			}}>{t('webcaller.contacts.import')}</MenuItem
		>
	{/if}
	<MenuItem href={exportAddress(book, 'csv')} download>{t('webcaller.contacts.export_csv')}</MenuItem>
	<MenuItem href={exportAddress(book, 'vcard')} download>{t('webcaller.contacts.export_vcard')}</MenuItem>
</Menu>

<Sheet
	open={importOpen}
	title={t(book === 'company' ? 'webcaller.contacts.import_company' : 'webcaller.contacts.import_personal')}
	kind="contacts-import"
	mode={viewport.sheetMode}
	anchor={button}
	onclose={() => (importOpen = false)}
>
	<p class="copy">{t('webcaller.contacts.import_hint')}</p>
	<input
		type="file"
		accept=".csv,.vcf,text/csv,text/vcard"
		aria-label={t('webcaller.contacts.import_file')}
		onchange={(e) => {
			file = e.currentTarget.files?.[0] ?? null;
			error = '';
		}}
	/>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#snippet foot()}
		<Btn onclick={() => (importOpen = false)}>{t('actions.cancel')}</Btn>
		<Btn variant="primary" disabled={importing} onclick={() => void run()}
			>{t('webcaller.contacts.import_run')}</Btn
		>
	{/snippet}
</Sheet>

<style>
	.copy {
		margin: 0;
		color: var(--np-ink-2);
	}
	input {
		width: 100%;
		padding: 4px;
		color: var(--np-ink);
		font: inherit;
	}
	.err {
		margin: 0;
		color: var(--np-red-ink);
	}
</style>
