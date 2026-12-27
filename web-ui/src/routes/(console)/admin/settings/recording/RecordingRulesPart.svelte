<!--
  Recording rules (/recording-rules, recording.edit): which calls are
  recorded, in the order the rules are tried (an extension's rule before a
  queue's, a trunk's, a department's and the whole server's). Add rule
  and a click on a row open the sheet; the row menu turns a rule off or on
  and deletes it. The rules of the whole server change only with a system
  role; the server checks every write.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listRooms } from '#lib/api/conferences.ts';
	import { allItems } from '#lib/api/pages.ts';
	import { allQueues } from '#lib/api/queues.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import {
		allTrunks,
		deleteRule,
		listRules,
		updateRule,
		type RecordingRule,
		type TrunkChoice
	} from '#lib/api/recordings.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		ANNOUNCE_KEY,
		APPLIES_KEY,
		MODE_KEY,
		RULE_DIRECTION_KEY,
		serverWide,
		targetText,
		type QueueChoice
	} from '#lib/recordings/recordings.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import RecordingRuleSheet from './rules/RecordingRuleSheet.svelte';

	const allowed = can('recording.edit');
	const canEdit = canWrite('recording.edit');
	/** A system role changes the rules of the whole server */
	const systemWide = $derived(session.isOwner || session.user?.role === 'system_admin');

	let rows = $state.raw<RecordingRule[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await allItems((limit, offset) => listRules({ limit, offset }));
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError =
				err instanceof ApiError && err.status === 403 ? err.message : t('recording_rules.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	let extensions = $state.raw<ExtensionChoice[]>([]);
	let trunks = $state.raw<TrunkChoice[]>([]);
	let departments = $state.raw<Department[]>([]);
	let queues = $state.raw<QueueChoice[]>([]);
	let rooms = $state.raw<QueueChoice[]>([]);
	async function loadChoices() {
		const none = Promise.resolve([]);
		const [x, tr, d, q, r] = await Promise.allSettled([
			can('extension.view') ? allExtensions() : none,
			can('trunk.view') ? allTrunks() : none,
			can('department.view') ? allDepartments() : none,
			can('queue.view') ? allQueues() : none,
			can('conference.view') ? allItems((limit, offset) => listRooms({ limit, offset })) : none
		]);
		extensions = x.status === 'fulfilled' ? x.value : [];
		trunks = tr.status === 'fulfilled' ? tr.value : [];
		departments = d.status === 'fulfilled' ? d.value : [];
		queues = q.status === 'fulfilled' ? q.value : [];
		rooms = r.status === 'fulfilled' ? r.value : [];
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => {
			void load();
			void loadChoices();
		});
	});

	const lookups = $derived({
		extension: (id: string) => extensions.find((x) => x.id === id),
		trunk: (id: string) => trunks.find((x) => x.id === id),
		department: (id: string) => departments.find((d) => d.id === id)?.name,
		queue: (id: string) => queues.find((q) => q.id === id),
		room: (id: string) => rooms.find((r) => r.id === id)
	});

	let editing = $state<{ rule: RecordingRule | null } | null>(null);

	function mayChange(r: RecordingRule): boolean {
		return canEdit && (systemWide || !serverWide(r.applies_to));
	}

	async function toggle(r: RecordingRule) {
		try {
			const saved = await withStepUp(() => updateRule(r.id, { enabled: !r.enabled }));
			toast.success(
				t(saved.enabled ? 'recording_rules.enabled_done' : 'recording_rules.disabled_done', { name: r.name })
			);
			void load();
		} catch (err) {
			const text = failureText(err, t('recording_rules.action_failed'));
			if (text) toast.error(text);
		}
	}

	async function remove(r: RecordingRule) {
		const ok = await confirm({
			title: t('recording_rules.delete_title'),
			message: t('recording_rules.delete_confirm', { name: r.name }),
			confirmLabel: t('recording_rules.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteRule(r.id));
			toast.success(t('recording_rules.deleted_done', { name: r.name }));
			void load();
		} catch (err) {
			const text = failureText(err, t('recording_rules.action_failed'));
			if (text) toast.error(text);
		}
	}

	const columns = $derived<Column<RecordingRule>[]>([
		{ id: 'name', label: t('recording_rules.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'applies', label: t('recording_rules.col_applies'), cell: appliesCell, minWidth: '10rem' },
		{ id: 'direction', label: t('recording_rules.col_direction'), cell: directionCell, class: 'col-nowrap' },
		{ id: 'mode', label: t('recording_rules.col_mode'), cell: modeCell, class: 'col-nowrap' },
		{ id: 'announcement', label: t('recording_rules.col_announcement'), cell: announcementCell },
		{ id: 'state', label: t('recording_rules.col_state'), cell: stateCell, class: 'col-nowrap' },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('recording_rules.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions'
					} as Column<RecordingRule>
				]
			: [])
	]);
</script>

{#snippet nameCell(r: RecordingRule)}{r.name}{#if r.protect}<span class="cell-sub"
			>{t('recording_rules.protected')}</span
		>{/if}{/snippet}
{#snippet appliesCell(r: RecordingRule)}{@const target = targetText(r, lookups)}{t(
		APPLIES_KEY[r.applies_to]
	)}{#if target}<span class="cell-sub">{target}</span>{/if}{/snippet}
{#snippet directionCell(r: RecordingRule)}{t(RULE_DIRECTION_KEY[r.direction])}{/snippet}
{#snippet modeCell(r: RecordingRule)}{t(MODE_KEY[r.mode])}{/snippet}
{#snippet announcementCell(r: RecordingRule)}{#if r.mode === 'never'}<Empty />{:else}{t(
			ANNOUNCE_KEY[r.announcement]
		)}{/if}{/snippet}
{#snippet stateCell(r: RecordingRule)}<Status
		tone={r.enabled ? 'good' : 'neutral'}
		label={r.enabled ? t('recording_rules.state_on') : t('recording_rules.state_off')}
	/>{/snippet}
{#snippet actionsCell(r: RecordingRule)}
	{#if mayChange(r)}
		<MenuButton kebab label={t('recording_rules.actions_for', { name: r.name })}>
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { rule: r })}
				>{t('recording_rules.edit_menu')}</MenuItem
			>
			<MenuItem
				class="act-toggle"
				icon={r.enabled ? ICONS.disable : ICONS.enable}
				onselect={() => void toggle(r)}
				>{r.enabled ? t('recording_rules.disable_menu') : t('recording_rules.enable_menu')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(r)}
				>{t('recording_rules.delete_menu')}</MenuItem
			>
		</MenuButton>
	{/if}
{/snippet}

{#if allowed}
	<section
		class="settings-part recording-rules-page"
		id="recording-rules"
		aria-labelledby="recording-rules-title"
	>
		<div class="page-head">
			<h3 class="part-title" id="recording-rules-title">{t('server.nav.recording_rules')}</h3>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-rule" icon={ICONS.add} onclick={() => (editing = { rule: null })}
						>{t('recording_rules.add')}</Button
					>
				</div>
			{/if}
		</div>
		<ReadOnlyHint writes={['recording.edit']} />

		<section class="section" aria-labelledby="rules-title">
			<h4 id="rules-title" class="sr-only">{t('server.nav.recording_rules')}</h4>
			<Table
				{rows}
				{columns}
				key={(r) => r.id}
				label={t('server.nav.recording_rules')}
				onrowclick={canEdit
					? (r) => {
							if (mayChange(r)) editing = { rule: r };
						}
					: undefined}
				loading={loading && !rows.length}
				loadingText={t('recording_rules.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('recording_rules.empty')}
			/>
			<p class="order-note">{t('recording_rules.order_note')}</p>
		</section>
	</section>

	{#if editing}
		<RecordingRuleSheet
			rule={editing.rule}
			{extensions}
			{trunks}
			{queues}
			{rooms}
			{departments}
			{systemWide}
			onclose={() => (editing = null)}
			onsaved={() => void load()}
		/>
	{/if}
{/if}

<style>
	.order-note {
		margin: var(--space-3) 0 0;
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.recording-rules-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.recording-rules-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
