<!--
  Supervisor > Calls (/supervisor/calls): calm, scannable call log uniting
  calls, recordings and transcript search under the Rail Calls entry (with
  Faxes as the sibling tab). Clicking any call opens its full Call detail page
  at /supervisor/calls/[id]. Loads once per view change and listens to
  call.ended over /ws/console-events (no polling loop).
-->
<script lang="ts">
	import Icon from '#lib/ui/Icon.svelte';
	import { allBoxes } from '#lib/api/fax.ts';
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { callFilters, exportCalls, listCalls, type Call, type CallFilters } from '#lib/api/calls.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { getRecording, listRecordings, type Recording } from '#lib/api/recordings.ts';
	import { searchTranscripts, type SpeechHit } from '#lib/api/speech.ts';
	import { DIRECTION_KEY, OUTCOME_KEY, textDir } from '#lib/calls/calllog.ts';
	import { formatClock, formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { i18n, pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { appPath, link } from '#lib/nav.ts';
	import { partyText, playable, shownState, stateTone, STATE_KEY } from '#lib/recordings/recordings.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { searchable } from '#lib/speech/speech.ts';
	import TranscriptPanel from '#lib/speech/TranscriptPanel.svelte';
	import { HeldPushes } from '#lib/state/held-pushes.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import {
		EMPTY_SUPERVISOR_CALLS_VIEW,
		callDurationSeconds,
		callNameLookupFrom,
		callPrimaryParty,
		callRowSummaryParts,
		formatCallClock,
		hasAdvancedCallFilters,
		isMissedCall,
		isSupervisorCallsFiltered,
		supervisorCallsQuery,
		supervisorCallsViewFromParams,
		supervisorCallsViewSearch,
		type SupervisorCallsView,
		type TranscriptSourceFilter
	} from '#lib/supervisor/calls-view.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import NewEntries from '#lib/ui/NewEntries.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import RecordingSheet from './recordings/RecordingSheet.svelte';

	const PAGE_SIZE = 50;

	const canSeeCalls = $derived(can('call.view'));
	const canSeeRecordings = $derived(can('recording.view'));
	const canSeeTranscripts = $derived(can('recording.view') || can('voicemail.view'));
	const canDeleteRecording = $derived(canWrite('recording.delete'));
	const allowed = $derived(canSeeCalls || canSeeRecordings || canSeeTranscripts);

	const view = $derived(supervisorCallsViewFromParams(page.url.searchParams));
	const mode = $derived<'calls' | 'recordings' | 'transcripts'>(
		view.transcript || (!canSeeCalls && !canSeeRecordings && canSeeTranscripts)
			? 'transcripts'
			: !canSeeCalls && canSeeRecordings
				? 'recordings'
				: 'calls'
	);

	let searchInput = $state(untrack(() => view.q));
	let moreOpen = $state(untrack(() => hasAdvancedCallFilters(view)));

	function show(next: SupervisorCallsView, push = true) {
		const base = appPath(page.url.pathname);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`${base}${supervisorCallsViewSearch(next)}`), { replace: !push, reset: false });
	}

	// Keep debounced search box synced with URL
	$effect(() => {
		const trimmed = searchInput.trim();
		if (trimmed === untrack(() => view.q)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), q: trimmed, page: 1 }, false), 280);
		return () => clearTimeout(timer);
	});
	// Only a change of the search in the address may set the field: another
	// filter changing the address must not undo what is being typed.
	const viewSearched = $derived(view.q);
	$effect(() => {
		const q = viewSearched;
		untrack(() => {
			if (searchInput.trim() !== q) searchInput = q;
		});
	});
	$effect(() => {
		if (hasAdvancedCallFilters(view)) moreOpen = true;
	});

	/* ── Calls data ── */

	let rows = $state.raw<Call[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let callsGen = 0;

	async function loadCalls() {
		if (!canSeeCalls) {
			rows = [];
			total = 0;
			loading = false;
			return;
		}
		const gen = ++callsGen;
		const v = view;
		loading = true;
		try {
			const res = await listCalls({
				...supervisorCallsQuery(v),
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== callsGen) return;
			rows = res.items;
			total = res.total;
			loadError = null;
		} catch (err) {
			if (gen !== callsGen) return;
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.list_failed');
		} finally {
			if (gen === callsGen) loading = false;
		}
	}

	/* ── Recordings-only fallback (roles with recording.view but no call.view) ── */

	let recRows = $state.raw<Recording[]>([]);
	let recTotal = $state(0);
	let recLoading = $state(false);
	let recError = $state<string | null>(null);
	let openedRec = $state<Recording | null>(null);
	let recGen = 0;

	async function loadRecordingsOnly() {
		const gen = ++recGen;
		const v = view;
		recLoading = true;
		try {
			const res = await listRecordings({
				number: v.q,
				direction: v.direction,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== recGen) return;
			recRows = res.items;
			recTotal = res.total;
			recError = null;
		} catch (err) {
			if (gen !== recGen) return;
			recError = err instanceof ApiError && err.status === 403 ? err.message : t('recordings.list_failed');
		} finally {
			if (gen === recGen) recLoading = false;
		}
	}

	/* ── Transcript search mode ── */

	let hits = $state.raw<SpeechHit[]>([]);
	let hitsTotal = $state(0);
	let hitsLoading = $state(false);
	let hitsError = $state<string | null>(null);
	let openedHit = $state<SpeechHit | null>(null);
	let openedHitCallId = $state<string | null>(null);
	let hitsGen = 0;

	async function loadTranscripts() {
		const gen = ++hitsGen;
		const v = view;
		if (!searchable(v.q)) {
			hits = [];
			hitsTotal = 0;
			hitsLoading = false;
			hitsError = null;
			return;
		}
		hitsLoading = true;
		try {
			const res = await searchTranscripts({
				q: v.q,
				source: v.source,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== hitsGen) return;
			hits = res.items;
			hitsTotal = res.total;
			hitsError = null;
		} catch (err) {
			if (gen !== hitsGen) return;
			hitsError = err instanceof ApiError && err.message ? err.message : t('speech.search_failed');
		} finally {
			if (gen === hitsGen) hitsLoading = false;
		}
	}

	async function openHit(hit: SpeechHit) {
		openedHit = hit;
		openedHitCallId = null;
		if (hit.source === 'recording' && canSeeCalls) {
			try {
				const rec = await getRecording(hit.source_id);
				if (openedHit?.source_id === hit.source_id && rec.call_id) {
					openedHitCallId = rec.call_id;
				}
			} catch {
				// Leave openedHitCallId null when recording lookup is unavailable
			}
		}
	}

	// Load active mode when URL or mode changes
	$effect(() => {
		if (!allowed) {
			loading = false;
			return;
		}
		const m = mode;
		void view;
		untrack(() => {
			if (m === 'transcripts') void loadTranscripts();
			else if (m === 'recordings') void loadRecordingsOnly();
			else void loadCalls();
		});
	});

	// Filter choices (loaded once for Calls mode)
	let filters = $state.raw<CallFilters | null>(null);
	$effect(() => {
		if (!canSeeCalls) return;
		untrack(() => {
			callFilters().then(
				(f) => (filters = f),
				() => (filters = null)
			);
		});
	});
	// The names of the fax boxes in reach, for fax calls; read once a fax call shows
	let faxBoxNames = $state.raw(new Map<string, string>());
	let faxBoxesAsked = false;
	$effect(() => {
		if (faxBoxesAsked || !rows.some((c) => c.kind === 'fax')) return;
		faxBoxesAsked = true;
		allBoxes().then(
			(boxes) => (faxBoxNames = new Map(boxes.map((b) => [b.id, b.name]))),
			() => {}
		);
	});
	const names = $derived({
		...callNameLookupFrom(filters),
		faxBox: (id: string) => faxBoxNames.get(id) ?? ''
	});
	const quickQueues = $derived((filters?.queues ?? []).slice(0, 3));

	// Live call.ended updates over WebSocket (zero polling loop)
	let listEl = $state<HTMLElement | null>(null);
	const held = new HeldPushes(async () => {
		const from = held.begin();
		await loadCalls();
		held.loaded(from);
	});
	let reloadTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		if (!canSeeCalls) return;
		const off = onConsoleEvents((e) => {
			if (e.type !== 'call.ended' || untrack(() => view.page) !== 1 || untrack(() => mode) !== 'calls') {
				return;
			}
			clearTimeout(reloadTimer);
			reloadTimer = setTimeout(() => held.push(), 1500);
		});
		return () => {
			off();
			clearTimeout(reloadTimer);
		};
	});

	/* ── Export CSV ── */

	let exporting = $state(false);
	let exportMessage = $state('');
	let exportTone = $state<'ok' | 'error'>('ok');

	async function onExportCsv() {
		if (exporting) return;
		exporting = true;
		exportMessage = '';
		try {
			const file = await exportCalls(supervisorCallsQuery(view));
			const url = URL.createObjectURL(new Blob([file.text], { type: 'text/csv;charset=utf-8' }));
			const a = document.createElement('a');
			a.href = url;
			a.download = file.name;
			document.body.append(a);
			a.click();
			a.remove();
			setTimeout(() => URL.revokeObjectURL(url), 10_000);
			exportTone = 'ok';
			exportMessage = t(pluralKey('calls.exported_one', 'calls.exported_other', file.rows), {
				count: formatNumber(file.rows)
			});
		} catch (err) {
			exportTone = 'error';
			exportMessage = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.export_failed');
		} finally {
			exporting = false;
		}
	}

	/* ── Chip actions ── */

	const allChipActive = $derived(
		mode === 'calls' && !view.missed && !view.recorded && !view.queue && !view.transcript
	);
	const advancedCount = $derived(
		[view.direction, view.outcome, view.extension, view.department, view.trunk, view.from, view.to].filter(
			Boolean
		).length
	);
	const filtered = $derived(isSupervisorCallsFiltered(view));

	function selectAll() {
		show({ ...view, missed: false, recorded: false, transcript: false, source: '', queue: '', page: 1 });
	}
	function toggleMissed() {
		show({ ...view, missed: !view.missed, transcript: false, source: '', page: 1 });
	}
	function toggleRecorded() {
		show({ ...view, recorded: !view.recorded, transcript: false, source: '', page: 1 });
	}
	function toggleQueue(queueId: string) {
		show({
			...view,
			queue: view.queue === queueId ? '' : queueId,
			transcript: false,
			source: '',
			page: 1
		});
	}
	function toggleTranscripts() {
		if (view.transcript) {
			show({ ...view, transcript: false, source: '', page: 1 });
		} else {
			show({
				...EMPTY_SUPERVISOR_CALLS_VIEW,
				q: view.q,
				transcript: true,
				source: view.source,
				page: 1
			});
		}
	}
	function setTranscriptSource(source: TranscriptSourceFilter) {
		show({ ...view, transcript: true, source, page: 1 });
	}
	function clearAllFilters() {
		searchInput = '';
		moreOpen = false;
		show(EMPTY_SUPERVISOR_CALLS_VIEW);
	}

	const directionOptions = $derived([
		{ value: '', label: t('calls.direction_any') },
		...Object.entries(DIRECTION_KEY).map(([value, key]) => ({ value, label: t(key) }))
	]);
	const outcomeOptions = $derived([
		{ value: '', label: t('calls.outcome_any') },
		...Object.entries(OUTCOME_KEY).map(([value, key]) => ({ value, label: t(key) }))
	]);

	const hitFrom = (h: SpeechHit) => h.from_name || phoneText(h.from_number) || t('speech.unknown_caller');
	const hitTo = (h: SpeechHit) => [phoneText(h.to_number), h.to_name].filter(Boolean).join(' ');
</script>

{#snippet openedHitAt()}{#if openedHit}<Time value={openedHit.at} kind="dateTime" />{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide calls-page" data-lang={i18n.lang}>
		<div class="page-head">
			<h1>{t('server.nav.call_log')}</h1>
			{#if mode === 'calls'}
				<div class="page-actions">
					<button type="button" class="rail-btn" disabled={exporting} onclick={() => void onExportCsv()}>
						<svg
							viewBox="0 0 24 24"
							width="15"
							height="15"
							fill="none"
							stroke="currentColor"
							stroke-width="1.8"
							stroke-linecap="round"
							stroke-linejoin="round"
							aria-hidden="true"
						>
							<path d="M12 3v12m0 0-4-4m4 4 4-4M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2" />
						</svg>
						{t('calls.export')}
					</button>
				</div>
			{/if}
		</div>

		{#if exportMessage}
			<FormStatus message={exportMessage} tone={exportTone} />
		{/if}

		<!-- Calm toolbar: pill search on left, filter chips on right -->
		<div class="calls-toolbar">
			<div class="calls-search">
				<svg
					class="search-ic"
					viewBox="0 0 24 24"
					width="16"
					height="16"
					fill="none"
					stroke="currentColor"
					stroke-width="1.8"
					stroke-linecap="round"
					stroke-linejoin="round"
					aria-hidden="true"
				>
					<circle cx="11" cy="11" r="7" />
					<path d="m20 20-3.5-3.5" />
				</svg>
				<label class="sr-only" for="sup-calls-search">
					{mode === 'transcripts' ? t('speech.search_label') : t('supervisor.calls_search_placeholder')}
				</label>
				<input
					id="sup-calls-search"
					type="search"
					bind:value={searchInput}
					placeholder={mode === 'transcripts'
						? t('speech.search_label')
						: t('supervisor.calls_search_placeholder')}
					autocomplete="off"
				/>
			</div>

			<div class="filter-chips" role="group" aria-label={t('supervisor.calls_filters_label')}>
				{#if canSeeCalls}
					<button
						type="button"
						class={['chip', allChipActive && 'is-active']}
						aria-pressed={allChipActive}
						onclick={selectAll}
					>
						{t('supervisor.calls_filter_all')}
					</button>
					<button
						type="button"
						class={['chip', mode === 'calls' && view.missed && 'is-active']}
						aria-pressed={mode === 'calls' && view.missed}
						onclick={toggleMissed}
					>
						{t('supervisor.calls_filter_missed')}
					</button>
					{#if canSeeRecordings || view.recorded}
						<button
							type="button"
							class={['chip', mode === 'calls' && view.recorded && 'is-active']}
							aria-pressed={mode === 'calls' && view.recorded}
							onclick={toggleRecorded}
						>
							{t('supervisor.calls_filter_recorded')}
						</button>
					{/if}
					{#each quickQueues as q (q.id)}
						<button
							type="button"
							class={['chip', mode === 'calls' && view.queue === q.id && 'is-active']}
							aria-pressed={mode === 'calls' && view.queue === q.id}
							onclick={() => toggleQueue(q.id)}
						>
							{q.name}
						</button>
					{/each}
				{/if}
				{#if canSeeTranscripts}
					<button
						type="button"
						class={['chip', mode === 'transcripts' && 'is-active']}
						aria-pressed={mode === 'transcripts'}
						onclick={toggleTranscripts}
					>
						{t('server.nav.transcripts')}
					</button>
				{/if}
				{#if mode === 'calls'}
					<button
						type="button"
						class={['chip', (moreOpen || advancedCount > 0) && 'is-active']}
						aria-expanded={moreOpen}
						aria-controls="calls-more-filters"
						onclick={() => (moreOpen = !moreOpen)}
					>
						{advancedCount > 0
							? t('supervisor.calls_more_filters_count', { count: formatNumber(advancedCount) })
							: t('supervisor.calls_more_filters')}
					</button>
				{/if}
			</div>
		</div>

		{#if mode === 'calls' && moreOpen}
			<div id="calls-more-filters" class="adv-filters">
				<label class="adv-field">
					<span>{t('calls.col_direction')}</span>
					<select
						aria-label={t('calls.col_direction')}
						value={view.direction}
						onchange={(e) => show({ ...view, direction: e.currentTarget.value, page: 1 })}
					>
						{#each directionOptions as opt (opt.value)}
							<option value={opt.value}>{opt.label}</option>
						{/each}
					</select>
				</label>

				<label class="adv-field">
					<span>{t('calls.col_outcome')}</span>
					<select
						aria-label={t('calls.col_outcome')}
						value={view.outcome}
						onchange={(e) => show({ ...view, outcome: e.currentTarget.value, page: 1 })}
					>
						{#each outcomeOptions as opt (opt.value)}
							<option value={opt.value}>{opt.label}</option>
						{/each}
					</select>
				</label>

				{#if (filters?.extensions.length ?? 0) > 1}
					<label class="adv-field">
						<span>{t('calls.extension')}</span>
						<select
							aria-label={t('calls.extension')}
							value={view.extension}
							onchange={(e) => show({ ...view, extension: e.currentTarget.value, page: 1 })}
						>
							<option value="">{t('calls.extension_any')}</option>
							{#each filters?.extensions ?? [] as x (x.id)}
								<option value={x.id}>{x.number ? `${x.number} ${x.name}` : x.name}</option>
							{/each}
						</select>
					</label>
				{/if}

				{#if (filters?.departments.length ?? 0) > 1}
					<label class="adv-field">
						<span>{t('calls.department')}</span>
						<select
							aria-label={t('calls.department')}
							value={view.department}
							onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
						>
							<option value="">{t('calls.department_any')}</option>
							{#each filters?.departments ?? [] as d (d.id)}
								<option value={d.id}>{d.name}</option>
							{/each}
						</select>
					</label>
				{/if}

				{#if (filters?.trunks.length ?? 0) > 0}
					<label class="adv-field">
						<span>{t('calls.col_trunk')}</span>
						<select
							aria-label={t('calls.col_trunk')}
							value={view.trunk}
							onchange={(e) => show({ ...view, trunk: e.currentTarget.value, page: 1 })}
						>
							<option value="">{t('calls.trunk_any')}</option>
							{#each filters?.trunks ?? [] as tr (tr.id)}
								<option value={tr.id}>{tr.name}</option>
							{/each}
						</select>
					</label>
				{/if}

				{#if (filters?.queues?.length ?? 0) > 3}
					<label class="adv-field">
						<span>{t('supervisor.path_queue')}</span>
						<select
							aria-label={t('supervisor.path_queue')}
							value={view.queue}
							onchange={(e) => show({ ...view, queue: e.currentTarget.value, page: 1 })}
						>
							<option value="">{t('supervisor.calls_queue_any')}</option>
							{#each filters?.queues ?? [] as q (q.id)}
								<option value={q.id}>{q.number ? `${q.name} ${q.number}` : q.name}</option>
							{/each}
						</select>
					</label>
				{/if}

				<label class="adv-field">
					<span>{t('calls.from')}</span>
					<input
						type="date"
						aria-label={t('calls.from')}
						value={view.from}
						onchange={(e) => show({ ...view, from: e.currentTarget.value, page: 1 })}
					/>
				</label>

				<label class="adv-field">
					<span>{t('calls.to')}</span>
					<input
						type="date"
						aria-label={t('calls.to')}
						value={view.to}
						onchange={(e) => show({ ...view, to: e.currentTarget.value, page: 1 })}
					/>
				</label>

				{#if filtered}
					<div class="adv-actions">
						<button type="button" class="rail-btn sm" onclick={clearAllFilters}>
							{t('calls.filters_clear')}
						</button>
					</div>
				{/if}
			</div>
		{/if}

		<!-- MODE 1: Unified Supervisor Calls list -->
		{#if mode === 'calls'}
			<NewEntries {held} focus={() => listEl} />

			{#if loading && rows.length === 0}
				<div class="list-rows" aria-busy="true">
					{#each [0, 1, 2, 3, 4, 5] as idx (idx)}
						<div class="skel-call-row">
							<span class="skel-dot"></span>
							<div class="skel-lines">
								<span class="skel-bar w-main"></span>
								<span class="skel-bar w-sub"></span>
							</div>
							<span class="skel-bar w-time"></span>
						</div>
					{/each}
				</div>
			{:else if loadError}
				<div class="state-box" role="alert">
					<p>{loadError}</p>
					<button type="button" class="rail-btn" onclick={() => void loadCalls()}>
						{t('errors.try_again')}
					</button>
				</div>
			{:else if rows.length === 0}
				<div class="state-box">
					<p>{filtered ? t('calls.none_match') : t('calls.empty')}</p>
					{#if filtered}
						<button type="button" class="rail-btn" onclick={clearAllFilters}>
							{t('calls.filters_clear')}
						</button>
					{/if}
				</div>
			{:else}
				{#if filtered}
					<div class="list-meta" aria-live="polite">
						<span class="num">
							{t(pluralKey('calls.count_one', 'calls.count_other', total), {
								count: formatNumber(total)
							})}
						</span>
						<button type="button" class="clear-link" onclick={clearAllFilters}>
							{t('calls.filters_clear')}
						</button>
					</div>
				{/if}

				<div class="list-rows" bind:this={listEl} tabindex="-1">
					{#each rows as c (c.id)}
						{@const primary = callPrimaryParty(c, t('calls.anonymous'), t('calls.help_line'))}
						{@const fax = c.kind === 'fax'}
						{@const missed = !fax && isMissedCall(c)}
						{@const subParts = callRowSummaryParts(c, names, t)}
						{@const durSec = callDurationSeconds(c)}
						<a
							class="list-row"
							href={link(`/supervisor/calls/${encodeURIComponent(c.id)}`)}
							data-call-id={c.id}
						>
							<span
								class={['dir-ic', missed && 'is-missed']}
								title={fax
									? t('fax.call_fax')
									: missed
										? t('supervisor.calls_filter_missed')
										: t(DIRECTION_KEY[c.direction] ?? 'calls.direction_inbound')}
								aria-hidden="true"
							>
								{#if fax}
									<Icon name="fax" />
								{:else if missed}
									<svg
										viewBox="0 0 24 24"
										width="16"
										height="16"
										fill="none"
										stroke="currentColor"
										stroke-width="2"
										stroke-linecap="round"
										stroke-linejoin="round"
									>
										<path d="M4 9l6 6 10-10" />
										<path d="M14 5h6v6" />
									</svg>
								{:else if c.direction === 'outbound' || c.direction === 'emergency'}
									<svg
										viewBox="0 0 24 24"
										width="16"
										height="16"
										fill="none"
										stroke="currentColor"
										stroke-width="1.8"
										stroke-linecap="round"
										stroke-linejoin="round"
									>
										<path d="M7 17 17 7" />
										<path d="M9 7h8v8" />
									</svg>
								{:else if c.direction === 'internal'}
									<svg
										viewBox="0 0 24 24"
										width="16"
										height="16"
										fill="none"
										stroke="currentColor"
										stroke-width="1.8"
										stroke-linecap="round"
										stroke-linejoin="round"
									>
										<path d="M7 16l-4-4 4-4" />
										<path d="M17 8l4 4-4 4" />
										<path d="M3 12h18" />
									</svg>
								{:else}
									<svg
										viewBox="0 0 24 24"
										width="16"
										height="16"
										fill="none"
										stroke="currentColor"
										stroke-width="1.8"
										stroke-linecap="round"
										stroke-linejoin="round"
									>
										<path d="M17 7 7 17" />
										<path d="M15 17H7V9" />
									</svg>
								{/if}
							</span>

							<span class="row-main">
								<span class="row-top">
									<strong class="row-name">
										<bdi dir={textDir(primary.name)}>{primary.name}</bdi>
									</strong>
									{#if primary.number}
										<span class="row-num num"><bdi dir="ltr">{primary.number}</bdi></span>
									{/if}
								</span>
								{#if subParts.length > 0}
									<span class="row-sub">{joinParts(subParts)}</span>
								{/if}
							</span>

							<span class="row-right">
								<span class="row-dur num">{formatCallClock(durSec)}</span>
								<span class="row-time"><Time value={c.started_at} /></span>
							</span>

							<span class="row-chev" aria-hidden="true">
								<svg
									viewBox="0 0 24 24"
									width="16"
									height="16"
									fill="none"
									stroke="currentColor"
									stroke-width="1.8"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<path d="m9 6 6 6-6 6" />
								</svg>
							</span>
						</a>
					{/each}
				</div>

				{#if total > PAGE_SIZE}
					<Pagination
						page={view.page}
						pageSize={PAGE_SIZE}
						{total}
						onchange={(p) => show({ ...view, page: p })}
					/>
				{/if}
			{/if}

			<!-- MODE 2: Recordings-only fallback (roles with recording.view but no call.view) -->
		{:else if mode === 'recordings'}
			{#if recLoading && recRows.length === 0}
				<div class="list-rows" aria-busy="true">
					{#each [0, 1, 2] as idx (idx)}
						<div class="skel-call-row">
							<span class="skel-dot"></span>
							<div class="skel-lines"><span class="skel-bar w-main"></span></div>
						</div>
					{/each}
				</div>
			{:else if recError}
				<div class="state-box" role="alert">
					<p>{recError}</p>
					<button type="button" class="rail-btn" onclick={() => void loadRecordingsOnly()}>
						{t('errors.try_again')}
					</button>
				</div>
			{:else if recRows.length === 0}
				<div class="state-box">
					<p>{t('recordings.empty')}</p>
				</div>
			{:else}
				<div class="list-meta" aria-live="polite" hidden={recTotal <= PAGE_SIZE}>
					<span class="num">
						{t(pluralKey('recordings.count_one', 'recordings.count_other', recTotal), {
							count: formatNumber(recTotal)
						})}
					</span>
				</div>
				<div class="list-rows">
					{#each recRows as r (r.id)}
						<button type="button" class="list-row list-row-btn" onclick={() => (openedRec = r)}>
							<span class="dir-ic" aria-hidden="true">
								<svg
									viewBox="0 0 24 24"
									width="16"
									height="16"
									fill="none"
									stroke="currentColor"
									stroke-width="1.8"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<circle cx="12" cy="12" r="9" />
									<polygon points="10 8 16 12 10 16 10 8" fill="currentColor" stroke="none" />
								</svg>
							</span>
							<span class="row-main">
								<span class="row-top">
									<strong class="row-name">{partyText(r.from)}</strong>
									<span class="row-num">{partyText(r.to)}</span>
								</span>
								<span class="row-sub">
									<Status tone={stateTone(shownState(r))} label={t(STATE_KEY[shownState(r)])} />
								</span>
							</span>
							<span class="row-right">
								<span class="row-dur num">{formatClock(r.duration_ms / 1000, { pad: true })}</span>
								<span class="row-time"><Time value={r.started_at} /></span>
							</span>
							<span class="row-chev" aria-hidden="true">
								<svg
									viewBox="0 0 24 24"
									width="16"
									height="16"
									fill="none"
									stroke="currentColor"
									stroke-width="1.8"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<path d="m9 6 6 6-6 6" />
								</svg>
							</span>
						</button>
					{/each}
				</div>
				{#if recTotal > PAGE_SIZE}
					<Pagination
						page={view.page}
						pageSize={PAGE_SIZE}
						total={recTotal}
						onchange={(p) => show({ ...view, page: p })}
					/>
				{/if}
			{/if}

			<!-- MODE 3: Transcript search across recordings and voicemail -->
		{:else}
			<!-- Only recordings are searched while an admin is signed in as somebody -->
			{#if !session.impersonation}
				<div class="source-bar" role="group" aria-label={t('speech.col_source')}>
					{#each [{ value: '' as TranscriptSourceFilter, label: t('speech.source_any') }, { value: 'recording' as TranscriptSourceFilter, label: t('speech.source_recording') }, { value: 'voicemail' as TranscriptSourceFilter, label: t('speech.source_voicemail') }] as opt (opt.value)}
						<button
							type="button"
							class={['chip', view.source === opt.value && 'is-active']}
							aria-pressed={view.source === opt.value}
							onclick={() => setTranscriptSource(opt.value)}
						>
							{opt.label}
						</button>
					{/each}
				</div>
			{/if}

			{#if hitsLoading && hits.length === 0}
				<div class="list-rows" aria-busy="true">
					{#each [0, 1, 2] as idx (idx)}
						<div class="skel-call-row">
							<span class="skel-dot"></span>
							<div class="skel-lines">
								<span class="skel-bar w-main"></span>
								<span class="skel-bar w-sub"></span>
							</div>
						</div>
					{/each}
				</div>
			{:else if hitsError}
				<div class="state-box" role="alert">
					<p>{hitsError}</p>
					<button type="button" class="rail-btn" onclick={() => void loadTranscripts()}>
						{t('errors.try_again')}
					</button>
				</div>
			{:else if !searchable(view.q)}
				<div class="state-box">
					<p>{t('speech.search_start')}</p>
				</div>
			{:else if hits.length === 0}
				<div class="state-box">
					<p>{t('speech.search_empty')}</p>
				</div>
			{:else}
				<div class="list-meta" aria-live="polite">
					<span class="num">
						{t(pluralKey('speech.count_one', 'speech.count_other', hitsTotal), {
							count: formatNumber(hitsTotal)
						})}
					</span>
				</div>
				<div class="list-rows">
					{#each hits as h (`${h.source}:${h.source_id}`)}
						<button type="button" class="list-row list-row-btn" onclick={() => void openHit(h)}>
							<span class="dir-ic" aria-hidden="true">
								<svg
									viewBox="0 0 24 24"
									width="16"
									height="16"
									fill="none"
									stroke="currentColor"
									stroke-width="1.8"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
								</svg>
							</span>
							<span class="row-main">
								<span class="row-top">
									<strong class="row-name">{hitFrom(h)}</strong>
									<span class="row-num">
										{h.source === 'voicemail'
											? t('speech.source_voicemail_one')
											: t('speech.source_recording_one')}
									</span>
								</span>
								<span class="row-sub row-snippet">{h.snippet}</span>
							</span>
							<span class="row-right">
								<span class="row-dur num">{formatClock(h.duration_ms / 1000, { pad: true })}</span>
								<span class="row-time"><Time value={h.at} /></span>
							</span>
							<span class="row-chev" aria-hidden="true">
								<svg
									viewBox="0 0 24 24"
									width="16"
									height="16"
									fill="none"
									stroke="currentColor"
									stroke-width="1.8"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<path d="m9 6 6 6-6 6" />
								</svg>
							</span>
						</button>
					{/each}
				</div>
				{#if hitsTotal > PAGE_SIZE}
					<Pagination
						page={view.page}
						pageSize={PAGE_SIZE}
						total={hitsTotal}
						onchange={(p) => show({ ...view, page: p })}
					/>
				{/if}
			{/if}
		{/if}
	</div>

	{#if openedRec}
		<RecordingSheet
			recording={openedRec}
			extensionName={(id) => names.extension(id) || id}
			canDelete={canDeleteRecording && playable(openedRec) ? true : canDeleteRecording}
			onclose={() => (openedRec = null)}
			onchanged={() => {
				openedRec = null;
				void loadRecordingsOnly();
			}}
		/>
	{/if}

	{#if openedHit}
		<Sheet title={hitFrom(openedHit)} onclose={() => (openedHit = null)}>
			<Facts
				items={[
					{ label: t('speech.col_at'), value: openedHitAt },
					{ label: t('speech.col_to'), value: hitTo(openedHit) },
					{
						label: t('speech.col_source'),
						value:
							openedHit.source === 'voicemail'
								? t('speech.source_voicemail_one')
								: t('speech.source_recording_one')
					},
					{ label: t('speech.col_length'), value: formatClock(openedHit.duration_ms / 1000) }
				]}
			/>
			<TranscriptPanel source={openedHit.source} id={openedHit.source_id} />
			{#snippet footer()}
				{#if openedHit?.source === 'voicemail' && openedHit.box_id}
					<Button href={link(`/phone/voicemail/manage?box=${encodeURIComponent(openedHit.box_id)}`)}>
						{t('speech.open_message')}
					</Button>
				{:else if openedHitCallId}
					<Button href={link(`/supervisor/calls/${encodeURIComponent(openedHitCallId)}`)}>
						{t('supervisor.calls_open_call')}
					</Button>
				{/if}
				<Button onclick={() => (openedHit = null)}>{t('common.close')}</Button>
			{/snippet}
		</Sheet>
	{/if}
{/if}

<style>
	.calls-page {
		gap: 16px;
	}
	.page-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 16px;
		flex-wrap: wrap;
	}
	.page-head h1 {
		font-family: var(--np-font-display);
		font-size: 28px;
		font-weight: 600;
		letter-spacing: -0.02em;
		line-height: 1.15;
		color: var(--np-ink);
		margin: 0;
	}
	.page-actions {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	/* A text button like the kit's */
	.rail-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		min-height: var(--control-h);
		padding: 0 var(--control-pad-x);
		border: 1px solid transparent;
		border-radius: var(--btn-radius);
		background: var(--btn-bg);
		color: var(--btn-ink);
		font: inherit;
		font-size: 13px;
		font-weight: var(--control-weight);
		text-decoration: none;
		cursor: pointer;
		white-space: nowrap;
		transition:
			background 0.12s ease,
			border-color 0.12s ease;
	}
	.rail-btn:hover:not(:disabled) {
		background: var(--btn-hover-bg);
	}
	@media (forced-colors: active) {
		.rail-btn {
			border-color: ButtonText;
		}
	}
	.rail-btn:disabled {
		opacity: 0.55;
		cursor: default;
	}
	.rail-btn.sm {
		min-height: var(--control-h-sm);
		padding: 0 var(--control-pad-x-sm);
		font-size: 13px;
	}

	/* Toolbar */
	.calls-toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		flex-wrap: wrap;
	}
	.calls-search {
		position: relative;
		flex: 0 1 320px;
		min-width: 220px;
		max-width: 100%;
	}
	.calls-search .search-ic {
		position: absolute;
		inset-inline-start: 12px;
		top: 50%;
		transform: translateY(-50%);
		color: var(--np-ink-2);
		pointer-events: none;
	}
	.calls-search input {
		width: 100%;
		height: var(--control-h);
		padding-block: 0;
		padding-inline: 36px 14px;
		border: var(--field-bw) solid var(--field-line);
		border-radius: var(--field-radius);
		background: var(--field-bg);
		color: var(--np-ink);
		font: inherit;
		font-size: 14px;
	}
	.calls-search input:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.filter-chips,
	.source-bar {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 4px;
	}
	/* Filters like the kit's segmented control: the chosen ones underlined
	   in ink, hover darkens the ink */
	.chip {
		position: relative;
		min-height: var(--control-h);
		padding: 0 var(--control-pad-x);
		border: 0;
		border-radius: var(--seg-radius);
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		font-size: 13px;
		font-weight: var(--control-weight);
		cursor: pointer;
		white-space: nowrap;
		transition: color var(--motion);
	}
	.chip:hover {
		color: var(--text);
	}
	.chip.is-active {
		background: var(--seg-on-bg);
		color: var(--seg-on-ink);
	}
	.chip.is-active::after {
		position: absolute;
		inset-inline: 0;
		bottom: 0;
		height: var(--tab-mark-h);
		background: var(--seg-on-mark);
		content: '';
	}
	@media (forced-colors: active) {
		.chip {
			border: 1px solid ButtonText;
		}
		.chip.is-active {
			border-color: Highlight;
			background: Highlight;
			color: HighlightText;
			forced-color-adjust: none;
		}
		.chip.is-active::after {
			content: none;
		}
	}

	/* Advanced filter disclosure */
	.adv-filters {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
		gap: 10px 14px;
		align-items: end;
	}
	.adv-field {
		display: grid;
		gap: 4px;
		font-size: 12px;
		color: var(--np-ink-2);
		font-weight: 500;
	}
	/* The field frame of the kit; a select's chevron comes from its base styles */
	.adv-field select,
	.adv-field input {
		height: var(--control-h);
		border: var(--field-bw) solid var(--field-line);
		border-radius: var(--field-radius);
		background-color: var(--field-bg);
		color: var(--np-ink);
		font: inherit;
		font-size: 13px;
		min-width: 0;
	}
	.adv-field input {
		padding: 0 var(--control-pad-x-sm);
	}
	.adv-actions {
		display: flex;
		align-items: center;
	}

	/* Count & clear row */
	.list-meta {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.clear-link {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		font-size: 13px;
		font-weight: var(--control-weight);
		color: var(--btn-ink);
		cursor: pointer;
	}
	.clear-link:hover {
		text-decoration: underline;
	}

	/* Calm two-line list rows */
	.list-rows {
		display: flex;
		flex-direction: column;
		border-top: 1px solid var(--np-line);
	}
	.list-row {
		display: grid;
		grid-template-columns: 28px minmax(0, 1fr) auto 16px;
		align-items: center;
		gap: 12px;
		min-height: 64px;
		padding: 12px 6px;
		border-bottom: 1px solid var(--np-line);
		color: inherit;
		text-decoration: none;
		transition: background 0.12s ease;
	}
	.list-row-btn {
		border-inline: 0;
		border-top: 0;
		background: transparent;
		font: inherit;
		text-align: start;
		width: 100%;
		cursor: pointer;
	}
	.list-row:hover {
		background: var(--np-fill);
	}
	.list-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
		border-radius: var(--radius);
	}
	.dir-ic {
		display: grid;
		place-items: center;
		color: var(--np-ink-2);
		flex: none;
	}
	.dir-ic.is-missed {
		color: var(--np-amber);
	}
	.row-main {
		display: grid;
		gap: 3px;
		min-width: 0;
	}
	.row-top {
		display: flex;
		align-items: baseline;
		gap: 10px;
		min-width: 0;
		flex-wrap: nowrap;
	}
	.row-name {
		font-size: 14px;
		font-weight: var(--strong);
		color: var(--np-ink);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.row-num {
		font-size: 13px;
		color: var(--np-ink-2);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.row-sub {
		font-size: 13px;
		color: var(--np-ink-2);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.row-snippet {
		color: var(--np-ink-2);
	}
	.row-right {
		display: grid;
		justify-items: end;
		gap: 2px;
		flex: none;
	}
	.row-dur {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink);
		white-space: nowrap;
	}
	.row-time {
		font-size: 12px;
		color: var(--np-ink-2);
		white-space: nowrap;
	}
	.row-chev {
		display: grid;
		place-items: center;
		color: var(--np-ink-3);
	}
	.num {
		font-variant-numeric: tabular-nums;
	}

	/* Skeleton & empty/error states */
	.skel-call-row {
		display: grid;
		grid-template-columns: 28px minmax(0, 1fr) 72px;
		align-items: center;
		gap: 12px;
		min-height: 64px;
		padding: 12px 6px;
		border-bottom: 1px solid var(--np-line);
	}
	.skel-dot {
		width: 16px;
		height: 16px;
		border-radius: 50%;
		background: var(--np-fill);
		justify-self: center;
	}
	.skel-lines {
		display: grid;
		gap: 6px;
	}
	.skel-bar {
		display: block;
		height: 12px;
		border-radius: var(--radius);
		background: var(--np-fill);
	}
	.skel-bar.w-main {
		width: 48%;
		max-width: 240px;
	}
	.skel-bar.w-sub {
		width: 68%;
		max-width: 340px;
	}
	.skel-bar.w-time {
		width: 56px;
		justify-self: end;
	}
	.state-box {
		display: grid;
		justify-items: start;
		gap: 12px;
		padding: 28px 0;
		border-top: 1px solid var(--np-line);
		color: var(--np-ink-2);
		font-size: 14px;
	}
	.state-box p {
		margin: 0;
	}

	@media (max-width: 640px) {
		.calls-search {
			flex: 1 1 100%;
			min-width: 0;
		}
		.list-row {
			grid-template-columns: 24px minmax(0, 1fr) auto 14px;
			gap: 8px;
			padding: 12px 2px;
		}
		.row-top {
			gap: 6px;
		}
		.row-time {
			display: none;
		}
		.chip {
			min-height: 40px;
			padding: 0 11px;
		}
	}
	@media (max-width: 767px) {
		.calls-search {
			flex: 1 1 100%;
		}
		.filter-chips,
		.source-bar {
			flex-wrap: nowrap;
			overflow-x: auto;
			max-width: 100%;
			scrollbar-width: none;
		}
		.filter-chips::-webkit-scrollbar,
		.source-bar::-webkit-scrollbar {
			display: none;
		}
	}
</style>
