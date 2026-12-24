<!--
  The branches of a condition, checked in order: for each what must be
  true, built from a value, a comparison and what to compare with, and where
  the call goes then. The expression can be written instead; one that is
  more than rows can say opens that way.
-->
<script lang="ts">
	import { SvelteMap, SvelteSet } from 'svelte/reactivity';
	import type { FlowNode } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import {
		expressionOf,
		needsValue,
		OP_KEY,
		opsOf,
		ruleOf,
		valueName,
		type Op,
		type Rule,
		type Test
	} from './condition.ts';
	import type { Designer } from './designer.svelte.ts';
	import { EXAMPLE } from './labels.ts';
	import { findingsOfField } from './model.ts';
	import WaySelect from './WaySelect.svelte';

	interface Branch {
		id: string;
		label: string;
		when: string;
	}

	interface Props {
		d: Designer;
		node: FlowNode;
		disabled?: boolean;
		onchange: (value: Branch[]) => void;
	}

	let { d, node, disabled = false, onchange }: Props = $props();

	const branches = $derived(Array.isArray(node.config.branches) ? (node.config.branches as Branch[]) : []);
	const kinds = $derived(
		new Map([
			...(d.catalogue?.builtins ?? []).map((b) => [b.name, b.type] as const),
			...d.doc.variables.map((v) => [v.name, v.type] as const)
		])
	);
	const kindOf = (name: string) => kinds.get(name);
	const values = $derived([...kinds.keys()].map((k) => ({ value: k, label: valueName(k) })));

	/** The branches whose expression is shown as it is written */
	const written = new SvelteSet<string>();
	/** Rows as they are being filled in: "is" with nothing to compare yet reads back as "is empty" */
	const draft = new SvelteMap<string, Rule>();

	function rowsOf(b: Branch): Rule | null {
		const own = draft.get(b.id);
		if (own && expressionOf(own, kindOf) === b.when) return own;
		if (!b.when.trim()) return { all: true, tests: [{ value: '', op: 'is', to: '' }] };
		return ruleOf(b.when, kindOf);
	}

	const set = (i: number, change: Partial<Branch>) =>
		onchange(branches.map((b, j) => (j === i ? { ...b, ...change } : b)));

	function setRule(i: number, rule: Rule) {
		const b = branches[i];
		if (!b) return;
		draft.set(b.id, rule);
		set(i, { when: expressionOf(rule, kindOf) });
	}

	function setTest(i: number, rule: Rule, n: number, change: Partial<Test>) {
		setRule(i, {
			...rule,
			tests: rule.tests.map((x, j) => {
				if (j !== n) return x;
				const next = { ...x, ...change };
				const ops = opsOf(kindOf(next.value) ?? 'string');
				return ops.includes(next.op) ? next : { ...next, op: ops[0] as Op };
			})
		});
	}

	function add() {
		const taken = new Set(branches.map((b) => b.id));
		let n = branches.length + 1;
		while (taken.has(`branch_${n}`)) n++;
		onchange([...branches, { id: `branch_${n}`, label: '', when: '' }]);
	}
</script>

