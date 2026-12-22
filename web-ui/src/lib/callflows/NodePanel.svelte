<!--
  The properties of the selected node: its label, every setting of its
  component (FieldEditor), where each output leads (a select per output:
  the keyboard's way to connect nodes), its problems, and Delete apart at
  the end. Without a selection it says how to choose a node.
-->
<script lang="ts">
	import type { Catalogue, Finding, Variable } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { FlowEditor } from './editor.svelte.ts';
	import FieldEditor from './FieldEditor.svelte';
	import { greetingOf, menuOptions, withGreeting } from './menu.ts';
	import MenuOptions from './story/MenuOptions.svelte';
	import { componentOf, connect, portsOf, pruneEdges, targetOf, updateNode } from './model.ts';
	import { portLabel, textOf, TYPE_ABOUT_KEY, typeName } from './labels.ts';
	import { isAttachment, messageVariables, offersAttachment } from './restricted.ts';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		editor: FlowEditor;
		catalogue: Catalogue | null;
		findings: readonly Finding[];
		extensions: readonly Option[];
		schedules: readonly Option[];
		queues?: Option[];
		/** The other flows a sub-flow step may run */
		flows?: Option[];
		/** The catalogue's prompts, for what a menu's keys say */
		promptOptions?: Option[];
		departmentId: string;
		readonly?: boolean;
		/** Why settings of the step are not the person's to change */
		reason?: string;
		ondelete: (id: string) => void;
		headingId?: string;
	}

	let {
		editor,
		catalogue,
		findings,
		extensions,
		schedules,
		queues = [],
		flows = [],
		promptOptions = [],
		departmentId,
		readonly = false,
		reason = '',
		ondelete,
		headingId
	}: Props = $props();

	const node = $derived(editor.doc.nodes.find((n) => n.id === editor.selected) ?? null);
	const comp = $derived(node ? componentOf(catalogue, node.type) : undefined);
	const own = $derived(node ? findings.filter((f) => f.node_id === node.id) : []);
	const errors = $derived(own.filter((f) => f.severity === 'error'));
	const warnings = $derived(own.filter((f) => f.severity === 'warning'));
	const variables = $derived<readonly Variable[]>(editor.doc.variables);
	/** The outputs set here; a menu's keys are set with their options */
	const outputs = $derived(
		node
			? portsOf(node, catalogue).filter(
					(p) => !(node.type === 'menu' && menuOptions(node).some((o) => o.key === p))
				)
			: []
	);
	const targets = $derived(
		editor.doc.nodes
			.filter((n) => n.type !== 'start')
			.map((n) => ({
				value: n.id,
				label: t('callflows.target_option', { name: n.label || typeName(n.type), id: n.id })
			}))
	);

	function setField(name: string, value: unknown) {
		if (!node) return;
		const next = updateNode(editor.doc, node.id, { config: { ...node.config, [name]: value } });
		editor.apply(pruneEdges(next, catalogue), `cfg:${node.id}:${name}`);
	}

	function setLabel(label: string) {
		if (!node) return;
		editor.apply(updateNode(editor.doc, node.id, { label }), `label:${node.id}`);
	}

	function setTarget(port: string, to: string) {
		if (!node) return;
		editor.apply(connect(editor.doc, node.id, port, to));
	}

	/** With a recording the whole mail is not the person's to change, but taking the recording off stays possible */
	function locked(field: string): boolean {
		if (!reason || !node) return false;
		if (node.type !== 'email') return true;
		return isAttachment(node, field) !== !!node.config.recording;
	}

	function variablesFor(field: string): readonly Variable[] {
		if (!node || !isAttachment(node, field)) return editor.doc.variables;
		const messages = messageVariables(editor.doc);
		return editor.doc.variables.filter((v) => messages.includes(v.name));
	}
</script>

