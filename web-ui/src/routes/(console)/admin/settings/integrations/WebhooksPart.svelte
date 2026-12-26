<!--
  Integrations (/integrations, integration.view): the webhooks that send
  events to other systems. A row names the webhook and its address, how
  many events it gets and for which department, whether it runs or why
  the server paused it, and its last delivery. Add webhook opens the
  sheet, which shows the signing secret once. The row menu sends a test,
  opens the delivery log, makes a new secret, and deletes. Changes ask for
  the password again (step-up); the server checks every request.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deleteWebhook,
		listWebhooks,
		rotateWebhookSecret,
		testWebhook,
		updateWebhook,
		type Webhook,
		type WebhookWithSecret
	} from '#lib/api/webhooks.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { STATE_KEY, STATE_TONE, webhookState } from '#lib/integrations/webhooks.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import DeliveriesSheet from './DeliveriesSheet.svelte';
	import WebhookSheet from './WebhookSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('integration.view');
	const canEdit = canWrite('integration.edit');
	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('webhooks_page')) || 1));

	let rows = $state.raw<Webhook[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listWebhooks({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			if (!rows.length && total && pageNo > 1) showPage(Math.ceil(total / PAGE_SIZE));
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('webhooks.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		untrack(() => void load());
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		// The names only: without department.view the ids stand in
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => {}
			);
		return () => ctrl.abort();
	});

	function showPage(p: number) {
		const keep = [...page.url.searchParams].filter(([k]) => k !== 'webhooks_page');
		const own: [string, string][] = p > 1 ? [['webhooks_page', String(p)]] : [];
		const q = [...keep, ...own].map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(v)}`);
		const s = q.join('&');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/settings/integrations${s ? `?${s}` : ''}${page.url.hash}`), {
			replace: true,
			reset: false
		});
	}

	function departmentName(id: string): string {
		if (!id) return t('webhooks.all_departments');
		return departments.find((d) => d.id === id)?.name ?? id;
	}

	let editing = $state<Webhook | 'new' | null>(null);
	let secretShown = $state.raw<WebhookWithSecret | null>(null);
	let logOf = $state.raw<Webhook | null>(null);

	async function sendTest(w: Webhook) {
		try {
			const d = await testWebhook(w.id);
			if (d.status === 'succeeded')
				toast.success(t('webhooks.test_ok', { name: w.name, status: String(d.response?.status ?? '') }));
			else
				toast.error(
					t('webhooks.test_failed', { name: w.name, error: d.error || String(d.response?.status ?? '') })
				);
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('webhooks.action_failed'));
		}
	}

	async function setEnabled(w: Webhook, enabled: boolean) {
		try {
			await withStepUp(() => updateWebhook(w.id, { enabled }));
			toast.success(t(enabled ? 'webhooks.enabled_done' : 'webhooks.disabled_done', { name: w.name }));
			void load();
		} catch (err) {
			const msg = failureText(err, t('webhooks.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	async function rotate(w: Webhook) {
		const ok = await confirm({
			title: t('webhooks.rotate_title'),
			message: t('webhooks.rotate_confirm', { name: w.name }),
			confirmLabel: t('webhooks.rotate'),
			confirmIcon: ICONS.password
		});
		if (!ok) return;
		try {
			secretShown = await withStepUp(() => rotateWebhookSecret(w.id));
		} catch (err) {
			const msg = failureText(err, t('webhooks.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	async function remove(w: Webhook) {
		const ok = await confirm({
			title: t('webhooks.delete_title'),
			message: t('webhooks.delete_confirm', { name: w.name }),
			confirmLabel: t('webhooks.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteWebhook(w.id));
			toast.success(t('webhooks.deleted_done', { name: w.name }));
			void load();
		} catch (err) {
			const msg = failureText(err, t('webhooks.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	const columns = $derived<Column<Webhook>[]>([
		{ id: 'name', label: t('webhooks.name'), cell: nameCell, primary: true, minWidth: '14rem' },
		{ id: 'events', label: t('webhooks.events'), cell: eventsCell, class: 'col-nowrap' },
		{ id: 'state', label: t('webhooks.state'), cell: stateCell, class: 'col-nowrap' },
		{ id: 'last', label: t('webhooks.last_delivery'), cell: lastCell },
		{
			id: 'actions',
			label: t('webhooks.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);

	function lastAt(w: Webhook): { at: string | null; ok: boolean } {
		const s = w.last_success_at ?? '';
		const f = w.last_failure_at ?? '';
		if (!s && !f) return { at: null, ok: true };
		return s >= f ? { at: s, ok: true } : { at: f, ok: false };
	}
</script>

{#snippet nameCell(w: Webhook)}{w.name}<span class="cell-sub mono">{w.url}</span>{/snippet}
{#snippet eventsCell(w: Webhook)}{tn('webhooks.events_one', 'webhooks.events_other', w.events.length)}<span
		class="cell-sub">{departmentName(w.department_id)}</span
	>{/snippet}
{#snippet stateCell(w: Webhook)}{@const s = webhookState(w)}<Status
		tone={STATE_TONE[s]}
		label={t(STATE_KEY[s])}
	/>{#if w.enabled && w.failures > 0}<span class="cell-sub"
			>{tn('webhooks.failures_one', 'webhooks.failures_other', w.failures)}</span
		>{/if}{/snippet}
{#snippet lastCell(w: Webhook)}{@const l = lastAt(w)}<Time
		value={l.at}
		empty={t('webhooks.never_delivered')}
	/>{#if l.at}<span class="cell-sub">{l.ok ? t('webhooks.last_ok') : t('webhooks.last_failed')}</span
		>{/if}{/snippet}
{#snippet actionsCell(w: Webhook)}
	<MenuButton kebab label={t('webhooks.actions_for', { name: w.name })}>
		<MenuItem class="act-log" icon={ICONS.history} onselect={() => (logOf = w)}
			>{t('webhooks.log_menu')}</MenuItem
		>
		{#if canEdit}
			<MenuItem class="act-test" icon={ICONS.send} onselect={() => void sendTest(w)}
				>{t('webhooks.test_menu')}</MenuItem
			>
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = w)}
				>{t('webhooks.edit_menu')}</MenuItem
			>
			{#if w.enabled}
				<MenuItem class="act-disable" icon={ICONS.disable} onselect={() => void setEnabled(w, false)}
					>{t('webhooks.disable_menu')}</MenuItem
				>
			{:else}
				<MenuItem class="act-enable" icon={ICONS.enable} onselect={() => void setEnabled(w, true)}
					>{t('webhooks.enable_menu')}</MenuItem
				>
			{/if}
			<MenuItem class="act-rotate" icon={ICONS.password} onselect={() => void rotate(w)}
				>{t('webhooks.rotate_menu')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(w)}
				>{t('webhooks.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if allowed}
	<section class="settings-part integrations-page" id="webhooks" aria-labelledby="webhooks-title">
		<div class="page-head">
			<h3 class="part-title" id="webhooks-title">{t('webhooks.title')}</h3>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-webhook" icon={ICONS.add} onclick={() => (editing = 'new')}
						>{t('webhooks.add')}</Button
					>
				</div>
			{/if}
		</div>

		<section class="section" aria-labelledby="webhooks-list-title">
			<h4 id="webhooks-list-title" class="sr-only">{t('webhooks.title')}</h4>
			{#if !loading && !loadError && total > PAGE_SIZE}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('webhooks.count_one', 'webhooks.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<div class="webhooks-table">
				<Table
					{rows}
					{columns}
					key={(w) => w.id}
					label={t('webhooks.title')}
					loading={loading && !rows.length}
					loadingText={t('webhooks.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('webhooks.empty')}
					onrowclick={(w) => (logOf = w)}
				/>
			</div>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('webhooks.pages')}
					onchange={showPage}
				/>
			{/if}
			<p class="section-note">{t('webhooks.signing_note')}</p>
		</section>
	</section>

	{#if editing}
		<WebhookSheet
			webhook={editing === 'new' ? null : editing}
			{departments}
			onclose={() => (editing = null)}
			onsaved={(r) => {
				editing = null;
				if (r.secret) secretShown = r;
				void load();
			}}
		/>
	{/if}
	{#if secretShown}
		<WebhookSheet
			secret={secretShown}
			{departments}
			onclose={() => (secretShown = null)}
			onsaved={() => {}}
		/>
	{/if}
	{#if logOf}
		<DeliveriesSheet webhook={logOf} canRedeliver={canEdit} onclose={() => (logOf = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.webhooks-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.webhooks-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