{#each branches as b, i (b.id)}
	{@const rule = rowsOf(b)}
	{@const errors = [
		...findingsOfField(d.findings, node.id, `branches.${i}`),
		...findingsOfField(d.findings, node.id, `branches.${b.id}`)
	]}
	<fieldset>
		<legend
			>{branches.length > 1
				? t('callflows.branch_n', { n: String(i + 1) })
				: t('callflows.branch_if')}</legend
		>
		{#if rule && !written.has(b.id)}
			{#each rule.tests as x, n (n)}
				{@const ops = opsOf(kindOf(x.value) ?? 'string')}
				{#if n > 0}
					<Select
						small
						width="short"
						aria-label={t('callflows.join_label')}
						options={[
							{ value: 'and', label: t('callflows.join_and') },
							{ value: 'or', label: t('callflows.join_or') }
						]}
						value={rule.all ? 'and' : 'or'}
						{disabled}
						onchange={(e) => setRule(i, { ...rule, all: e.currentTarget.value === 'and' })}
					/>
				{/if}
				<div class="test">
					<Select
						aria-label={t('callflows.test_value')}
						options={x.value ? values : [{ value: '', label: t('callflows.pick') }, ...values]}
						value={x.value}
						{disabled}
						onchange={(e) => setTest(i, rule, n, { value: e.currentTarget.value })}
					/>
					<Select
						aria-label={t('callflows.test_op')}
						options={ops.map((o) => ({ value: o, label: t(OP_KEY[o]) }))}
						value={x.op}
						{disabled}
						onchange={(e) => setTest(i, rule, n, { op: e.currentTarget.value as Op })}
					/>
					{#if needsValue(x.op)}
						<Input
							aria-label={t('callflows.test_to')}
							value={x.to}
							inputmode={kindOf(x.value) === 'number' ? 'decimal' : undefined}
							{disabled}
							oninput={(e) => setTest(i, rule, n, { to: e.currentTarget.value })}
						/>
					{/if}
					{#if rule.tests.length > 1 && !disabled}
						<IconButton
							icon={ICONS.delete}
							label={t('callflows.test_remove')}
							onclick={() => setRule(i, { ...rule, tests: rule.tests.filter((_, j) => j !== n) })}
						/>
					{/if}
				</div>
			{/each}
		{:else}
			<Input
				aria-label={t('callflows.branch_when')}
				placeholder={EXAMPLE.when}
				spellcheck={false}
				value={b.when}
				{disabled}
				oninput={(e) => set(i, { when: e.currentTarget.value })}
			/>
		{/if}
		{#each errors as f, n (n)}<p class="error">{f.message}</p>{/each}
		{#if !disabled}
			<div class="acts">
				{#if rule && !written.has(b.id)}
					<Button
						size="sm"
						flush
						icon={ICONS.add}
						onclick={() => setRule(i, { ...rule, tests: [...rule.tests, { value: '', op: 'is', to: '' }] })}
						>{t('callflows.test_add')}</Button
					>
					<Button size="sm" variant="ghost" onclick={() => written.add(b.id)}
						>{t('callflows.write_expression')}</Button
					>
				{:else if rule}
					<Button size="sm" flush variant="ghost" onclick={() => written.delete(b.id)}
						>{t('callflows.build_condition')}</Button
					>
				{/if}
				{#if branches.length > 1}
					<Button
						size="sm"
						variant="danger-quiet"
						onclick={() => onchange(branches.filter((_, j) => j !== i))}
						>{t('callflows.branch_remove')}</Button
					>
				{/if}
			</div>
		{/if}
		<WaySelect {d} {node} port={b.id} label={t('callflows.story.option_goes')} />
		<Field label={t('callflows.branch_name')}>
			{#snippet children(f)}<Input
					{...f}
					value={b.label}
					maxlength={80}
					{disabled}
					oninput={(e) => set(i, { label: e.currentTarget.value })}
				/>{/snippet}
		</Field>
	</fieldset>
{/each}
{#if !disabled}
	<div><Button size="sm" flush icon={ICONS.add} onclick={add}>{t('callflows.add_branch')}</Button></div>
{/if}
<WaySelect {d} {node} port="else" label={t('callflows.port.else')} />

<style>
	fieldset {
		display: grid;
		gap: var(--space-2);
		min-inline-size: 0;
		margin: 0;
		padding: 0 0 var(--space-3);
		border: 0;
		border-block-end: 1px solid var(--rule);
	}
	legend {
		margin-block-end: var(--space-2);
		padding: 0;
		font-weight: var(--strong);
	}
	.test {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
		gap: var(--space-2);
		align-items: center;
	}
	.test > :global(:first-child) {
		grid-column: 1 / -1;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-2);
	}
	.error {
		margin: 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
	fieldset :global(.form-group) {
		margin-block-end: 0;
	}
</style>