<section class="panel" aria-labelledby={headingId}>
	{#if !node}
		<h2 id={headingId} class="panel-title">{t('callflows.panel_title')}</h2>
		<p class="panel-empty">{t('callflows.panel_empty')}</p>
	{:else}
		<h2 id={headingId} class="panel-title">{node.label || typeName(node.type)}</h2>
		<p class="panel-about">
			{textOf(TYPE_ABOUT_KEY, node.type, '')}
			<span class="panel-id">{t('callflows.node_id', { id: node.id })}</span>
		</p>
		{#if errors.length}
			<Notice tone="danger" title={t('callflows.panel_errors')}>
				<ul class="panel-findings">
					{#each errors as f, i (i)}<li>{f.message}</li>{/each}
				</ul>
			</Notice>
		{/if}
		{#if warnings.length}
			<Notice tone="warning" title={t('callflows.panel_warnings')}>
				<ul class="panel-findings">
					{#each warnings as f, i (i)}<li>{f.message}</li>{/each}
				</ul>
			</Notice>
		{/if}
		{#if reason}<p>{reason}</p>{/if}
		<Field label={t('callflows.label')} hint={t('callflows.label_hint')}>
			{#snippet children(f)}<Input
					{...f}
					class="node-label"
					value={node.label}
					maxlength={80}
					disabled={readonly || locked('label')}
					oninput={(e) => setLabel(e.currentTarget.value)}
				/>{/snippet}
		</Field>
		{#each comp?.fields ?? [] as field (field.name)}
			{#if node.type === 'menu' && field.name === 'options'}
				<!-- A menu's keys are set with their options (#1017) -->
				<MenuOptions {editor} {node} {promptOptions} {targets} {readonly} onsend={setTarget} />
			{:else if node.type === 'menu' && field.name === 'prompts'}
				<FieldEditor
					{node}
					{field}
					value={greetingOf(node)}
					{variables}
					providers={catalogue?.providers ?? []}
					{extensions}
					{schedules}
					{promptOptions}
					{findings}
					{departmentId}
					disabled={readonly}
					onchange={(v) =>
						editor.apply(
							withGreeting(editor.doc, node, v as Record<string, unknown>[]),
							`cfg:${node.id}:prompts`
						)}
				/>
			{:else if (!isAttachment(node, field.name) || offersAttachment(editor.doc, node)) && !(node.type === 'transfer' && field.name === 'destination' && node.config.target !== 'destination') && !(node.type === 'transfer' && field.name === 'number' && node.config.target !== 'number')}
				<FieldEditor
					{node}
					{field}
					value={node.config[field.name]}
					variables={variablesFor(field.name)}
					providers={catalogue?.providers ?? []}
					{extensions}
					{schedules}
					{queues}
					{flows}
					{promptOptions}
					{findings}
					{departmentId}
					disabled={readonly || locked(field.name)}
					onchange={(v) => setField(field.name, v)}
				/>
			{/if}
		{/each}
		{#if outputs.length}
			<h3 class="panel-sub">{t('callflows.outputs')}</h3>
			{#each outputs as port (port)}
				<Field label={t('callflows.output_of', { port: portLabel(node, port) })}>
					{#snippet children(f)}<Select
							{...f}
							class="output-select"
							options={[{ value: '', label: t('callflows.leads_nowhere') }, ...targets]}
							value={targetOf(editor.doc, node.id, port)}
							disabled={readonly}
							onchange={(e) => setTarget(port, e.currentTarget.value)}
						/>{/snippet}
				</Field>
			{/each}
		{/if}
		{#if node.type !== 'start' && !readonly}
			<div class="panel-danger">
				<Button variant="danger-quiet" icon={ICONS.delete} onclick={() => ondelete(node.id)}
					>{t('callflows.delete_node')}</Button
				>
			</div>
		{/if}
	{/if}
</section>

<style>
	.panel-title {
		margin: 0 0 var(--space-1);
		font-size: var(--text-lg);
	}
	.panel-sub {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-md);
	}
	.panel-about,
	.panel-empty {
		color: var(--text-muted);
		margin: 0 0 var(--space-4);
	}
	.panel-id {
		display: block;
		font-size: var(--text-sm);
	}
	.panel-findings {
		margin: 0;
		padding-inline-start: var(--space-4);
	}
	.panel-danger {
		margin-block-start: var(--space-6);
		padding-block-start: var(--space-4);
		border-block-start: 1px solid var(--rule);
	}
</style>
