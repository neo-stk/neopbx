<!--
  Add or change an outbound rule (route.edit): which calls it takes
  (prefix, length, calling extensions, department), what it does to the
  number (strip and prepend digits) and its one to five trunks in the
  order they are tried. A rule of the whole server needs a system role;
  a department role makes rules of its departments, on trunks they may
  use (trunk_not_assigned).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createOutboundRule,
		updateOutboundRule,
		type OutboundFields,
		type OutboundRule
	} from '#lib/api/callrules.ts';
	import type { Department } from '#lib/api/departments.ts';
	import { allDIDs, type DID, type Trunk } from '#lib/api/trunks.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { extensionsOk, moved, shownNumbers, type Route } from './callrules.ts';

	interface Props {
		rule: OutboundRule | null;
		trunks: Trunk[];
		/** The lines and bridges the rule may name */
		routes: Route[];
		departments: Department[];
		/** May make rules of the whole server */
		serverWide: boolean;
		/** The position a new rule takes: after the last one */
		nextPosition: number;
		onclose: () => void;
		onsaved: () => void;
	}

	let { rule, trunks, routes, departments, serverWide, nextPosition, onclose, onsaved }: Props = $props();

	const adding = untrack(() => rule === null);

	interface Values {
		name: string;
		department_id: string;
		prefix: string;
		min_length: string;
		max_length: string;
		extensions: string;
		strip_digits: string;
		prepend: string;
		trunk_ids: string[];
		/** extension, main, or the number itself */
		shows: string;
	}

	const num = (s: string) => (s.trim() === '' ? 0 : Number(s));
	const small = (s: string, max: number) => {
		const n = num(s);
		return Number.isInteger(n) && n >= 0 && n <= max;
	};

	const form = createForm<Values>({
		initial: untrack(() => ({
			name: rule?.name ?? '',
			department_id: rule?.department_id ?? (serverWide ? '' : (departments[0]?.id ?? '')),
			prefix: rule?.prefix ?? '',
			min_length: rule?.min_length ? String(rule.min_length) : '',
			max_length: rule?.max_length ? String(rule.max_length) : '',
			extensions: rule?.extensions ?? '',
			strip_digits: rule?.strip_digits ? String(rule.strip_digits) : '',
			prepend: rule?.prepend ?? '',
			trunk_ids: rule ? [...rule.trunk_ids] : routes[0] ? [routes[0].id] : [],
			shows: rule?.shows === 'number' ? rule.caller_id : (rule?.shows ?? 'extension')
		})),
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('callrules.name_required'),
			prefix: /^[0-9*#+]{0,20}$/.test(v.prefix.trim()) ? undefined : t('callrules.prefix_invalid'),
			max_length:
				small(v.min_length, 32) &&
				small(v.max_length, 32) &&
				(!num(v.max_length) || num(v.max_length) >= num(v.min_length))
					? undefined
					: t('callrules.length_invalid'),
			extensions: extensionsOk(v.extensions) ? undefined : t('callrules.extensions_invalid'),
			strip_digits: small(v.strip_digits, 20) ? undefined : t('callrules.strip_invalid'),
			prepend: /^[0-9+]{0,20}$/.test(v.prepend.trim()) ? undefined : t('callrules.prepend_invalid'),
			trunk_ids: v.trunk_ids.length ? undefined : t('callrules.trunks_required')
		}),
		submit: async (v) => {
			const body: OutboundFields = {
				name: v.name.trim(),
				department_id: v.department_id,
				prefix: v.prefix.trim(),
				min_length: num(v.min_length),
				max_length: num(v.max_length),
				extensions: v.extensions.replace(/\s/g, ''),
				strip_digits: num(v.strip_digits),
				prepend: v.prepend.trim(),
				trunk_ids: v.trunk_ids,
				shows: v.shows === 'extension' || v.shows === 'main' ? v.shows : 'number',
				caller_id: v.shows === 'extension' || v.shows === 'main' ? '' : v.shows
			};
			if (rule) await updateOutboundRule(rule.id, body);
			else await createOutboundRule({ ...body, position: nextPosition });
			toast.success(t(adding ? 'callrules.rule_added' : 'callrules.rule_saved', { name: v.name.trim() }));
			onsaved();
			onclose();
		}
	});

	const trunkName = (id: string) => routes.find((x) => x.id === id)?.name ?? id;
	const free = $derived(routes.filter((x) => !form.values.trunk_ids.includes(x.id)));
	let adding_trunk = $state('');

	function addTrunk() {
		const id = adding_trunk || free[0]?.id;
		if (!id || form.values.trunk_ids.length >= 5) return;
		form.values.trunk_ids = [...form.values.trunk_ids, id];
		adding_trunk = '';
	}

	let dids = $state.raw<DID[]>([]);
	$effect(() => {
		if (!can('number.view')) return;
		const ctrl = new AbortController();
		allDIDs(ctrl.signal).then(
			(list) => (dids = list),
			() => (dids = [])
		);
		return () => ctrl.abort();
	});
	/* A saved number stays in the list when its line is taken out: the save then says what is wrong */
	const shownOptions = $derived.by(() => {
		const numbers = shownNumbers(form.values.trunk_ids, form.values.department_id, trunks, dids);
		const now = form.values.shows;
		if (now !== 'extension' && now !== 'main' && !numbers.some((n) => n.number === now))
			numbers.push({ number: now, line: '' });
		return [
			{ value: 'extension', label: t('callrules.shows_extension') },
			{ value: 'main', label: t('callrules.shows_main') },
			...numbers.map((n) => ({
				value: n.number,
				label: n.line ? `${phoneText(n.number)} ${n.line}` : phoneText(n.number)
			}))
		];
	});

	const departmentOptions = $derived([
		...(serverWide ? [{ value: '', label: t('callrules.whole_server') }] : []),
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);
</script>

<Sheet
	class="outbound-rule-sheet"
	title={adding ? t('callrules.add_rule_title') : t('callrules.edit_rule_title', { name: rule?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('callrules.rule_name')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} data-autofocus bind:value={form.values.name} />{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('callrules.applies_to')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<FormSection title={t('callrules.when_title')}>
			<Field
				label={t('callrules.prefix')}
				hint={t('callrules.prefix_hint')}
				error={form.errors.prefix}
				width="medium"
			>
				{#snippet children(f)}<Input {...f} inputmode="tel" bind:value={form.values.prefix} />{/snippet}
			</Field>
			<div class="pair">
				<Field label={t('callrules.min_length')} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							bind:value={form.values.min_length}
						/>{/snippet}
				</Field>
				<Field label={t('callrules.max_length')} error={form.errors.max_length} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							bind:value={form.values.max_length}
						/>{/snippet}
				</Field>
			</div>
			<Field
				label={t('callrules.extensions')}
				hint={t('callrules.extensions_hint')}
				error={form.errors.extensions}
				width="host"
			>
				{#snippet children(f)}<Input
						{...f}
						placeholder="200-299,301"
						bind:value={form.values.extensions}
					/>{/snippet}
			</Field>
		</FormSection>
		<FormSection title={t('callrules.number_title')}>
			<div class="pair">
				<Field label={t('callrules.strip')} error={form.errors.strip_digits} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							bind:value={form.values.strip_digits}
						/>{/snippet}
				</Field>
				<Field label={t('callrules.prepend')} error={form.errors.prepend} width="short">
					{#snippet children(f)}<Input {...f} inputmode="tel" bind:value={form.values.prepend} />{/snippet}
				</Field>
			</div>
		</FormSection>
		<FormSection title={t('callrules.trunks_title')}>
			<p class="note">{t('callrules.trunks_note')}</p>
			<ol class="route-trunks" aria-label={t('callrules.trunks_title')}>
				{#each form.values.trunk_ids as id, i (id)}
					<li>
						<span class="pos">{t('callrules.trunk_try', { n: formatNumber(i + 1) })}</span>
						<span class="name">{trunkName(id)}</span>
						<span class="acts">
							<IconButton
								icon="expand_less"
								label={t('callrules.trunk_up', { name: trunkName(id) })}
								disabled={i === 0}
								onclick={() => (form.values.trunk_ids = moved(form.values.trunk_ids, i, i - 1))}
							/>
							<IconButton
								icon="expand_more"
								label={t('callrules.trunk_down', { name: trunkName(id) })}
								disabled={i === form.values.trunk_ids.length - 1}
								onclick={() => (form.values.trunk_ids = moved(form.values.trunk_ids, i, i + 1))}
							/>
							<IconButton
								icon="close"
								label={t('callrules.trunk_remove', { name: trunkName(id) })}
								onclick={() => (form.values.trunk_ids = form.values.trunk_ids.filter((x) => x !== id))}
							/>
						</span>
					</li>
				{/each}
			</ol>
			{#if form.errors.trunk_ids}<p class="error" role="alert">{form.errors.trunk_ids}</p>{/if}
			{#if free.length && form.values.trunk_ids.length < 5}
				<div class="add-trunk">
					<Select
						aria-label={t('callrules.trunk_pick')}
						width="host"
						options={free.map((x) => ({ value: x.id, label: x.name }))}
						bind:value={adding_trunk}
					/>
					<Button size="sm" icon={ICONS.add} onclick={addTrunk}>{t('callrules.trunk_add')}</Button>
				</div>
			{/if}
			<Field label={t('callrules.shows')} hint={t('callrules.shows_hint')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={shownOptions}
						bind:value={form.values.shows}
					/>{/snippet}
			</Field>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('callrules.add_rule') : t('callrules.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.pair {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
	}
	.note {
		margin: 0 0 var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.route-trunks {
		margin: 0 0 var(--space-2);
		padding: 0;
		list-style: none;
	}
	.route-trunks > li {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-1) 0;
		border-block-end: 1px solid var(--rule);
	}
	.pos {
		min-width: 5rem;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.name {
		flex: 1;
		font-weight: var(--strong);
	}
	.acts {
		display: flex;
	}
	.add-trunk {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.error {
		margin: 0 0 var(--space-2);
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
