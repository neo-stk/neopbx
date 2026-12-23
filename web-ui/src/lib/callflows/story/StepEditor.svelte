<!--
  The settings of one step, opened in place under its sentence: the few
  settings that make the step work first, the rest under More settings,
  then what the step can do (add a step after it, copy, cut, remove).
  A variable named in a setting is made when the flow lacks it. Problems
  show at the setting they are about (FieldEditor).
-->
<script lang="ts">
	import type {
		Catalogue,
		Field as CatalogueField,
		Finding,
		FlowNode,
		Variable
	} from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { FlowEditor } from '../editor.svelte.ts';
	import FieldEditor from '../FieldEditor.svelte';
	import { componentOf, findingsOfField, pruneEdges, updateNode } from '../model.ts';
	import { isAttachment, messageVariables, offersAttachment } from '../restricted.ts';
	import { ensureVariable } from '../story.ts';
	import { greetingOf, menuOptions, withGreeting } from '../menu.ts';
	import MenuOptions from './MenuOptions.svelte';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		node: FlowNode;
		editor: FlowEditor;
		catalogue: Catalogue | null;
		findings: readonly Finding[];
		extensions: readonly Option[];
		schedules: readonly Option[];
		promptOptions: Option[];
		queues?: Option[];
		/** The other flows a sub-flow step may run */
		flows?: Option[];
		/** The step's ways on, when it has several: each with its words and where it leads */
		ways?: { port: string; label: string; to: string; optional?: boolean }[];
		/** Steps a way can go on at */
		targets?: Option[];
		departmentId: string;
		readonly?: boolean;
		/** Why settings of the step are not the person's to change */
		reason?: string;
		/** The step has one way on, so a step can be added after it */
		canAddAfter: boolean;
		onaddafter: () => void;
		oncopy: () => void;
		oncut: () => void;
		onremove: () => void;
		onclose: () => void;
		/** Adds a step where a way leads */
		onaddat?: (port: string) => void;
		/** Sends a way on at another step; '' leads it nowhere */
		onsend?: (port: string, to: string) => void;
	}

	let {
		node,
		editor,
		catalogue,
		findings,
		extensions,
		schedules,
		promptOptions,
		queues = [],
		flows = [],
		ways = [],
		targets = [],
		departmentId,
		readonly = false,
		reason = '',
		canAddAfter,
		onaddafter,
		oncopy,
		oncut,
		onremove,
		onclose,
		onaddat,
		onsend
	}: Props = $props();

	/** The settings each step needs to work; the rest are under More settings */
	const NEEDED: Readonly<Record<string, readonly string[]>> = {
		play: ['prompts'],
		menu: ['prompts'],
		input: ['prompts', 'variable', 'min_digits', 'max_digits'],
		record: ['prompts', 'variable', 'max_seconds'],
		transfer: ['target', 'destination', 'number'],
		disconnect: ['prompts'],
		speech_input: ['prompts', 'variable'],
		condition: ['branches'],
		date_time: ['times', 'dates'],
		office_hours: ['schedule_id'],
		set: ['assignments'],
		loop: ['count'],
		log: ['message'],
		http_request: ['method', 'url', 'extract'],
		lookup: ['provider', 'number', 'name_variable'],
		email: ['to', 'subject', 'body', 'recording'],
		make_call: ['extension_id', 'number', 'when'],
		extension_status: ['extension_id', 'variable'],
		set_language: ['language'],
		queue_status: ['queue_id'],
		agent_login: ['action', 'queue_id'],
		record_call: ['record'],
		send_sms: ['to', 'text'],
		chat_post: ['text'],
		webhook_event: ['event', 'variables'],
		sub_flow: ['flow_id', 'inputs', 'outputs'],
		tag_call: ['tag'],
		show_caller_as: ['name']
	};

	const comp = $derived(componentOf(catalogue, node.type));
	const shown = (f: CatalogueField) =>
		!(node.type === 'transfer' && f.name === 'destination' && node.config.target !== 'destination') &&
		!(node.type === 'transfer' && f.name === 'number' && node.config.target !== 'number') &&
		(!isAttachment(node, f.name) || offersAttachment(editor.doc, node));
	const needed = $derived(
		(comp?.fields ?? []).filter((f) => (NEEDED[node.type] ?? []).includes(f.name) && shown(f))
	);
	const more = $derived(
		(comp?.fields ?? []).filter(
			(f) =>
				!(NEEDED[node.type] ?? []).includes(f.name) &&
				shown(f) &&
				// A menu's keys are set with their options (#1017)
				!(node.type === 'menu' && f.name === 'options')
		)
	);
	const isMenu = $derived(node.type === 'menu');
	/** The menu's own ways (no key, wrong keys); the keys' ways are with their options */
	const shownWays = $derived(
		isMenu ? ways.filter((w) => !menuOptions(node).some((o) => o.key === w.port)) : ways
	);
	const moreHasProblem = $derived(more.some((f) => findingsOfField(findings, node.id, f.name).length > 0));
	const NUMBER_VARIABLES = new Set([
		'loop:variable',
		'queue_status:waiting_variable',
		'queue_status:longest_variable'
	]);
	const variableType = (name: string) => (NUMBER_VARIABLES.has(`${node.type}:${name}`) ? 'number' : 'string');

	function setField(field: CatalogueField, value: unknown) {
		let next = updateNode(editor.doc, node.id, { config: { ...node.config, [field.name]: value } });
		if (field.kind === 'variable' && typeof value === 'string' && value)
			next = ensureVariable(next, value, variableType(field.name));
		if ((field.kind === 'assignments' || field.kind === 'extracts') && Array.isArray(value))
			for (const row of value as { variable?: string }[])
				if (row?.variable) next = ensureVariable(next, row.variable);
		editor.apply(pruneEdges(next, catalogue), `cfg:${node.id}:${field.name}`);
	}

	function setLabel(label: string) {
		editor.apply(updateNode(editor.doc, node.id, { label }), `label:${node.id}`);
	}

	/** With a recording the whole mail is not the person's to change, but taking the recording off stays possible */
	function locked(field: string): boolean {
		if (!reason) return false;
		if (node.type !== 'email') return true;
		return isAttachment(node, field) !== !!node.config.recording;
	}

	function variablesFor(field: string): readonly Variable[] {
		if (!isAttachment(node, field)) return editor.doc.variables;
		const messages = messageVariables(editor.doc);
		return editor.doc.variables.filter((v) => messages.includes(v.name));
	}
