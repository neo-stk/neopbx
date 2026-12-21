<!--
  Lines › Providers (/admin/lines, trunk.view): the lines to providers,
  one row each with its state in words (registered, off, down with the
  reason and since when) and its calls now. The states come from the
  server in one answer (GET /api/trunks/states, package lines, as the
  admin home reads them); the page loads once and then follows the live
  events: trunk.calls carries a line's calls, trunk.state and pbx.link
  load the states again. Trunks belong to the server, so only a system
  role adds them (trunk.edit); a department role sees the lines its
  departments may use. A row opens the line's page.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		listLineStates,
		listProviders,
		listTrunks,
		type LineState,
		type Provider,
		type Trunk
	} from '#lib/api/trunks.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { changesState, lineWords, sinceKey, sinceKind, withCalls } from '#lib/lines/lines.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import { GENERIC, templateName } from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import TrunkCreateSheet from './TrunkCreateSheet.svelte';

	const allowed = can('trunk.view');
	const canEdit = canWrite('trunk.edit');

	let rows = $state.raw<Trunk[]>([]);
	let states = $state.raw<LineState[]>([]);
	let providers = $state.raw<Provider[]>([]);
	/** The server's country, whose templates the provider search starts in */
	let home = $state('');
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const [trunks, st] = await Promise.all([listTrunks(), listLineStates()]);
			if (gen !== generation) return;
			rows = trunks;
			states = st;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('lines.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	let stateGeneration = 0;
	async function loadStates() {
		const gen = ++stateGeneration;
		try {
			const st = await listLineStates();
			if (gen === stateGeneration) states = st;
		} catch {
			// The rows keep the states they had; the next change loads again
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
		const ctrl = new AbortController();
		listProviders(ctrl.signal).then(
			(p) => {
				providers = p.items;
				home = p.country;
			},
			() => (providers = [])
		);
		const stop = onConsoleEvents((event) => {
			if (event.type === 'trunk.calls') states = withCalls(states, event);
			else if (changesState(event.type)) untrack(() => void loadStates());
		});
		return () => {
			ctrl.abort();
			stop();
		};
	});

	let adding = $state(false);

	const stateOf = (id: string) => states.find((s) => s.trunk_id === id) ?? null;

	/** The row's quiet line: the provider (or the address given by hand) and the main number */
	function subLine(tr: Trunk): string {
		const who = tr.template_id === GENERIC ? tr.settings.host : templateName(tr, providers);
		return joinParts([who || t('lines.by_hand'), tr.main_number ? phoneText(tr.main_number) : '']);
	}

	function open(tr: Trunk) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/lines/providers/${encodeURIComponent(tr.id)}`));
	}
</script>

{#snippet stateEnd(tr: Trunk)}
	{@const s = stateOf(tr.id)}
	{@const w = lineWords(s)}
	<span class="line-state">
		<Status tone={w.tone} label={t(w.key)} />
		<span class="line-meta">
			{#if s?.state === 'down'}
				{#if w.reasonKey}<span>{t(w.reasonKey)}</span>{/if}
				{#if s.since}<span class="since"
						>{t(sinceKey('lines.since', s.since_at_least))}
						<Time value={s.since} relative={false} kind={sinceKind(s.since)} /></span
					>{/if}
			{:else if s?.state === 'up'}
				{tn('lines.calls_now_one', 'lines.calls_now_other', s.calls_up)}
			{:else if s?.state === 'no_engine' && w.reasonKey}
				{t(w.reasonKey)}
			{:else if s?.state === 'off' && !tr.enabled}
				{t('lines.off_hint')}
			{/if}
		</span>
	</span>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide lines-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'lines', t('server.nav.providers'))}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-provider" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('lines.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="lines" />
		<ReadOnlyHint writes={['trunk.edit']} />

		<section class="section providers" aria-labelledby="providers-title">
			<h2 id="providers-title" class="sr-only">{t('server.nav.providers')}</h2>
			{#if loading && !rows.length}
				<States kind="loading" message={t('lines.loading')} />
			{:else if loadError}
				<States kind="error" message={loadError} onretry={() => void load()} />
			{:else if !rows.length}
				<div class="empty">
					<States kind="empty" message={canEdit ? t('lines.empty') : t('lines.empty_read')} />
					{#if canEdit}
						<Button icon={ICONS.add} onclick={() => (adding = true)}>{t('lines.add')}</Button>
					{/if}
				</div>
			{:else}
				<RowList label={t('server.nav.providers')}>
					{#each rows as tr (tr.id)}
						<ListRow
							title={tr.name}
							sub={subLine(tr)}
							href={link(`/admin/lines/providers/${encodeURIComponent(tr.id)}`)}
						>
							{#snippet end()}{@render stateEnd(tr)}{/snippet}
						</ListRow>
					{/each}
				</RowList>
			{/if}
		</section>
	</div>

	{#if adding}
		<TrunkCreateSheet
			{providers}
			{home}
			onclose={() => (adding = false)}
			onadded={() => void load()}
			onsaved={(lines) => {
				// One line opens; several, one per number, stay in the list
				const [only] = lines;
				if (only && lines.length === 1) open(only);
			}}
		/>
	{/if}
{/if}

<style>
	/* The provider rows keep to the content column, as the mock-up has
	   them, instead of hanging their padding outside it (#881) */
	.providers :global(.list) {
		margin-inline: 0;
	}
	.line-state {
		display: grid;
		justify-items: end;
		gap: 2px;
		text-align: end;
	}
	.line-state :global(.status) {
		color: var(--text);
		font-weight: 500;
	}
	.line-meta {
		color: var(--text-muted);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
	}
	.line-meta:empty {
		display: none;
	}
	.empty {
		display: grid;
		justify-items: start;
		gap: var(--space-3);
	}
</style>
