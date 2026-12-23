<!--
  What a prompt set says (GET /api/prompts?set_id=, prompt.view): every
  prompt of the catalogue in a language, with whether the set has its own
  recording of it. A prompt opens to listen to it, and with prompt.edit in
  the set's department to record it, upload it or go back to the sound
  pack (PromptSheet).
-->
<script lang="ts">
	import { page } from '$app/state';
	import type { PromptSet } from '#lib/api/announcements.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { getPromptSet, listPrompts, promptLanguages, type CataloguePrompt } from '#lib/api/prompts.ts';
	import { formatClock, formatNumber, languageName } from '#lib/i18n/format.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { GROUP_KEY, recorded, spoken } from '#lib/prompts/prompts.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, holdsIn } from '#lib/state/session.svelte.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import PromptSheet from './PromptSheet.svelte';

	const allowed = can('prompt.view');
	const id = $derived(page.params.id ?? '');
	const PAGE = 50;

	let set = $state.raw<PromptSet | null>(null);
	let setError = $state<string | null>(null);
	let languages = $state.raw<string[]>([]);
	let language = $state('');
	let words = $state('');
	let group = $state('');
	let source = $state<'' | 'custom'>('');
	let at = $state(1);
	let rows = $state.raw<CataloguePrompt[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let turn = $state(0);
	let open = $state.raw<CataloguePrompt | null>(null);

	const canEdit = $derived(!!set && canWrite('prompt.edit') && holdsIn('prompt.edit', set.department_id));

	$effect(() => {
		if (!allowed) return;
		void turn;
		const ctrl = new AbortController();
		Promise.all([getPromptSet(id, ctrl.signal), promptLanguages(ctrl.signal)]).then(
			([s, l]) => {
				set = s;
				languages = l;
				setError = null;
				if (!language) language = l.includes(i18n.lang) ? i18n.lang : (l[0] ?? '');
			},
			(err: unknown) => {
				if (!ctrl.signal.aborted)
					setError = err instanceof ApiError && err.message ? err.message : t('prompt_sets.load_failed');
			}
		);
		return () => ctrl.abort();
	});

	$effect(() => {
		void turn;
		if (!allowed || !language) return;
		const query = { set_id: id, language, group, search: words.trim(), source };
		const offset = (at - 1) * PAGE;
		const ctrl = new AbortController();
		// A moment for the next key of a search
		const wait = setTimeout(
			() => {
				loading = true;
				listPrompts({ ...query, limit: PAGE, offset }, ctrl.signal)
					.then(
						(p) => {
							rows = p.items;
							total = p.total;
							error = null;
							if (open) open = p.items.find((x) => x.key === open?.key) ?? open;
						},
						(err: unknown) => {
							if (!ctrl.signal.aborted) error = failureText(err, t('prompt_sets.load_failed')) ?? '';
						}
					)
					.finally(() => {
						if (!ctrl.signal.aborted) loading = false;
					});
			},
			query.search ? 250 : 0
		);
		return () => {
			clearTimeout(wait);
			ctrl.abort();
		};
	});

	const groupOptions = $derived([
		{ value: '', label: t('prompt_sets.all_topics') },
		...Object.entries(GROUP_KEY).map(([value, key]) => ({ value, label: t(key) }))
	]);
	const languageOptions = $derived(languages.map((l) => ({ value: l, label: languageName(l, l) })));

	const columns = $derived<Column<CataloguePrompt>[]>([
		{ id: 'prompt', label: t('callflows.item_prompt'), cell: promptCell, primary: true },
		{ id: 'recording', label: t('audit.target_recording'), cell: recordingCell, class: 'col-nowrap' }
	]);
</script>

{#snippet promptCell(p: CataloguePrompt)}{spoken(p)}<span class="cell-sub"
		>{t(GROUP_KEY[p.group] ?? 'callflows.item_prompt')}</span
	>{/snippet}
{#snippet recordingCell(p: CataloguePrompt)}
	{@const n = recorded(p)}
	{#if !n.own}<Empty word={t('ivr.prompt_set_none')} />{:else if n.all > 1}{formatNumber(
			n.own
		)}/{formatNumber(n.all)}{:else}{formatClock(Math.round((p.sounds[0]?.duration_ms ?? 0) / 1000))}{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if setError}
	<div class="page"><States kind="error" message={setError} onretry={() => (turn += 1)} /></div>
{:else if !set}
	<div class="page"><States kind="loading" message={t('music.loading')} /></div>
{:else}
	<div class="page page-wide prompt-set-page">
		<div class="page-head"><h1>{set.name}</h1></div>
		<Toolbar>
			{#snippet search()}<SearchField
					label={t('prompt_sets.search')}
					placeholder={t('prompt_sets.search')}
					bind:value={() => words, (v) => ((words = v), (at = 1))}
				/>{/snippet}
			<Select
				small
				width="medium"
				class="prompt-group"
				aria-label={t('prompt_sets.topic')}
				options={groupOptions}
				bind:value={() => group, (v) => ((group = v), (at = 1))}
			/>
			{#if languages.length > 1}
				<Select
					small
					width="medium"
					class="prompt-language"
					aria-label={t('ivr.greeting_language')}
					options={languageOptions}
					bind:value={() => language, (v) => ((language = v), (at = 1))}
				/>
			{/if}
			<SegmentedFilter
				label={t('audit.target_recording')}
				options={[
					{ value: '', label: t('supervisor.calls_filter_all') },
					{ value: 'custom', label: t('prompt_sets.own_recordings') }
				]}
				bind:value={() => source, (v) => ((source = v ?? ''), (at = 1))}
			/>
		</Toolbar>
		<Table
			{rows}
			{columns}
			key={(p) => p.key}
			onrowclick={(p) => (open = p)}
			label={t('audit.area_prompt')}
			loading={loading && !rows.length}
			loadingText={t('music.loading')}
			{error}
			onretry={() => (turn += 1)}
			emptyText={source && !words && !group
				? t('announcements.no_recording')
				: t('webcaller.contacts.no_match')}
		/>
		{#if total > PAGE}
			<Pagination bind:page={at} {total} pageSize={PAGE} label={t('audit.area_prompt')} />
		{/if}
	</div>
	{#if open}
		<PromptSheet
			set={set.id}
			prompt={open}
			{language}
			editable={canEdit}
			onclose={() => (open = null)}
			onchanged={() => (turn += 1)}
		/>
	{/if}
{/if}

<style>
	.prompt-set-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.prompt-set-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
