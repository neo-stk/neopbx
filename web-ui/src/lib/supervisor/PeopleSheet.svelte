<!--
  People on Supervisor > Live: every extension the person may see with
  presence.view (GET /api/statuses, the route of the old Statuses page),
  agents or not, with its status, message and end, and Busy while on a
  call. A filter by status and a search; a click opens an extension's
  status and forwarding when the person may read them. Loads every page
  when it opens and when the filter changes, then follows extension.status
  events.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { STATUSES, listStatuses, type ExtensionStatus, type StatusValue } from '#lib/api/forwarding.ts';
	import { STATUS_KEY, mayOpenOthers, statusLabel, statusMark } from '#lib/forwarding/forwarding.ts';
	import { formatDateTime, formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { i18n, pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { everyPage } from '#lib/supervisor/live-board.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import { initials } from '#lib/util/display.ts';

	interface Props {
		/** The extensions whose status the person may set */
		settable: ReadonlySet<string>;
		compact: boolean;
		onset: (extensionId: string) => void;
		onclose: () => void;
	}

	let { settable, compact, onset, onclose }: Props = $props();

	const LIMIT = 500;
	const opens = mayOpenOthers(can);

	let filter = $state<StatusValue | ''>('');
	let query = $state('');
	let rows = $state.raw<ExtensionStatus[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	type Change = Pick<ExtensionStatus, 'extension_id' | 'status' | 'until'> & { message?: string };
	/** What changed while the list loads, by extension: the answer may be from before it */
	let meanwhile: Record<string, Change> = {};

	async function load(status: StatusValue | '') {
		const gen = ++generation;
		clearTimeout(soon);
		soon = undefined;
		meanwhile = {};
		loading = true;
		try {
			const page = await everyPage((offset) => listStatuses({ status, limit: LIMIT, offset }));
			if (gen !== generation) return;
			rows = page.items;
			total = page.total;
			loadError = null;
			loading = false;
			for (const change of Object.values(meanwhile)) follow(change);
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof Error && err.message ? err.message : t('forwarding.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		const status = filter;
		untrack(() => void load(status));
	});

	/** Many statuses change at once at the end of a day: they are asked for together */
	let soon: ReturnType<typeof setTimeout> | undefined;
	function loadSoon() {
		soon ??= setTimeout(() => void load(filter), 300);
	}
	$effect(() => () => clearTimeout(soon));

	function follow(change: Change) {
		// A running load is never replaced: with many changes no answer would ever be taken
		if (loading) meanwhile[change.extension_id] = change;
		// Someone who changes to the status shown is not among its rows yet
		else if (change.status === filter && !rows.some((r) => r.extension_id === change.extension_id))
			loadSoon();
		rows = rows.map((r) => (r.extension_id === change.extension_id ? { ...r, ...change } : r));
	}

	// A status someone sets shows at once, without asking the server again
	$effect(() =>
		onConsoleEvents((e) => {
			if (e.type !== 'extension.status') return;
			const st = e.status as
				{ extension_id?: unknown; status?: unknown; message?: unknown; until?: unknown } | undefined;
			if (typeof st?.extension_id !== 'string' || typeof st.status !== 'string') return;
			if (!(STATUSES as readonly string[]).includes(st.status)) return;
			follow({
				extension_id: st.extension_id,
				status: st.status as StatusValue,
				until: typeof st.until === 'string' && st.until ? st.until : null,
				...(typeof st.message === 'string' && { message: st.message })
			});
		})
	);

	const filterOptions = $derived([
		{ value: '', label: t('forwarding.filter_any') },
		...STATUSES.map((s) => ({ value: s, label: t(STATUS_KEY[s]) }))
	]);

	const shown = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const list = filter ? rows.filter((r) => r.status === filter) : rows;
		if (!q) return list;
		return list.filter(
			(r) => r.name.toLowerCase().includes(q) || r.number.includes(q) || r.message.toLowerCase().includes(q)
		);
	});

	function line(r: ExtensionStatus): string {
		const mark = statusMark(r);
		const parts = [mark.busy ? t('forwarding.busy_now') : statusLabel(r.status, r.names, t)];
		if (r.message) parts.push(r.message);
		if (r.until) parts.push(t('supervisor.live_status_until', { time: formatDateTime(r.until) }));
		return joinParts(parts);
	}

	function dot(r: ExtensionStatus): string {
		if (r.on_call) return 'on-call';
		if (r.status === 'available') return 'available';
		return 'away';
	}
</script>

<Sheet open title={t('supervisor.live_people')} {onclose}>
	<div class="people-sheet">
		<div class="people-tools">
			<div class="people-search">
				<label class="sr-only" for="people-search-input">{t('switchboard.search')}</label>
				<input
					id="people-search-input"
					type="search"
					bind:value={query}
					placeholder={t('switchboard.search')}
					autocomplete="off"
				/>
			</div>
			<Select
				class="people-filter"
				aria-label={t('forwarding.filter')}
				options={filterOptions}
				bind:value={filter}
			/>
		</div>

		{#if loading && rows.length === 0}
			<p class="people-note" role="status">{t('forwarding.loading')}</p>
		{:else if loadError}
			<div class="people-note" role="alert">
				<p>{loadError}</p>
				<Button onclick={() => void load(filter)}>{t('errors.try_again')}</Button>
			</div>
		{:else}
			{#if rows.length < total}
				<p class="people-note num">
					{t('supervisor.people_cut', { shown: formatNumber(rows.length), total: formatNumber(total) })}
				</p>
			{:else if filter || query.trim()}
				<p class="people-note num" aria-live="polite">
					{t(pluralKey('forwarding.count_one', 'forwarding.count_other', shown.length), {
						count: formatNumber(shown.length)
					})}
				</p>
			{/if}
			{#if shown.length > 0}
				<ul class={['people-list', compact && 'compact']} aria-label={t('supervisor.live_people')}>
					{#each shown as r (r.extension_id)}
						<li class="people-row">
							<span class="rail-avatar" aria-hidden="true">
								{initials(r.name, i18n.lang)}<AvatarPicture number={r.number} />
								<span class={`pm pm-${dot(r)}`}></span>
							</span>
							<div class="people-info">
								<span class="people-name">
									{#if opens}
										<a href={link(`/supervisor/live/statuses/${encodeURIComponent(r.extension_id)}`)}>
											{r.name}
										</a>
									{:else}
										<span>{r.name}</span>
									{/if}
									<span class="people-ext num">{r.number}</span>
								</span>
								<span class="people-state">{line(r)}</span>
							</div>
							{#if settable.has(r.extension_id)}
								<Button size="sm" onclick={() => onset(r.extension_id)}>
									{t('forwarding.set_status')}
								</Button>
							{/if}
						</li>
					{/each}
				</ul>
			{:else}
				<p class="people-note">
					{filter || query.trim() ? t('forwarding.list_none_match') : t('forwarding.list_empty')}
				</p>
			{/if}
		{/if}
	</div>
</Sheet>

<style>
	.people-sheet {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.people-tools {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
	}
	.people-search {
		flex: 1 1 200px;
		display: flex;
		align-items: center;
		height: var(--control-h);
		padding: 0 var(--control-pad-x-sm);
		border: var(--field-bw) solid var(--field-line);
		border-radius: var(--field-radius);
		background: var(--field-bg);
	}
	.people-search:focus-within {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}
	.people-search input {
		width: 100%;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		outline: none;
	}
	.people-note {
		margin: 0;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.people-list {
		list-style: none;
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--np-line);
	}
	.people-row {
		display: grid;
		grid-template-columns: 32px minmax(0, 1fr) auto;
		align-items: center;
		gap: 12px;
		min-height: 56px;
		padding: 10px 0;
		border-bottom: 1px solid var(--np-line);
	}
	.people-info {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.compact .people-row {
		min-height: 40px;
		padding: 4px 0;
	}
	.compact .people-info {
		grid-template-columns: auto minmax(0, 1fr);
		align-items: baseline;
		gap: 12px;
	}
	.compact .people-state {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.people-name {
		display: flex;
		align-items: baseline;
		gap: 8px;
		font-size: 14px;
		font-weight: 500;
		color: var(--np-ink);
	}
	.people-name a {
		color: var(--np-blue-ink, var(--np-ink));
	}
	.people-ext {
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.people-state {
		font-size: 13px;
		color: var(--np-ink-2);
		overflow-wrap: anywhere;
	}
	.num {
		font-variant-numeric: var(--np-numbers);
	}
	.rail-avatar {
		position: relative;
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		border-radius: 50%;
		border: 1px solid var(--np-line-strong);
		color: var(--np-ink-2);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.02em;
	}
	.pm {
		position: absolute;
		right: -1px;
		bottom: -1px;
		width: 10px;
		height: 10px;
		border-radius: 50%;
		border: 2px solid var(--np-bg);
	}
	.pm-available {
		background: var(--np-lime-ink);
	}
	.pm-on-call {
		background: var(--np-ink);
	}
	.pm-away {
		background: var(--np-bg);
		box-shadow: inset 0 0 0 1.6px var(--np-ink-2);
	}
</style>