</script>

{#snippet fieldOf(field: CatalogueField)}
	<FieldEditor
		{node}
		{field}
		value={isMenu && field.name === 'prompts' ? greetingOf(node) : node.config[field.name]}
		variables={variablesFor(field.name)}
		providers={catalogue?.providers ?? []}
		{extensions}
		{schedules}
		{findings}
		{departmentId}
		{promptOptions}
		{queues}
		{flows}
		newVariables
		disabled={readonly || locked(field.name)}
		onchange={(v) =>
			isMenu && field.name === 'prompts'
				? editor.apply(
						withGreeting(editor.doc, node, v as Record<string, unknown>[]),
						`cfg:${node.id}:prompts`
					)
				: setField(field, v)}
	/>
{/snippet}

<div class="step-editor">
	{#if reason}<p>{reason}</p>{/if}
	{#if node.type === 'record_call'}<p>{t('callflows.type_about.record_call')}</p>{/if}
	{#each needed as field (field.name)}{@render fieldOf(field)}{/each}
	{#if isMenu}
		<MenuOptions {editor} {node} {promptOptions} {targets} {readonly} {onsend} />
	{/if}
	{#if shownWays.length > 1 || shownWays.some((w) => w.optional)}
		<h4 class="ways-title">{t('callflows.story.ways')}</h4>
		{#each shownWays as w (w.port)}
			<div class="way-row">
				<Field label={w.label} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={[{ value: '', label: t('callflows.story.nothing_yet') }, ...targets]}
							value={w.to}
							disabled={readonly}
							onchange={(e) => onsend?.(w.port, e.currentTarget.value)}
						/>{/snippet}
				</Field>
				{#if !readonly}
					<Button size="sm" icon={ICONS.add} onclick={() => onaddat?.(w.port)}
						>{t('callflows.story.add_here')}</Button
					>
				{/if}
			</div>
		{/each}
	{/if}
	{#if more.length || node.type !== 'start'}
		<Disclosure title={t('callflows.story.more_settings')} level={4} open={moreHasProblem}>
			<Field label={t('callflows.label')} hint={t('callflows.story.label_hint')}>
				{#snippet children(f)}<Input
						{...f}
						value={node.label}
						maxlength={80}
						disabled={readonly || locked('label')}
						oninput={(e) => setLabel(e.currentTarget.value)}
					/>{/snippet}
			</Field>
			{#each more as field (field.name)}{@render fieldOf(field)}{/each}
		</Disclosure>
	{/if}
	<div class="step-actions">
		{#if !readonly}
			{#if canAddAfter}
				<Button size="sm" variant="ghost" icon={ICONS.add} onclick={onaddafter}
					>{t('callflows.story.add_after')}</Button
				>
			{/if}
			{#if node.type !== 'start'}
				<Button size="sm" variant="ghost" icon={ICONS.copy} onclick={oncopy}
					>{t('callflows.story.copy')}</Button
				>
				<Button size="sm" variant="ghost" onclick={oncut}>{t('callflows.story.cut')}</Button>
				<Button size="sm" variant="danger-quiet" icon={ICONS.delete} onclick={onremove}
					>{t('callflows.story.remove')}</Button
				>
			{/if}
		{/if}
		<Button size="sm" variant="link" class="step-done" onclick={onclose}>{t('callflows.story.done')}</Button>
	</div>
</div>

<style>
	.step-editor {
		display: grid;
		gap: var(--space-3);
		padding-block: var(--space-3) var(--space-4);
		max-inline-size: 40rem;
	}
	.ways-title {
		margin: var(--space-2) 0 0;
		font-size: var(--text-md);
	}
	.way-row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-3);
		align-items: flex-end;
	}
	.step-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.step-actions :global(.step-done) {
		margin-inline-start: auto;
	}
</style>
