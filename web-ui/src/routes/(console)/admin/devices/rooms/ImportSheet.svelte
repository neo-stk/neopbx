<!--
  Import extensions from a CSV file (extension.edit), in the column layout
  of 3CX's user export (lib/extensions/csv.ts): a file from 3CX or from
  Export CSV here. Choosing the file reads it in the browser, matches each
  row's EmailAddress to an account, its Department to a department and its
  DIDs to the DIDs here, and asks the server what it would do with each
  row (POST /api/extensions/bulk/check). The preview shows every row with
  what will happen. Add makes the rows the server would make in one
  request, then points their DIDs at them (number.edit).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		allDIDs,
		checkExtensions,
		createExtensions,
		setDIDDestination,
		type BulkVerdict,
		type DID
	} from '#lib/api/extensions.ts';
	import { allUsers, byEmail } from '#lib/extensions/accounts.ts';
	import BulkPreview from '#lib/extensions/BulkPreview.svelte';
	import { itemsToMake, previewRows } from '#lib/extensions/bulk.ts';
	import { MAX_ROWS, parseCsv, planImport, type ImportPlan } from '#lib/extensions/csv.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	let files = $state<FileList | null>(null);
	let fallback = $state(untrack(() => departments.find((d) => d.is_default)?.id ?? departments[0]?.id ?? ''));
	let plan = $state.raw<ImportPlan | null>(null);
	let verdicts = $state.raw<BulkVerdict[]>([]);
	let reading = $state(false);
	let adding = $state(false);
	let status = $state<{ message: string; tone: 'neutral' | 'error' }>({ message: '', tone: 'neutral' });

	const canLinkDIDs = canWrite('number.edit');

	// A new file, or another department for rows without one, reads again
	$effect(() => {
		const file = files?.[0];
		const dept = fallback;
		if (!file) return;
		untrack(() => void read(file, dept));
	});

	let generation = 0;
	async function read(file: File, dept: string) {
		const gen = ++generation;
		reading = true;
		status = { message: t('extensions.import_reading'), tone: 'neutral' };
		plan = null;
		try {
			const [text, users, dids] = await Promise.all([
				file.text(),
				can('account.view') ? allUsers().catch(() => []) : Promise.resolve([]),
				can('number.view') ? allDIDs().catch(() => [] as DID[]) : Promise.resolve([] as DID[])
			]);
			const next = planImport(parseCsv(text), {
				departments,
				defaultDepartment: dept,
				accounts: byEmail(users),
				dids
			});
			const usable = next.rows.filter((r) => r.usable).map((r) => r.item);
			const answer = usable.length ? await checkExtensions(usable) : { items: [], valid: 0 };
			if (gen !== generation) return;
			plan = next;
			verdicts = answer.items;
			status = { message: '', tone: 'neutral' };
		} catch (err) {
			if (gen !== generation) return;
			status = {
				message: err instanceof Error && err.message ? err.message : t('extensions.import_failed'),
				tone: 'error'
			};
		} finally {
			if (gen === generation) reading = false;
		}
	}

	const rows = $derived(plan ? previewRows(plan.rows, verdicts, t) : []);
	const toMake = $derived(plan ? itemsToMake(plan.rows, verdicts) : []);

	async function add() {
		adding = true;
		status = { message: '', tone: 'neutral' };
		try {
			const made = await createExtensions(toMake.map((r) => r.item));
			let didFailures = 0;
			if (canLinkDIDs) {
				const links = made.flatMap((x, i) =>
					(toMake[i]?.dids ?? []).map((d) => setDIDDestination(d.id, x.id))
				);
				didFailures = (await Promise.allSettled(links)).filter((r) => r.status === 'rejected').length;
			}
			toast.success(
				t(pluralKey('extensions.import_done_one', 'extensions.import_done_other', made.length), {
					count: formatNumber(made.length)
				})
			);
			if (didFailures) toast.error(t('extensions.dids_failed', { count: formatNumber(didFailures) }));
			onsaved();
			onclose();
		} catch (err) {
			status = {
				message: err instanceof Error && err.message ? err.message : t('extensions.action_failed'),
				tone: 'error'
			};
		} finally {
			adding = false;
		}
	}

	const departmentOptions = $derived(departments.map((d) => ({ value: d.id, label: d.name })));
</script>

<Sheet
	class="import-sheet"
	title={t('extensions.import_title')}
	wide
	status={status.message}
	statusTone={status.tone === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !adding}
	{onclose}
>
	<p class="sheet-intro">{t('extensions.import_intro', { max: MAX_ROWS })}</p>
	<Field label={t('extensions.import_file')} hint={t('extensions.import_file_hint')}>
		{#snippet children(f)}<FilePicker {...f} accept=".csv,text/csv" bind:files />{/snippet}
	</Field>
	{#if departmentOptions.length > 1}
		<Field label={t('extensions.import_department')} hint={t('extensions.import_department_hint')}>
			{#snippet children(f)}<Select {...f} options={departmentOptions} bind:value={fallback} />{/snippet}
		</Field>
	{/if}
	{#if plan}
		<section class="preview" aria-label={t('extensions.preview')}>
			{#if plan.noNumberColumn}
				<Notice tone="warning" message={t('extensions.import_no_number_column')} />
			{/if}
			{#if plan.cut}
				<Notice tone="warning" message={t('extensions.import_cut', { max: MAX_ROWS })} />
			{/if}
			{#if plan.ignored.length}
				<p class="ignored">{t('extensions.import_ignored', { columns: formatWords(plan.ignored) })}</p>
			{/if}
			<BulkPreview {rows} withLine withMore />
		</section>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button
			class="import-add"
			variant="primary"
			busy={adding || reading}
			disabled={!toMake.length}
			onclick={() => void add()}
			>{toMake.length
				? t(pluralKey('extensions.add_n_one', 'extensions.add_n_other', toMake.length), {
						count: formatNumber(toMake.length)
					})
				: t('extensions.import_add')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.sheet-intro,
	.ignored {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.preview {
		display: grid;
		gap: var(--space-3);
		margin-block-start: var(--space-4);
	}
</style>
