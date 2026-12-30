<!--
  Add several extensions in a row of numbers (extension.edit): the first
  number (the next free one comes filled in), how many, a name with
  {number} in it, the department and outside calls. Check asks the server
  what it would do with each (POST /api/extensions/bulk/check) and shows
  it; Add makes the ones it would make, in one request
  (POST /api/extensions/bulk). A change to the fields asks for a new check.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		OUTBOUND_CALLS,
		checkExtensions,
		createExtensions,
		freeNumbers,
		type BulkVerdict,
		type NewExtension,
		type OutboundCalls
	} from '#lib/api/extensions.ts';
	import BulkPreview from '#lib/extensions/BulkPreview.svelte';
	import { itemsToMake, previewRows } from '#lib/extensions/bulk.ts';
	import { OUTBOUND_KEY } from '#lib/extensions/labels.ts';
	import { MAX_SEVERAL, severalItems } from '#lib/extensions/sip.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	const mine = $derived(startDepartments('extension.edit', departments));

	const form = createForm({
		initial: untrack(() => ({
			department_id: '',
			start: '',
			count: '10',
			pattern: t('extensions.several_pattern_default'),
			outbound_calls: 'all' as OutboundCalls
		})),
		validate: (v) => ({
			start: /^[1-9]\d{1,7}$/.test(v.start.trim()) ? undefined : t('extensions.number_invalid'),
			count:
				/^\d+$/.test(v.count.trim()) && Number(v.count) >= 1 && Number(v.count) <= MAX_SEVERAL
					? undefined
					: t('extensions.several_count_invalid', { max: MAX_SEVERAL }),
			pattern: v.pattern.trim() ? undefined : t('extensions.name_required')
		}),
		submit: async (v) => {
			const items = severalItems(v.start, Number(v.count), v.pattern, {
				department_id: (v.department_id || mine.start || mine.list[0]?.id || '') || undefined,
				outbound_calls: v.outbound_calls
			});
			if (!items) return;
			const answer = await checkExtensions(items);
			planned = items;
			verdicts = answer.items;
			checkedFor = JSON.stringify($state.snapshot(form.values));
		},
		savedMessage: ''
	});
	const effectiveDepartment = $derived(form.values.department_id || mine.start || mine.list[0]?.id || '');

	let planned = $state.raw<NewExtension[]>([]);
	let verdicts = $state.raw<BulkVerdict[]>([]);
	let checkedFor = $state('');
	let adding = $state(false);
	let addError = $state('');

	/** The preview stands for the fields as they are now */
	const current = $derived(checkedFor !== '' && checkedFor === JSON.stringify(form.values));
	const rows = $derived(current ? previewRows(planned, verdicts) : []);
	const toMake = $derived(current ? itemsToMake(planned, verdicts) : []);

	$effect(() => {
		const dept = effectiveDepartment;
		if (!dept) return;
		const ctrl = new AbortController();
		freeNumbers(dept, 1, ctrl.signal).then(
			(list) =>
				untrack(() => {
					if (!form.values.start || form.values.start === lastFree) form.values.start = list[0] ?? '';
					lastFree = form.values.start;
				}),
			() => {}
		);
		return () => ctrl.abort();
	});
	let lastFree = '';

	async function add() {
		adding = true;
		addError = '';
		try {
			const made = await createExtensions(toMake);
			toast.success(
				t(pluralKey('extensions.several_done_one', 'extensions.several_done_other', made.length), {
					count: formatNumber(made.length)
				})
			);
			onsaved();
			onclose();
		} catch (err) {
			addError = err instanceof Error && err.message ? err.message : t('extensions.action_failed');
		} finally {
			adding = false;
		}
	}

	const departmentOptions = $derived(mine.list.map((d) => ({ value: d.id, label: d.name })));
	const outboundOptions = $derived(OUTBOUND_CALLS.map((o) => ({ value: o, label: t(OUTBOUND_KEY[o]) })));
</script>

<Sheet
	class="several-sheet"
	title={t('extensions.several_title')}
	wide
	status={addError || form.status.message}
	statusTone={addError || form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy && !adding}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<p class="sheet-intro">{t('extensions.several_intro')}</p>
		{#if departmentOptions.length > 1}
			<Field label={t('extensions.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('extensions.several_start')}
			hint={t('extensions.several_start_hint')}
			error={form.errors.start}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					inputmode="numeric"
					data-autofocus
					bind:value={form.values.start}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.several_count')} error={form.errors.count} width="short" required>
			{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.values.count} />{/snippet}
		</Field>
		<Field
			label={t('extensions.several_pattern')}
			hint={t('extensions.several_pattern_hint')}
			error={form.errors.pattern}
			required
		>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.values.pattern} />{/snippet}
		</Field>
		<Field label={t('extensions.outbound')}>
			{#snippet children(f)}<Select
					{...f}
					options={outboundOptions}
					bind:value={form.values.outbound_calls}
				/>{/snippet}
		</Field>
	</form>
	{#if current}
		<section class="preview" aria-label={t('extensions.preview')}>
			<BulkPreview {rows} />
		</section>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{#if current && toMake.length}
			<Button type="submit" form={form.id} busy={form.busy}>{t('extensions.check_again')}</Button>
			<Button class="add-several" variant="primary" busy={adding} onclick={() => void add()}
				>{t(pluralKey('extensions.add_n_one', 'extensions.add_n_other', toMake.length), {
					count: formatNumber(toMake.length)
				})}</Button
			>
		{:else}
			<Button class="check-several" variant="primary" type="submit" form={form.id} busy={form.busy}
				>{current ? t('extensions.check_again') : t('extensions.check')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.sheet-intro {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.preview {
		margin-block-start: var(--space-4);
	}
</style>
