<!--
  The settings of the selected step, docked beside the map or the list: what
  the step needs to work first, the rest and its own name under More
  settings, where each of its ways goes. A variable named in a setting is
  made when the flow lacks it. Problems show at the setting they are about.
  The start holds what is set for the whole call: where it goes when
  anything goes wrong.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import type { Destination } from '#lib/api/trunks.ts';
	import type { Field as CatalogueField, FlowNode, Variable } from '#lib/api/callflows.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import ConditionField from './ConditionField.svelte';
	import type { Designer } from './designer.svelte.ts';
	import { ensureVariable } from './edits.ts';
	import FieldEditor from './FieldEditor.svelte';
	import { stepIcon } from './icons.ts';
	import { ADD_KEY, portLabel, textOf } from './labels.ts';
	import { optionalPorts } from './lanes.ts';
	import { greetingOf, withGreeting } from './menu.ts';
	import MenuOptions from './MenuOptions.svelte';
	import {
		asksReach,
		componentOf,
		findingsOfField,
		portsOf,
		pruneEdges,
		updateNode,
		withReach
	} from './model.ts';
	import { NEEDED } from './needed.ts';
	import { isAttachment, messageVariables, offersAttachment, stepReason } from './restricted.ts';
	import WaySelect from './WaySelect.svelte';

	interface Props {
		d: Designer;
		node: FlowNode;
		onmenu: (id: string, anchor: HTMLElement, at: null) => void;
		/** Opens the settings of the whole flow */
		onflow: () => void;
	}

	let { d, node, onmenu, onflow }: Props = $props();

	const uid = $props.id();
	let body = $state<HTMLElement | null>(null);
	const editor = $derived(d.editor);
	const reason = $derived(stepReason(d.restricted, d.doc, node));
	const isMenu = $derived(node.type === 'menu');
	const isCondition = $derived(node.type === 'condition');

	const shown = (f: CatalogueField) =>
		!(node.type === 'transfer' && f.name === 'destination' && node.config.target !== 'destination') &&
		!(node.type === 'transfer' && f.name === 'number' && node.config.target !== 'number') &&
		!(f.name === 'reach' && !asksReach(node.type, node.config)) &&
		// Another class of music only where music plays, or where one is set all the same
		!(
			node.type === 'discord' &&
			f.name === 'music_class' &&
			node.config.waiting !== 'music' &&
			!node.config.music_class
		) &&
		// How long and with which sound a call rings only where it does; its message always comes
		!(
			node.type === 'discord' &&
			(['ring_seconds', 'sound_ring'].includes(f.name)
				? node.config.enter !== 'ring'
				: f.name === 'chat_message' && node.config.enter === 'ring')
		) &&
		(!isAttachment(node, f.name) || offersAttachment(d.doc, node));
	const fields = $derived((componentOf(d.catalogue, node.type)?.fields ?? []).filter(shown));
	const needed = $derived(fields.filter((f) => NEEDED[node.type]?.includes(f.name)));
	const more = $derived(
		fields.filter((f) => !NEEDED[node.type]?.includes(f.name) && !(isMenu && f.name === 'options'))
	);
	/** The ways set here; a menu's and a condition's are with their keys and branches */
	const ways = $derived.by(() => {
		if (isMenu || isCondition) return [];
		const ports = portsOf(node, d.catalogue);
		const optional = optionalPorts(node, d.catalogue);
		return ports.length > 1 || ports.some((p) => optional.has(p)) ? ports : [];
	});
	const problems = $derived(d.problems.get(node.id) ?? []);
	/** The problems no setting here shows: a way that leads nowhere, a step no call reaches */
	const loose = $derived(
		problems.filter((f) => !fields.some((x) => f.field === x.name || f.field.startsWith(`${x.name}.`)))
	);
	// The page makes a panel for each step: More settings opens on a problem and then stays as it is
	let moreOpen = $state(
		untrack(() => more.some((f) => findingsOfField(problems, node.id, f.name).length > 0))
	);
	let waysOpen = $state(false);

	const NUMBER_VARIABLES = new Set([
		'http_request:status_variable',
		'loop:variable',
		'queue_status:waiting_variable',
		'queue_status:longest_variable'
	]);
	const kindOf = (name: string) => (NUMBER_VARIABLES.has(`${node.type}:${name}`) ? 'number' : 'string');

	function setField(field: CatalogueField, value: unknown) {
		if (locked(field.name)) return;
		if (isMenu && field.name === 'prompts') {
			editor.apply(
				withGreeting(d.doc, node, value as Record<string, unknown>[]),
				`cfg:${node.id}:${field.name}`
			);
			return;
		}
		const config = { ...node.config, [field.name]: value };
		if (node.type === 'discord') {
			// What goes out of sight with this choice goes with it, or it would still count
			if (field.name === 'waiting' && value !== 'music' && config.music_class) config.music_class = '';
			if (field.name === 'enter' && value !== 'ring' && config.sound_ring) config.sound_ring = '';
		}
		let next = updateNode(d.doc, node.id, {
			config: ['transfer', 'make_call'].includes(node.type)
				? withReach(node.type, node.config, config)
				: config
		});
		if (field.kind === 'variable' && typeof value === 'string' && value)
			next = ensureVariable(next, value, kindOf(field.name));
		if ((field.kind === 'assignments' || field.kind === 'extracts') && Array.isArray(value))
			for (const row of value as { variable?: string }[])
				if (row?.variable) next = ensureVariable(next, row.variable);
		editor.apply(pruneEdges(next, d.catalogue), `cfg:${node.id}:${field.name}`);
	}

	/** With a recording the whole mail is not the person's to change, but taking the recording off stays possible */
	function locked(field: string): boolean {
		if (d.readonly) return true;
		if (!reason) return false;
		if (node.type !== 'email') return true;
		return isAttachment(node, field) !== !!node.config.recording;
	}

	function variablesFor(field: string): readonly Variable[] {
		if (!isAttachment(node, field)) return d.doc.variables;
		// Without the permission the message attached can only be taken off
		if (reason) return d.doc.variables.filter((v) => v.name === node.config.recording);
		const messages = messageVariables(d.doc);
		return d.doc.variables.filter((v) => messages.includes(v.name));
	}

	// The setting a problem or a new step leads to gets the keyboard
	$effect(() => {
		const f = d.field;
		if (!f) return;
		untrack(() => {
			if (more.some((x) => x.name === f.name)) moreOpen = true;
			if (ways.includes(f.name)) waysOpen = true;
		});
		void tick().then(() => {
			if (d.field !== f) return;
			d.field = null;
			const at = f.name ? body?.querySelector(`[data-field="${CSS.escape(f.name)}"]`) : body;
			const el = (at ?? body)?.querySelector<HTMLElement>(
				':is(input, select, textarea)[aria-invalid="true"], :is(input, select, textarea):not(:disabled)'
			);
			el?.focus();
			el?.scrollIntoView?.({ block: 'nearest' });
		});
	});
