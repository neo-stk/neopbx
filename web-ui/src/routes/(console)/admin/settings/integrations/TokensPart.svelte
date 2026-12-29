<!--
  API tokens (/tokens, token.create): one's own tokens, or everyone's with
  token.manage (the Everyone's filter, ?tokens=all). A row says what the token
  may do, when it was made, when it ends, when and from where it was last
  used, and whether it still works. New token opens the sheet, which shows
  the secret once. Revoke… ends a token at once.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { listTokens, revokeToken, type Token } from '#lib/api/tokens.ts';
	import { formatDate } from '#lib/i18n/format.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { tokenState } from '#lib/people/people.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import TokenSheet from './tokens/TokenSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('token.create');
	/* A token is made in a browser session; while viewing as someone, never */
	const canCreate = canWrite('token.create') && !session.impersonation;
	const canManage = can('token.manage');
	const meId = session.user?.id ?? '';

	const all = $derived(canManage && page.url.searchParams.get('tokens') === 'all');
	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('tokens_page')) || 1));

	let rows = $state.raw<Token[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listTokens({ all, limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			if (!rows.length && total && pageNo > 1) show(all, Math.ceil(total / PAGE_SIZE));
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('tokens.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void all;
		void pageNo;
		untrack(() => void load());
	});

	function show(nextAll: boolean, nextPage = 1) {
		const keep = [...page.url.searchParams].filter(([k]) => k !== 'tokens' && k !== 'tokens_page');
		const own: [string, string][] = [
			...(nextAll ? [['tokens', 'all'] as [string, string]] : []),
			...(nextPage > 1 ? [['tokens_page', String(nextPage)] as [string, string]] : [])
		];
		const q = [...keep, ...own].map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(v)}`);
		const s = q.join('&');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/settings/integrations${s ? `?${s}` : ''}${page.url.hash}`), {
			replace: true,
			reset: false
		});
	}

	let creating = $state(false);

	async function revoke(tok: Token) {
		const ok = await confirm({
			title: t('tokens.revoke_title'),
			message: t('tokens.revoke_confirm', { name: tok.name }),
			confirmLabel: t('tokens.revoke'),
			confirmIcon: ICONS.revoke,
			danger: true
		});
		if (!ok) return;
		try {
			await revokeToken(tok.id);
			toast.success(t('tokens.revoked_done', { name: tok.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('tokens.action_failed'));
		}
	}

	const STATE_TEXT = {
		active: 'tokens.state_active',
		expired: 'tokens.state_expired',
		revoked: 'tokens.state_revoked'
	};
	const STATE_TONE = { active: 'good', expired: 'warning', revoked: 'neutral' };

	const columns = $derived<Column<Token>[]>([
		{ id: 'name', label: t('tokens.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		...(all ? [{ id: 'owner', label: t('tokens.owner'), cell: ownerCell }] : []),
		{ id: 'access', label: t('tokens.access'), cell: accessCell },
		{ id: 'expires', label: t('tokens.expires'), cell: expiresCell, class: 'col-nowrap' },
		{ id: 'used', label: t('tokens.last_used'), cell: usedCell },
		{ id: 'state', label: t('tokens.state'), cell: stateCell, class: 'col-nowrap' },
		{
			id: 'actions',
			label: t('tokens.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(tok: Token)}{tok.name}<span class="cell-sub"
		>{t('tokens.created_on', { date: formatDate(tok.created_at) })}</span
	>{/snippet}
{#snippet ownerCell(tok: Token)}{tok.user_id === meId ? t('tokens.owner_you') : tok.username}{/snippet}
{#snippet accessCell(tok: Token)}
	{tok.full
		? t('tokens.access_full')
		: tok.purpose === 'click_to_call'
			? t('tokens.access_click_to_call')
			: tn('tokens.permissions_one', 'tokens.permissions_other', tok.permissions.length)}
	{#if tok.read_only}<span class="cell-sub">{t('tokens.read_only')}</span>{/if}
{/snippet}
{#snippet expiresCell(tok: Token)}{#if tok.expires_at}<Time
			value={tok.expires_at}
			relative={false}
			kind="date"
		/>{:else}<Empty word={t('tokens.no_end')} />{/if}{/snippet}
{#snippet usedCell(tok: Token)}<Time
		value={tok.last_used_at}
		empty={t('tokens.never_used')}
	/>{#if tok.last_used_ip}<span class="cell-sub">{tok.last_used_ip}</span>{/if}{/snippet}
{#snippet stateCell(tok: Token)}{@const s = tokenState(tok, Date.now())}<Status
		tone={STATE_TONE[s]}
		label={t(STATE_TEXT[s])}
	/>{/snippet}
{#snippet actionsCell(tok: Token)}
	{#if tokenState(tok, Date.now()) === 'active' && canWrite('token.create')}
		<MenuButton kebab label={t('tokens.actions_for', { name: tok.name })}>
			<MenuItem class="act-revoke" icon={ICONS.revoke} danger onselect={() => void revoke(tok)}
				>{t('tokens.revoke_menu')}</MenuItem
			>
		</MenuButton>
	{/if}
{/snippet}

{#if allowed}
	<section class="settings-part tokens-page" id="api-tokens" aria-labelledby="api-tokens-title">
		<div class="page-head">
			<h3 class="part-title" id="api-tokens-title">{t('server.nav.tokens')}</h3>
			{#if canCreate}
				<div class="page-actions">
					<Button class="add-token" icon={ICONS.add} onclick={() => (creating = true)}
						>{t('tokens.create_menu')}</Button
					>
				</div>
			{/if}
		</div>

		<section class="section" aria-labelledby="tokens-title">
			<h4 id="tokens-title" class="sr-only">{t('server.nav.tokens')}</h4>
			{#if canManage}
				<Toolbar>
					<SegmentedFilter
						label={t('tokens.whose')}
						options={[
							{ value: 'mine', label: t('tokens.mine') },
							{ value: 'all', label: t('tokens.everyone') }
						]}
						value={all ? 'all' : 'mine'}
						onchange={(v: string) => show(v === 'all')}
					/>
				</Toolbar>
			{/if}
			{#if !loading && !loadError && total > PAGE_SIZE}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('tokens.count_one', 'tokens.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<div class="tokens-table">
				<Table
					{rows}
					{columns}
					key={(tok) => tok.id}
					label={t('server.nav.tokens')}
					loading={loading && !rows.length}
					loadingText={t('tokens.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={all ? t('tokens.empty_all') : t('tokens.empty')}
				/>
			</div>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('tokens.pages')}
					onchange={(p) => show(all, p)}
				/>
			{/if}
			<p class="section-note">{t('tokens.use_note')}</p>
		</section>
	</section>

	{#if creating}
		<TokenSheet onclose={() => (creating = false)} oncreated={() => void load()} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.tokens-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.tokens-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
