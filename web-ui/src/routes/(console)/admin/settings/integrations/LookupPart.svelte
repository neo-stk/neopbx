<!--
  Lookup providers (/lookup-providers, integration.view): the systems the
  server asks who a number belongs to, NeoDesk first (docs/lookup.md). The
  list is in the order the server asks them; a row names the provider and
  its address, the departments that use it, whether it answers or why not,
  and its last lookup. A provider with OAuth 2 that waits for a sign-in has
  Sign in, which leaves for the provider and comes back here with the
  outcome (?lookup_sign_in=). Add provider opens the sheet. The row menu tests a
  number, edits, moves the provider up or down, switches it off or on and
  deletes. Changes ask for the password again (step-up); the server checks
  every request.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deleteLookupProvider,
		endLookupSignIn,
		listLookupProviders,
		listLookupTemplates,
		orderLookupProviders,
		startLookupSignIn,
		updateLookupProvider,
		type LookupProvider,
		type Revocation,
		type LookupTemplate
	} from '#lib/api/lookup.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import {
		STATE_KEY,
		STATE_TONE,
		TEMPLATE_KEY,
		lastErrorKey,
		mayGoOn,
		missesNumbers,
		moved,
		needsSignIn,
		providerState,
		refusedKey,
		signInFailureKey
	} from '#lib/lookup/providers.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import ProviderSheet from './lookup/ProviderSheet.svelte';
	import TestDialog from './lookup/TestDialog.svelte';

	// The server asks at most a few providers per call; one page holds them all.
	const PAGE_SIZE = 200;

	const allowed = can('integration.view');
	const canEdit = canWrite('integration.edit');

	let rows = $state.raw<LookupProvider[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let templates = $state.raw<LookupTemplate[]>([]);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listLookupProviders({ limit: PAGE_SIZE, offset: 0 });
			if (gen !== generation) return;
			rows = result.items;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('lookup.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
		const ctrl = new AbortController();
		// The names only: without department.view the ids stand in
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => {}
			);
		listLookupTemplates(ctrl.signal).then(
			(list) => (templates = list),
			() => {}
		);
		return () => ctrl.abort();
	});

	function departmentNames(p: LookupProvider): string {
		if (!p.department_ids.length) return t('lookup.all_departments');
		return joinParts(p.department_ids.map((id) => departments.find((d) => d.id === id)?.name ?? id));
	}

	let editing = $state<LookupProvider | 'new' | null>(null);
	let testing = $state.raw<LookupProvider | null>(null);

	/** A sign-in that ended here may go on at the provider: says what is left to do */
	function told(name: string, r: Revocation | undefined) {
		if (mayGoOn(r)) toast.warning(t('lookup.not_revoked', { name }));
	}

	async function run<T>(action: () => Promise<T>, done: string, then?: (result: T) => void) {
		try {
			const result = await withStepUp(action);
			toast.success(done);
			then?.(result);
			void load();
		} catch (err) {
			const msg = failureText(err, t('lookup.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	function setEnabled(p: LookupProvider, enabled: boolean) {
		void run(
			() => updateLookupProvider(p.id, { enabled }),
			t(enabled ? 'lookup.enabled_done' : 'lookup.disabled_done', { name: p.name })
		);
	}

	function move(p: LookupProvider, by: -1 | 1) {
		const ids = moved(
			rows.map((r) => r.id),
			p.id,
			by
		);
		void run(() => orderLookupProviders(ids), t('lookup.moved_done', { name: p.name }));
	}

	async function remove(p: LookupProvider) {
		const ok = await confirm({
			title: t('lookup.delete_title'),
			message: t('lookup.delete_confirm', { name: p.name }),
			confirmLabel: t('lookup.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		void run(
			() => deleteLookupProvider(p.id),
			t('lookup.deleted_done', { name: p.name }),
			(r) => told(p.name, r)
		);
	}

	async function signIn(p: LookupProvider) {
		try {
			location.assign(await withStepUp(() => startLookupSignIn(p.id)));
		} catch (err) {
			const msg = failureText(err, t('lookup.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	async function signOut(p: LookupProvider) {
		const ok = await confirm({
			title: t('user_menu.sign_out'),
			message: t('lookup.sign_out_confirm', { name: p.name }),
			confirmLabel: t('user_menu.sign_out'),
			danger: true
		});
		if (!ok) return;
		void run(
			() => endLookupSignIn(p.id),
			t('lookup.signed_out_done', { name: p.name }),
			(r) => told(p.name, r.revocation)
		);
	}

	/** Back from a provider: says how it went and takes it out of the address */
	onMount(() => {
		const outcome = page.url.searchParams.get('lookup_sign_in');
		if (!outcome || !allowed) return;
		const failed = signInFailureKey(outcome);
		if (failed) toast.error(t(failed));
		else toast.success(t('lookup.signed_in_done'));
		const u = new URL(page.url.href);
		u.searchParams.delete('lookup_sign_in');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(u, { replace: true, reset: false });
	});

	const columns = $derived<Column<LookupProvider>[]>([
		{ id: 'name', label: t('lookup.name'), cell: nameCell, primary: true, minWidth: '14rem' },
		{ id: 'departments', label: t('lookup.departments'), cell: deptCell },
		{ id: 'state', label: t('lookup.state'), cell: stateCell, class: 'col-nowrap' },
		{ id: 'last', label: t('lookup.last_lookup'), cell: lastCell },
		{
			id: 'actions',
			label: t('lookup.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(p: LookupProvider)}{p.name}<span class="cell-sub"
		>{t(TEMPLATE_KEY[p.template] ?? 'lookup.template_custom')}</span
	><span class="cell-sub mono">{p.base_url}</span>{#if missesNumbers(p)}<span class="cell-sub"
			>{t('lookup.numbers_missing')}</span
		>{/if}{#if p.oauth?.old_redirect}<span class="cell-sub">{t('lookup.old_redirect')}</span>{/if}{/snippet}
{#snippet deptCell(p: LookupProvider)}{departmentNames(p)}{#if p.log_calls}<span class="cell-sub"
			>{t('lookup.logs_calls')}</span
		>{/if}{/snippet}
{#snippet stateCell(p: LookupProvider)}{@const s = providerState(p)}<Status
		tone={STATE_TONE[s]}
		label={t(STATE_KEY[s])}
	/>{#if s === 'refused' && p.oauth}<span class="cell-sub"
			>{t(refusedKey(p.oauth), { reason: p.oauth.error })}</span
		>{:else if p.enabled && s !== 'signed_out' && p.status.last_error}<span class="cell-sub"
			>{t(lastErrorKey(p.status.last_error))}</span
		>{/if}{#if canEdit && p.enabled && needsSignIn(p.oauth)}<span class="cell-action"
			><Button class="act-sign-in" onclick={() => void signIn(p)}>{t('auth.sign_in')}</Button></span
		>{/if}{/snippet}
{#snippet lastCell(p: LookupProvider)}<Time
		value={p.status.last_lookup_at}
		empty={t('lookup.never_asked')}
	/>{/snippet}
{#snippet actionsCell(p: LookupProvider)}
	{@const i = rows.findIndex((r) => r.id === p.id)}
	<MenuButton kebab label={t('lookup.actions_for', { name: p.name })}>
		{#if canEdit}
			<MenuItem class="act-test" icon={ICONS.send} onselect={() => (testing = p)}
				>{t('lookup.test_menu')}</MenuItem
			>
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = p)}
				>{t('lookup.edit_menu')}</MenuItem
			>
			{#if p.oauth?.grant === 'authorization_code' && p.oauth.state !== 'signed_out'}
				{#if p.oauth.state === 'signed_in'}
					<MenuItem class="act-sign-in-again" icon="login" onselect={() => void signIn(p)}
						>{t('mobile.settings.sign_in_again')}</MenuItem
					>
				{/if}
				<MenuItem class="act-sign-out" icon="logout" onselect={() => void signOut(p)}
					>{t('user_menu.sign_out')}</MenuItem
				>
			{/if}
			{#if i > 0}
				<MenuItem class="act-up" icon="expand_less" onselect={() => move(p, -1)}
					>{t('lookup.move_up')}</MenuItem
				>
			{/if}
			{#if i < rows.length - 1}
				<MenuItem class="act-down" icon="expand_more" onselect={() => move(p, 1)}
					>{t('lookup.move_down')}</MenuItem
				>
			{/if}
			{#if p.enabled}
				<MenuItem class="act-disable" icon={ICONS.disable} onselect={() => setEnabled(p, false)}
					>{t('lookup.disable_menu')}</MenuItem
				>
			{:else}
				<MenuItem class="act-enable" icon={ICONS.enable} onselect={() => setEnabled(p, true)}
					>{t('lookup.enable_menu')}</MenuItem
				>
			{/if}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(p)}
				>{t('lookup.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if allowed}
	<section class="settings-part lookup-page" id="caller-lookup" aria-labelledby="caller-lookup-title">
		<div class="page-head">
			<h3 class="part-title" id="caller-lookup-title">{t('server.nav.lookup_providers')}</h3>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-provider" icon={ICONS.add} onclick={() => (editing = 'new')}
						>{t('lookup.add')}</Button
					>
				</div>
			{/if}
		</div>

		<section class="section" aria-labelledby="lookup-title">
			<h4 id="lookup-title" class="sr-only">{t('lookup.title')}</h4>
			<div class="lookup-table">
				<Table
					{rows}
					{columns}
					key={(p) => p.id}
					label={t('lookup.title')}
					loading={loading && !rows.length}
					loadingText={t('lookup.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('lookup.empty')}
					onrowclick={canEdit ? (p) => (editing = p) : undefined}
				/>
			</div>
			<p class="section-note">{t('lookup.order_note')}</p>
		</section>
	</section>

	{#if editing}
		<ProviderSheet
			provider={editing === 'new' ? null : editing}
			{templates}
			{departments}
			onclose={() => (editing = null)}
			onsaved={(p) => {
				const added = editing === 'new';
				editing = null;
				toast.success(t(added ? 'lookup.created_done' : 'lookup.saved_done', { name: p.name }));
				told(p.name, p.revocation);
				void load();
			}}
		/>
	{/if}
	{#if testing}
		<TestDialog provider={testing} onclose={() => (testing = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.lookup-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.lookup-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.lookup-table :global(td.col-nowrap .cell-sub) {
		max-width: 18rem;
		white-space: normal;
	}
	.lookup-table :global(.cell-action) {
		display: block;
		margin-top: var(--space-1);
		/* The word lines up with the state above it */
		margin-inline-start: calc(var(--control-pad-x) * -1);
	}
</style>
