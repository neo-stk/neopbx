<!--
  Call rules › Blocked numbers and Refused ranges (route.view). Blocked
  numbers are callers that never ring and numbers nobody may call, as a
  number or a pattern, for the server or one department. Refused ranges
  are E.164 prefixes no outbound call reaches (premium rate numbers and
  the like; the country's defaults go in at the first start). Refused
  ranges belong to the server, so only a system role changes them, and the
  whole numbers that stay allowed inside them.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createBlockedNumber,
		createRefusedRange,
		deleteBlockedNumber,
		deleteRefusedRange,
		listBlockedNumbers,
		listRefusedRanges,
		type BlockedNumber,
		type RefusedRange
	} from '#lib/api/callrules.ts';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { ltr } from '#lib/i18n/phone.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { patternOk, prefixOk } from './callrules.ts';

	let { departments }: { departments: Department[] } = $props();

	const canEdit = canWrite('route.edit');
	const serverWide = canEdit && can('trunk.edit');

	let blocked = $state.raw<BlockedNumber[]>([]);
	let ranges = $state.raw<RefusedRange[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			[blocked, ranges] = await Promise.all([listBlockedNumbers(), listRefusedRanges()]);
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('callrules.list_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const DIRECTION: Record<string, string> = {
		inbound: 'callrules.direction_inbound',
		outbound: 'callrules.direction_outbound',
		both: 'callrules.direction_both'
	};
	const deptName = (id: string | null) =>
		id ? (departments.find((d) => d.id === id)?.name ?? id) : t('callrules.whole_server');
	const patternText = (p: string) => (p === 'anonymous' ? t('callrules.pattern_anonymous') : ltr(p));

	/* ── Adding ── */

	let addingBlock = $state(false);
	let addingRange = $state(false);
	let addingException = $state(false);
	const refused = $derived(ranges.filter((r) => !r.allowed));
	const exceptions = $derived(ranges.filter((r) => r.allowed));

	const block = createForm({
		initial: { pattern: '', direction: 'both', note: '', department_id: '' },
		validate: (v) => ({
			pattern: patternOk(v.pattern, false) ? undefined : t('callrules.block_pattern_invalid')
		}),
		submit: async (v) => {
			const saved = await createBlockedNumber({
				pattern: v.pattern.trim(),
				direction: v.direction,
				note: v.note.trim(),
				...(v.department_id ? { department_id: v.department_id } : {})
			});
			toast.success(t('callrules.blocked_added', { pattern: patternText(saved.pattern) }));
			addingBlock = false;
			block.reset();
			void load();
		}
	});

	const range = createForm({
		initial: { prefix: '', note: '' },
		validate: (v) => ({ prefix: prefixOk(v.prefix) ? undefined : t('callrules.prefix_e164_invalid') }),
		submit: async (v) => {
			const saved = await createRefusedRange({ prefix: v.prefix.trim(), note: v.note.trim() });
			toast.success(t('callrules.range_added', { prefix: ltr(saved.prefix) }));
			addingRange = false;
			range.reset();
			void load();
		}
	});

	const exception = createForm({
		initial: { number: '', note: '' },
		validate: (v) => ({
			number: /^\+[1-9][0-9]{4,14}$/.test(v.number.trim()) ? undefined : t('api_errors.phone_number_invalid')
		}),
		submit: async (v) => {
			const saved = await createRefusedRange({
				prefix: v.number.trim(),
				allowed: true,
				note: v.note.trim()
			});
			toast.success(t('callrules.exception_added', { number: ltr(saved.prefix) }));
			addingException = false;
			exception.reset();
			void load();
		}
	});

	async function unblock(b: BlockedNumber) {
		const ok = await confirm({
			title: t('callrules.unblock_title'),
			message: t('callrules.unblock_confirm', { pattern: patternText(b.pattern) }),
			confirmLabel: t('callrules.unblock'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteBlockedNumber(b.id);
			toast.success(t('callrules.unblocked', { pattern: patternText(b.pattern) }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('callrules.action_failed'));
		}
	}

	async function allow(r: RefusedRange) {
		const ok = await confirm({
			title: t('callrules.allow_title'),
			message: t('callrules.allow_confirm', { prefix: ltr(r.prefix) }),
			confirmLabel: t('callrules.allow'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteRefusedRange(r.id);
			toast.success(t('callrules.allowed', { prefix: ltr(r.prefix) }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('callrules.action_failed'));
		}
	}

	async function removeException(r: RefusedRange) {
		const ok = await confirm({
			title: t('callrules.exception_remove'),
			message: t('callrules.exception_remove_confirm', { number: ltr(r.prefix) }),
			confirmLabel: t('callrules.exception_remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteRefusedRange(r.id);
			toast.success(t('callrules.exception_removed', { number: ltr(r.prefix) }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('callrules.action_failed'));
		}
	}

	const blockColumns = $derived<Column<BlockedNumber>[]>([
		{ id: 'pattern', label: t('callrules.block_pattern'), cell: patternCell, primary: true },
		{ id: 'direction', label: t('callrules.direction'), cell: directionCell },
		{ id: 'scope', label: t('callrules.applies_to'), cell: scopeCell },
		{ id: 'note', label: t('callrules.note'), cell: noteCell },
		{ id: 'added', label: t('callrules.added'), cell: addedCell, class: 'col-nowrap' },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('callrules.actions'),
						labelHidden: true,
						cell: unblockCell,
						align: 'actions'
					} as Column<BlockedNumber>
				]
			: [])
	]);
	const columnsOf = (label: string, actions: Column<RefusedRange>['cell']): Column<RefusedRange>[] => [
		{ id: 'prefix', label, cell: prefixCell, primary: true },
		{ id: 'note', label: t('callrules.note'), cell: rangeNoteCell },
		...(serverWide
			? [
					{
						id: 'actions',
						label: t('callrules.actions'),
						labelHidden: true,
						cell: actions,
						align: 'actions'
					} as Column<RefusedRange>
				]
			: [])
	];
	const rangeColumns = $derived(columnsOf(t('callrules.range_prefix'), allowCell));
	const exceptionColumns = $derived(columnsOf(t('callrules.try_number'), exceptionCell));
</script>

{#snippet patternCell(b: BlockedNumber)}{patternText(b.pattern)}{/snippet}
{#snippet directionCell(b: BlockedNumber)}{t(DIRECTION[b.direction] ?? 'callrules.direction_both')}{/snippet}
{#snippet scopeCell(b: BlockedNumber)}{deptName(b.department_id)}{/snippet}
{#snippet noteCell(b: BlockedNumber)}{#if b.note}{b.note}{:else}<Empty />{/if}{/snippet}
{#snippet addedCell(b: BlockedNumber)}<Time value={b.created_at} />{/snippet}
{#snippet unblockCell(b: BlockedNumber)}{#if serverWide || b.department_id !== null}<MenuButton
			kebab
			label={t('callrules.actions_for', { name: patternText(b.pattern) })}
			><MenuItem icon={ICONS.delete} danger onselect={() => void unblock(b)}
				>{t('callrules.unblock_menu')}</MenuItem
			></MenuButton
		>{/if}{/snippet}
{#snippet prefixCell(r: RefusedRange)}{ltr(r.prefix)}{/snippet}
{#snippet rangeNoteCell(r: RefusedRange)}{#if r.note}{r.note}{:else}<Empty />{/if}{/snippet}
{#snippet allowCell(r: RefusedRange)}<MenuButton
		kebab
		label={t('callrules.actions_for', { name: ltr(r.prefix) })}
		><MenuItem icon={ICONS.delete} danger onselect={() => void allow(r)}>{t('callrules.allow_menu')}</MenuItem
		></MenuButton
	>{/snippet}
{#snippet exceptionCell(r: RefusedRange)}<MenuButton
		kebab
		label={t('callrules.actions_for', { name: ltr(r.prefix) })}
		><MenuItem icon={ICONS.delete} danger onselect={() => void removeException(r)}
			>{t('callrules.exception_remove_menu')}</MenuItem
		></MenuButton
	>{/snippet}

<section class="section" aria-labelledby="blocked-title">
	<div class="section-head">
		<h2 id="blocked-title">{t('callrules.blocked_title')}</h2>
		{#if canEdit}
			<Button
				class="add-block"
				icon={ICONS.add}
				onclick={() => {
					block.reset({
						pattern: '',
						direction: 'both',
						note: '',
						department_id: serverWide ? '' : (departments[0]?.id ?? '')
					});
					addingBlock = true;
				}}>{t('callrules.block_add')}</Button
			>
		{/if}
	</div>
	<p class="note">{t('callrules.blocked_note')}</p>
	<Table
		rows={blocked}
		columns={blockColumns}
		key={(b) => b.id}
		label={t('callrules.blocked_title')}
		loading={loading && !blocked.length}
		loadingText={t('callrules.loading')}
		error={loadError}
		onretry={() => void load()}
		emptyText={t('callrules.blocked_empty')}
	/>
</section>

<section class="section refused" aria-labelledby="refused-title">
	<div class="section-head">
		<h2 id="refused-title">{t('callrules.refused_title')}</h2>
		{#if serverWide}
			<div class="section-actions">
				<Button size="sm" icon={ICONS.add} onclick={() => (addingException = true)}
					>{t('callrules.exception_add')}</Button
				>
				<Button class="add-range" size="sm" icon={ICONS.add} onclick={() => (addingRange = true)}
					>{t('callrules.range_add')}</Button
				>
			</div>
		{/if}
	</div>
	<p class="note">{t('callrules.refused_note')}</p>
	<Table
		rows={refused}
		columns={rangeColumns}
		key={(r) => r.id}
		label={t('callrules.refused_title')}
		loading={loading && !ranges.length}
		loadingText={t('callrules.loading')}
		error={loadError}
		onretry={() => void load()}
		emptyText={t('callrules.refused_empty')}
	/>
	{#if exceptions.length}
		<h3 class="exceptions">{t('callrules.exception_title')}</h3>
		<p class="note">{t('callrules.exception_note')}</p>
		<Table
			rows={exceptions}
			columns={exceptionColumns}
			key={(r) => r.id}
			label={t('callrules.exception_title')}
		/>
	{/if}
</section>

{#if addingBlock}
	<Dialog title={t('callrules.block_add_title')} onclose={() => (addingBlock = false)}>
		<form id={block.id} onsubmit={block.onsubmit} novalidate>
			<Field
				label={t('callrules.block_pattern')}
				hint={t('callrules.block_pattern_hint')}
				error={block.errors.pattern}
				required
			>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						placeholder="+49900*"
						bind:value={block.values.pattern}
					/>{/snippet}
			</Field>
			<Field label={t('callrules.direction')}>
				{#snippet children(f)}<Select
						{...f}
						options={Object.entries(DIRECTION).map(([value, key]) => ({ value, label: t(key) }))}
						bind:value={block.values.direction}
					/>{/snippet}
			</Field>
			{#if departments.length > 1 || serverWide}
				<Field label={t('callrules.applies_to')}>
					{#snippet children(f)}<Select
							{...f}
							options={[
								...(serverWide ? [{ value: '', label: t('callrules.whole_server') }] : []),
								...departments.map((d) => ({ value: d.id, label: d.name }))
							]}
							bind:value={block.values.department_id}
						/>{/snippet}
				</Field>
			{/if}
			<Field label={t('callrules.note')}>
				{#snippet children(f)}<Input {...f} maxlength={200} bind:value={block.values.note} />{/snippet}
			</Field>
			<p class="status" role="status">{block.status.state === 'error' ? block.status.message : ''}</p>
		</form>
		{#snippet footer()}
			<Button onclick={() => (addingBlock = false)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={block.id} busy={block.busy}
				>{t('callrules.block_add')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

{#if addingRange}
	<Dialog title={t('callrules.range_add_title')} onclose={() => (addingRange = false)}>
		<form id={range.id} onsubmit={range.onsubmit} novalidate>
			<Field
				label={t('callrules.range_prefix')}
				hint={t('callrules.range_prefix_hint')}
				error={range.errors.prefix}
				required
			>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						placeholder="+49137"
						bind:value={range.values.prefix}
					/>{/snippet}
			</Field>
			<Field label={t('callrules.note')}>
				{#snippet children(f)}<Input {...f} maxlength={200} bind:value={range.values.note} />{/snippet}
			</Field>
			<p class="status" role="status">{range.status.state === 'error' ? range.status.message : ''}</p>
		</form>
		{#snippet footer()}
			<Button onclick={() => (addingRange = false)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={range.id} busy={range.busy}
				>{t('callrules.range_add')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

{#if addingException}
	<Dialog title={t('callrules.exception_add')} onclose={() => (addingException = false)}>
		<form id={exception.id} onsubmit={exception.onsubmit} novalidate>
			<Field label={t('callrules.try_number')} error={exception.errors.number} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						placeholder="+493023125000"
						bind:value={exception.values.number}
					/>{/snippet}
			</Field>
			<Field label={t('callrules.note')}>
				{#snippet children(f)}<Input {...f} maxlength={200} bind:value={exception.values.note} />{/snippet}
			</Field>
			<p class="status" role="status">
				{exception.status.state === 'error' ? exception.status.message : ''}
			</p>
		</form>
		{#snippet footer()}
			<Button onclick={() => (addingException = false)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={exception.id} busy={exception.busy}
				>{t('callrules.exception_add')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.section-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.exceptions {
		margin-block: var(--space-5) var(--space-1);
	}
	/* Space between the last blocked number and the next heading (#881) */
	.refused {
		margin-block-start: var(--space-6);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.status {
		margin: 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
	.status:empty {
		display: none;
	}
</style>
