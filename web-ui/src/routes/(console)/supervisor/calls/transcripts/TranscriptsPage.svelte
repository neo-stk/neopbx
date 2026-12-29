<!--
  Transcripts (/transcripts): search what callers said in the voicemail
  messages and recordings the person may listen to (GET
  /api/speech/search): their own box and the shared boxes they are a member
  of, their own calls, and the departments voicemail.view and
  recording.view reach. The view is in the address (?q=&source=&page=). A
  click on a result opens its transcript and summary in a sheet.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { searchTranscripts, type SpeechHit } from '#lib/api/speech.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { appPath, link } from '#lib/nav.ts';
	import TranscriptPanel from '#lib/speech/TranscriptPanel.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import { searchable, searchViewFromParams, searchViewSearch, type SearchView } from '#lib/speech/speech.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';

	const PAGE_SIZE = 50;

	const view = $derived(searchViewFromParams(page.url.searchParams));

	let rows = $state.raw<SpeechHit[]>([]);
	let total = $state(0);
	let loading = $state(false);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		if (!searchable(v.q)) {
			rows = [];
			total = 0;
			loading = false;
			loadError = null;
			return;
		}
		loading = true;
		try {
			const result = await searchTranscripts({
				q: v.q,
				source: v.source,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.message ? err.message : t('speech.search_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void view.q;
		void view.source;
		void view.page;
		untrack(() => void load());
	});

	function show(next: SearchView) {
		const base = appPath(page.url.pathname);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`${base}${searchViewSearch(next)}`), {
			replace: true,
			reset: false
		});
	}

	let searchInput = $state(untrack(() => view.q));
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const value = searchInput.trim();
		if (value === untrack(() => view.q)) return;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => show({ ...untrack(() => view), q: value, page: 1 }), 300);
		return () => clearTimeout(searchTimer);
	});
	// Only a change of the search in the address may set the field: another
	// filter changing the address must not undo what is being typed.
	const viewSearched = $derived(view.q);
	$effect(() => {
		const value = viewSearched;
		untrack(() => {
			if (value !== searchInput.trim()) searchInput = value;
		});
	});

	const sourceOptions = $derived([
		{ value: '', label: t('speech.source_any') },
		{ value: 'voicemail', label: t('speech.source_voicemail') },
		{ value: 'recording', label: t('speech.source_recording') }
	]);

	let opened = $state<SpeechHit | null>(null);

	const fromText = (h: SpeechHit) => h.from_name || h.from_number || t('speech.unknown_caller');
	const toText = (h: SpeechHit) => [h.to_number, h.to_name].filter(Boolean).join(' ');

	const columns = $derived<Column<SpeechHit>[]>([
		{ id: 'at', label: t('speech.col_at'), cell: atCell, class: 'col-nowrap' },
		{ id: 'from', label: t('speech.col_from'), cell: fromCell, primary: true, minWidth: '9rem' },
		{ id: 'to', label: t('speech.col_to'), cell: toCell, minWidth: '8rem' },
		{ id: 'source', label: t('speech.col_source'), cell: sourceCell, class: 'col-nowrap' },
		{ id: 'snippet', label: t('speech.col_snippet'), cell: snippetCell, minWidth: '16rem' },
		{ id: 'length', label: t('speech.col_length'), cell: lengthCell, class: 'col-nowrap', align: 'num' }
	]);

	const emptyText = $derived(searchable(view.q) ? t('speech.search_empty') : t('speech.search_start'));
</script>

{#snippet atCell(h: SpeechHit)}<Time value={h.at} kind="dateTime" />{/snippet}
{#snippet fromCell(h: SpeechHit)}{fromText(h)}{/snippet}
{#snippet toCell(h: SpeechHit)}{toText(h)}{/snippet}
{#snippet sourceCell(h: SpeechHit)}{h.source === 'voicemail'
		? t('speech.source_voicemail_one')
		: t('speech.source_recording_one')}{/snippet}
{#snippet snippetCell(h: SpeechHit)}<span class="snippet">{h.snippet}</span>{/snippet}
{#snippet lengthCell(h: SpeechHit)}{formatClock(h.duration_ms / 1000)}{/snippet}
{#snippet openedAt()}{#if opened}<Time value={opened.at} kind="dateTime" />{/if}{/snippet}

<div class="page page-wide transcripts-page">
	<div class="page-head">
		<h1>{t('server.nav.transcripts')}</h1>
	</div>

	<section class="section" aria-labelledby="transcripts-title">
		<h2 id="transcripts-title" class="sr-only">{t('speech.search_results')}</h2>
		<Toolbar class="transcript-filters">
			{#snippet search()}<SearchField label={t('speech.search_label')} bind:value={searchInput} />{/snippet}
			<!-- Only recordings are searched while an admin is signed in as somebody -->
			{#if !session.impersonation}
				<Select
					class="source-filter"
					aria-label={t('speech.col_source')}
					options={sourceOptions}
					value={view.source}
					onchange={(e) => show({ ...view, source: e.currentTarget.value as SearchView['source'], page: 1 })}
				/>
			{/if}
		</Toolbar>
		{#if !loading && !loadError && searchable(view.q)}
			<div class="list-count" aria-live="polite">
				<CountLine
					text={t(pluralKey('speech.count_one', 'speech.count_other', total))}
					values={{ count: total }}
				/>
			</div>
		{/if}
		<Table
			{rows}
			{columns}
			key={(h) => `${h.source}:${h.source_id}`}
			label={t('speech.search_results')}
			onrowclick={(h) => (opened = h)}
			loading={loading && !rows.length}
			loadingText={t('speech.search_loading')}
			error={loadError}
			onretry={() => void load()}
			{emptyText}
		/>
		{#if total > PAGE_SIZE}
			<Pagination
				page={view.page}
				{total}
				pageSize={PAGE_SIZE}
				label={t('speech.pages')}
				onchange={(p) => show({ ...view, page: p })}
			/>
		{/if}
	</section>
</div>

{#if opened}
	<Sheet
		class="transcript-sheet"
		title={fromText(opened)}
		subtitle={opened.from_number && opened.from_name ? opened.from_number : undefined}
		onclose={() => (opened = null)}
	>
		<Facts
			label={t('speech.hit_facts')}
			items={[
				{ label: t('speech.col_at'), value: openedAt },
				{ label: t('speech.col_to'), value: toText(opened) },
				{ label: t('speech.col_length'), value: formatClock(opened.duration_ms / 1000) }
			]}
		/>
		<TranscriptPanel source={opened.source} id={opened.source_id} />
		{#snippet footer()}
			{#if opened?.source === 'voicemail'}
				<Button
					class="open-message"
					href={link(
						`/phone/voicemail/manage?box=${encodeURIComponent(opened.box_id)}&message=${encodeURIComponent(opened.source_id)}`
					)}>{t('speech.open_message')}</Button
				>
			{/if}
			<Button variant="primary" onclick={() => (opened = null)}>{t('common.close')}</Button>
		{/snippet}
	</Sheet>
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.transcripts-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.snippet {
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
</style>
