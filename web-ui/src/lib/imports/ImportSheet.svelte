<!--
  Import a CSV file: extensions, numbers and accounts share this sheet.
  Choosing the file sends it to the server's check (send with check), which
  reads it and says what would happen to each row; the preview shows every
  row with that, and the columns nothing reads. Import sends the file
  again. With refused rows the button imports only the good ones and says
  how many. A page gives the call, its columns and what rows without a
  value get (controls); a change of that checks the file again
  (dependsOn). A warning says why the import itself would be refused. The
  rows left out can be saved as a file, to correct and import.
-->
<script lang="ts" generics="T extends ImportRow">
	import { untrack, type Snippet } from 'svelte';
	import type { ImportAnswer, ImportMode, ImportRow } from '#lib/api/imports.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { refusedName, rowNotes } from './imports.ts';

	interface Props {
		title: string;
		intro: string;
		columns: Column<T>[];
		send: (file: File, mode: ImportMode) => Promise<ImportAnswer<T>>;
		/** What the controls say; another value checks the file again */
		dependsOn?: string;
		/** Fields for rows without a value */
		controls?: Snippet;
		onclose: () => void;
		onsaved: (answer: ImportAnswer<T>) => void;
	}

	let { title, intro, columns, send, dependsOn = '', controls, onclose, onsaved }: Props = $props();

	let files = $state<FileList | null>(null);
	let answer = $state.raw<ImportAnswer<T> | null>(null);
	let checking = $state(false);
	let importing = $state(false);
	let status = $state<{ message: string; tone: 'neutral' | 'error' }>({ message: '', tone: 'neutral' });

	$effect(() => {
		const file = files?.[0];
		void dependsOn;
		if (!file) return;
		untrack(() => void check(file));
	});

	const failed = (err: unknown) => {
		status = {
			message: err instanceof Error && err.message ? err.message : t('extensions.import_failed'),
			tone: 'error'
		};
	};

	let generation = 0;
	async function check(file: File) {
		const gen = ++generation;
		checking = true;
		answer = null;
		status = { message: t('extensions.import_reading'), tone: 'neutral' };
		try {
			const result = await send(file, { check: true });
			if (gen !== generation) return;
			answer = result;
			status = { message: '', tone: 'neutral' };
		} catch (err) {
			if (gen === generation) failed(err);
		} finally {
			if (gen === generation) checking = false;
		}
	}

	async function run() {
		const file = files?.[0];
		if (!file) return;
		importing = true;
		status = { message: '', tone: 'neutral' };
		try {
			const result = await send(file, left ? { good_rows: true } : {});
			toast.success(tn('imports.done_one', 'imports.done_other', result.created));
			onsaved(result);
			onclose();
		} catch (err) {
			failed(err);
		} finally {
			importing = false;
		}
	}

	function saveLeft(text: string) {
		const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }));
		const link = document.createElement('a');
		link.href = url;
		link.download = refusedName(files?.[0]?.name ?? '');
		link.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
	}

	const valid = $derived(answer?.valid ?? 0);
	const left = $derived(answer ? answer.read - answer.valid : 0);
	const notes = $derived(answer ? rowNotes(answer) : new Map<number, string[]>());
	const all = $derived<Column<T>[]>([
		{ id: 'row', label: t('imports.row'), cell: lineCell, align: 'num' },
		{ id: 'result', label: t('extensions.col_result'), cell: resultCell, minWidth: '14rem' },
		...columns
	]);
</script>

{#snippet lineCell(r: T)}{r.row}{/snippet}
{#snippet resultCell(r: T)}
	<Status
		tone={r.ok ? 'good' : 'danger'}
		label={r.ok ? t('extensions.result_made') : t('extensions.result_left_out')}
	/>
	{#each notes.get(r.row) ?? [] as note, i (i)}<span class="note">{note}</span>{/each}
{/snippet}

<Sheet
	class="import-sheet"
	{title}
	wide
	status={status.message}
	statusTone={status.tone === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !importing}
	{onclose}
>
	<p class="intro">{intro}</p>
	<Field label={t('extensions.import_file')} hint={t('imports.file_hint')}>
		{#snippet children(f)}<FilePicker {...f} accept=".csv,.txt,text/csv" bind:files />{/snippet}
	</Field>
	{@render controls?.()}
	{#if answer}
		<section class="preview" aria-label={t('extensions.preview')}>
			{#each answer.warnings as warning (warning.code)}
				<Notice tone="warning" message={warning.error} />
			{/each}
			{#if answer.ignored_columns.length}
				<p class="intro">
					{t('extensions.import_ignored', { columns: formatWords(answer.ignored_columns) })}
				</p>
			{/if}
			<div aria-live="polite">
				<CountLine
					text={t(
						left
							? pluralKey('imports.left_one', 'imports.left_other', left)
							: pluralKey('imports.all_one', 'imports.all_other', valid)
					)}
					values={{ count: valid, left }}
				/>
			</div>
			{#if answer.refused_file}
				{@const text = answer.refused_file}
				<div>
					<Button class="import-save-left" onclick={() => saveLeft(text)}>{t('imports.save_left')}</Button>
				</div>
			{/if}
			<Table rows={answer.rows} columns={all} key={(r) => String(r.row)} label={t('extensions.preview')} />
		</section>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button
			class="import-run"
			variant="primary"
			busy={importing || checking}
			disabled={!valid || !!answer?.warnings.length}
			onclick={() => void run()}
			>{valid ? tn('imports.run_one', 'imports.run_other', valid) : t('imports.run')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.intro {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.preview {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		margin-block-start: var(--space-4);
	}
	.preview .intro {
		margin: 0;
	}
	.note {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