</script>

{#snippet fieldOf(field: CatalogueField)}
	<div data-field={field.name}>
		{#if isCondition && field.name === 'branches'}
			<ConditionField {d} {node} disabled={d.readonly} onchange={(v) => setField(field, v)} />
		{:else}
			<FieldEditor
				{node}
				{field}
				value={isMenu && field.name === 'prompts' ? greetingOf(node) : node.config[field.name]}
				variables={variablesFor(field.name)}
				providers={d.catalogue?.providers ?? []}
				extensions={d.extensions}
				schedules={d.scheduleOptions}
				findings={problems}
				departmentId={d.flow?.department_id ?? ''}
				promptOptions={d.promptOptions}
				recordings={messageVariables(d.doc)}
				builtins={(d.catalogue?.builtins ?? []).map((b) => b.name)}
				queues={d.queues}
				discordChannels={d.discordChannels}
				flows={d.flows}
				disabled={locked(field.name)}
				onchange={(v) => setField(field, v)}
			/>
		{/if}
	</div>
{/snippet}

<section class="panel" aria-labelledby={`${uid}-title`}>
	<header>
		<Icon name={stepIcon(node.type)} />
		<h2 id={`${uid}-title`}>
			{node.type === 'start' ? t('callflows.story.start') : textOf(ADD_KEY, node.type)}
		</h2>
		{#if node.type !== 'start'}
			<IconButton
				icon="more_vert"
				aria-haspopup="menu"
				label={t('callflows.step_actions', { step: d.nameOf(node.id) })}
				onclick={(e) => onmenu(node.id, e.currentTarget, null)}
			/>
		{/if}
		<IconButton class="panel-close" icon="close" label={t('common.close')} onclick={() => d.close()} />
	</header>
	<div class="body" bind:this={body}>
		{#each loose as f, i (i)}<p class={['loose', f.severity]}>{f.message}</p>{/each}
		{#if reason}<p class="reason">{reason}</p>{/if}
		{#if node.type === 'record_call'}<p class="reason">{t('callflows.type_about.record_call')}</p>{/if}
		{#if node.type === 'start'}
			<p class="reason">
				{d.flow?.published_version
					? t('callflows.runs_version', { version: formatNumber(d.flow.published_version) })
					: t('callflows.runs_nothing')}
			</p>
			<Field label={t('callflows.story.fallback')}>
				{#snippet children(f)}<DestinationPicker
						id={f.id}
						department={d.flow?.department_id}
						none={t('callflows.fallback_none')}
						value={d.doc.fallback}
						disabled={d.readonly}
						onchange={(x: Destination | null) => editor.apply({ ...d.doc, fallback: x })}
					/>{/snippet}
			</Field>
			<Button flush icon={ICONS.settings} aria-haspopup="dialog" onclick={onflow}
				>{t('callflows.document_title')}</Button
			>
		{/if}
		{#each needed as field (field.name)}{@render fieldOf(field)}{/each}
		{#if isMenu}<MenuOptions {d} {node} />{/if}
		{#if ways.length}
			<Disclosure title={t('callflows.story.ways')} level={3} bind:open={waysOpen}>
				{#each ways as port (port)}
					<div data-field={port}><WaySelect {d} {node} {port} label={portLabel(node, port)} /></div>
				{/each}
			</Disclosure>
		{/if}
		{#if node.type !== 'start'}
			<Disclosure title={t('callflows.story.more_settings')} level={3} bind:open={moreOpen}>
				<Field label={t('callflows.step_name')}>
					{#snippet children(f)}<Input
							{...f}
							value={node.label}
							maxlength={80}
							disabled={locked('label')}
							oninput={(e) =>
								editor.apply(
									updateNode(d.doc, node.id, { label: e.currentTarget.value }),
									`label:${node.id}`
								)}
						/>{/snippet}
				</Field>
				{#each more as field (field.name)}{@render fieldOf(field)}{/each}
			</Disclosure>
		{/if}
	</div>
</section>

<style>
	.panel {
		display: flex;
		flex: 1;
		flex-direction: column;
		min-block-size: 0;
		min-inline-size: 0;
	}
	header {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-3) var(--space-3) var(--space-2) var(--space-4);
	}
	header > :global(.material-icons) {
		color: var(--np-ink-2);
	}
	h2 {
		flex: 1;
		min-inline-size: 0;
		margin: 0;
		font-size: var(--text-md);
		overflow-wrap: anywhere;
	}
	.body {
		display: grid;
		flex: 1;
		align-content: start;
		gap: var(--space-4);
		min-block-size: 0;
		padding: var(--space-2) var(--space-4) var(--space-6);
		overflow-y: auto;
	}
	.body > * {
		min-inline-size: 0;
	}
	.body :global(.form-group:last-child),
	.body > div > :global(.form-group) {
		margin-block-end: 0;
	}
	/* The folded groups are no grid: their fields keep the same distance */
	.body :global(details [data-field] + [data-field]) {
		margin-block-start: var(--space-4);
	}
	.loose,
	.reason {
		margin: 0;
	}
	.loose.error {
		color: var(--danger);
	}
	.loose.warning {
		color: var(--np-amber);
	}
</style>
