<!--
  The printers received faxes are printed on (server.config,
  /api/fax/printers). A row says what keeps a printer from printing, in
  words, and how many faxes wait for it; its menu prints a test page. A
  printer that shows another certificate prints nothing until somebody
  trusts it here. A fax box picks one of these printers, so only this list
  decides where the server sends a fax.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { deletePrinter, listPrinters, testPrinter, trustPrinter, type FaxPrinter } from '#lib/api/fax.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import PrinterSheet from './PrinterSheet.svelte';

	let rows = $state.raw<FaxPrinter[]>([]);
	let loaded = $state(false);
	let error = $state<string | null>(null);
	/** The printer in the sheet: null adds one, undefined is no sheet */
	let editing = $state.raw<FaxPrinter | null | undefined>(undefined);
	/** The printer a test page is under way on */
	let testing = $state('');
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	async function load() {
		try {
			rows = await listPrinters();
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	function failed(err: unknown) {
		const why = failureText(err, t('fax.action_failed'));
		if (why) toast.error(why);
	}

	async function test(p: FaxPrinter) {
		if (testing) return;
		testing = p.id;
		line = { message: '', tone: 'neutral' };
		try {
			const r = await testPrinter(p.id);
			const says = r.message ? t('settings.fax.printer_says', { message: r.message }) : '';
			line = r.printed
				? { message: `${p.name}: ${t('settings.fax.printer_test_done')}`, tone: 'ok' }
				: {
						message: [`${p.name}: ${r.reason_text || t('settings.fax.printer_test_sent')}`, says]
							.filter(Boolean)
							.join(' '),
						tone: r.reason ? 'error' : 'neutral'
					};
		} catch (err) {
			line = { message: failureText(err, t('fax.action_failed')) ?? '', tone: 'error' };
		} finally {
			testing = '';
		}
		void load();
	}

	async function trust(p: FaxPrinter) {
		const yes = await confirm({
			title: t('settings.fax.printer_trust'),
			message: `${p.name}: ${t('settings.fax.printer_trust_hint')}`,
			confirmLabel: t('settings.fax.printer_trust'),
			confirmIcon: ICONS.approve
		});
		if (!yes) return;
		try {
			await withStepUp(() => trustPrinter(p.id));
			void load();
		} catch (err) {
			failed(err);
		}
	}

	async function remove(p: FaxPrinter) {
		const yes = await confirm({
			title: t('settings.fax.printer_delete'),
			message: t('settings.fax.printer_delete_confirm', { name: p.name }),
			confirmLabel: t('fax.delete_button'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!yes) return;
		try {
			await withStepUp(() => deletePrinter(p.id));
			toast.success(t('fax.box_deleted', { name: p.name }));
			void load();
		} catch (err) {
			failed(err);
		}
	}

	const waiting = (p: FaxPrinter) =>
		p.waiting ? tn('settings.fax.printer_waiting_one', 'settings.fax.printer_waiting_other', p.waiting) : '';
</script>

<SettingsGroup id="fax-printers" title={t('settings.fax.printers_title')}>
	{#snippet actions()}
		<Button class="add-printer" size="sm" icon={ICONS.add} onclick={() => (editing = null)}
			>{t('settings.fax.printers_add')}</Button
		>
	{/snippet}
	{#if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if loaded && rows.length}
		<RowList label={t('settings.fax.printers_title')}>
			{#each rows as p (p.id)}
				<ListRow title={p.name} mark={p.problem ? 'warning' : undefined} onclick={() => (editing = p)}>
					{#snippet sub()}
						{#if p.problem}<span class="problem">{p.problem_text}</span>{:else if p.computer}{t(
								'settings.fax.printer_on_computer',
								{ computer: p.computer }
							)}{:else if p.model !== p.name}{p.model}{/if}
					{/snippet}
					{#snippet end()}{waiting(p)}{/snippet}
					{#snippet actions()}
						{#if p.problem === 'certificate'}
							<Button size="sm" onclick={() => void trust(p)}>{t('settings.fax.printer_trust')}</Button>
						{/if}
						<MenuButton kebab label={t('fax.box_actions_for', { name: p.name })}>
							{#if !p.computer}<MenuItem
									class="act-test"
									icon="print"
									disabled={!!testing}
									onselect={() => void test(p)}>{t('settings.fax.printer_test')}</MenuItem
								>{/if}
							<MenuItem icon={ICONS.edit} onselect={() => (editing = p)}>{t('fax.edit_menu')}</MenuItem>
							<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(p)}
								>{t('settings.fax.printer_delete')}</MenuItem
							>
						</MenuButton>
					{/snippet}
				</ListRow>
			{/each}
		</RowList>
	{/if}
	{#if testing}
		<States kind="loading" message={t('settings.fax.printer_test')} />
	{/if}
	<FormStatus message={line.message} tone={line.tone} />
</SettingsGroup>

{#if editing !== undefined}
	<PrinterSheet
		printer={editing}
		onclose={() => (editing = undefined)}
		onsaved={(p) => {
			toast.success(t(editing ? 'fax.box_saved' : 'fax.box_added', { name: p.name }));
			void load();
		}}
	/>
{/if}

<style>
	.problem {
		color: var(--warning);
	}
</style>
