<!--
  The flow as a story (docs/flow-designer.md): each step one sentence, a
  step's ways on as indented branches that fold, "go on at" links where
  ways meet, open rows where a way leads nowhere, and the steps no call
  reaches last. Choosing a sentence opens its settings in place.

  Keyboard: Up and Down go from row to row, Left folds a branch or goes
  to the branch above, Right unfolds, Enter or Space opens a step's
  settings or follows a "go on at", Insert adds a step after it, Delete
  removes it, Ctrl+C, Ctrl+X and Ctrl+V copy, cut and paste, Ctrl+Z and
  Ctrl+Y undo and redo, Ctrl+F searches.
-->
<script lang="ts">
	import { tick } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import type { Catalogue, Figures, Finding, FlowNode } from '#lib/api/callflows.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import type { FlowEditor } from '../editor.svelte.ts';
	import { componentOf, connect, defaultsOf, portsOf, targetOf } from '../model.ts';
	import { fieldLabel } from '../labels.ts';
	import { refusal, restrictedIn, stepReason, type Restricted } from '../restricted.ts';
	import { saysLine, sentence, wayText, type Names } from '../sentence.ts';
	import {
		branchesAbove,
		copySteps,
		ensureVariable,
		freeVariable,
		insertStep,
		jumpTo,
		NEW_VARIABLE,
		onlyFrom,
		optionalPorts,
		pasteSteps,
		removeStep,
		storyRows,
		visibleRows,
		wayAfter,
		wayGroups,
		wayInto,
		waysLeftOpen,
		type Choice,
		type Row,
		type Way
	} from '../story.ts';
	import AddStep from './AddStep.svelte';
	import { stepClipboard } from './clipboard.svelte.ts';
	import StepEditor from './StepEditor.svelte';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		editor: FlowEditor;
		catalogue: Catalogue | null;
		findings: readonly Finding[];
		names: Names;
		extensions: readonly Option[];
		schedules: readonly Option[];
		promptOptions: Option[];
		queues?: Option[];
		/** The other flows a sub-flow step may run */
		flows?: Option[];
		departmentId: string;
		/** The flow's id: steps cut from it paste back with their ways */
		flowId?: string;
		/** The office hours a new office hours step checks; '' leaves it to choose */
		defaultSchedule?: string;
		readonly?: boolean;
		/** Where the person lacks the permission for some steps */
		restricted?: Restricted;
		/** The node ids a tried call passed, in order */
		path?: readonly string[];
		/** The step a step-by-step try stands at */
		current?: string;
		/** Real calls of the last days, shown at each step and way (#954) */
		figures?: Figures | null;
	}

	let {
		editor,
		catalogue,
		findings,
		names,
		extensions,
		schedules,
		promptOptions,
		queues = [],
		flows = [],
		departmentId,
		flowId = '',
		defaultSchedule = '',
		readonly = false,
		restricted = {},
		path = [],
		current = '',
		figures = null
	}: Props = $props();

	/** Calls from one step straight to another, by "from>to" */
	const wayCalls = $derived(new Map((figures?.ways ?? []).map((w) => [`${w.from}>${w.to}`, w.calls])));
	/** The calls that took a branch: to the steps its ways lead to */
	function branchCalls(node: FlowNode, ports: readonly string[]): number {
		const to = new Set(ports.map((p) => targetOf(editor.doc, node.id, p)).filter(Boolean));
		let n = 0;
		for (const x of to) n += wayCalls.get(`${node.id}>${x}`) ?? 0;
		return n;
	}
	const callsText = (n: number) =>
		tn('callflows.story.figure_one', 'callflows.story.figure_other', n, { count: formatNumber(n) });

	const folded = new SvelteSet<string>();
	let focusKey = $state('');
	let addAt = $state.raw<Way | null>(null);
	let query = $state('');
	let matchAt = $state(0);
	let list = $state<HTMLOListElement | null>(null);
	let searchInput = $state<HTMLInputElement | null>(null);

	const rows = $derived(storyRows(editor.doc, catalogue));
	const shown = $derived(visibleRows(rows, folded));
	const byNode = $derived(
		Object.groupBy(
			findings.filter((f) => f.node_id),
			(f) => f.node_id
		)
	);
	const onPath = $derived(new Set(path));
	const nodeById = $derived(new Map(editor.doc.nodes.map((n) => [n.id, n])));

	const say = (n: FlowNode) => sentence(n, names, t);
	const stepName = (id: string) => {
		const n = nodeById.get(id);
		return n ? n.label || say(n) : id;
	};

	/** The words of a row, for search */
	function rowText(r: Row): string {
		switch (r.kind) {
			case 'step':
				return `${r.node.label} ${say(r.node)} ${saysLine(r.node, names, t)} ${r.node.id}`;
			case 'branch':
				return wayText(r.node, r.ports, t, names);
			case 'jump':
				return stepName(r.to);
			default:
				return '';
		}
	}

	const matches = $derived.by(() => {
		const q = query.trim().toLocaleLowerCase();
		if (!q) return [] as string[];
		return rows.filter((r) => rowText(r).toLocaleLowerCase().includes(q)).map((r) => r.key);
	});
	const matchSet = $derived(new Set(matches));

	async function focusRow(key: string) {
		const above = branchesAbove(rows, key);
		for (const k of above) folded.delete(k);
		focusKey = key;
		await tick();
		const el = list?.querySelector<HTMLElement>(`[data-row="${CSS.escape(key)}"]`);
		el?.focus();
		el?.scrollIntoView({ block: 'nearest' });
	}

	function stepRowOf(id: string): string {
		return `step:${id}`;
	}

	function toggleFold(key: string) {
		if (folded.has(key)) folded.delete(key);
		else folded.add(key);
	}

	function openStep(id: string) {
		editor.selected = editor.selected === id ? null : id;
		editor.breakMerge();
	}

	function closeStep(id: string) {
		editor.selected = null;
		void focusRow(stepRowOf(id));
	}

	/** The new step's settings: the component's defaults, a variable to keep things in, the only office hours */
	function newConfig(type: string): FlowNode['config'] | undefined {
		const comp = componentOf(catalogue, type);
		if (!comp) return undefined;
		const cfg = defaultsOf(comp);
		// The department's own hours, never another's (#1014)
		if (type === 'office_hours' && defaultSchedule) cfg.schedule_id = defaultSchedule;
		return cfg;
	}

	function pick(c: Choice) {
		const at = addAt;
		addAt = null;
		if (!at) return;
		if (c.kind === 'jump') {
			editor.apply(jumpTo(editor.doc, at, c.to));
			announce(t('callflows.story.went_on_at', { step: stepName(c.to) }));
			void focusRow(`jump:${at.from}:${at.port}`);
			return;
		}
		if (c.kind === 'paste') {
			paste(at, stepClipboard.fragment);
			return;
		}
		const comp = componentOf(catalogue, c.type);
		if (!comp) return;
		const cfg = newConfig(c.type);
		const variable = NEW_VARIABLE[c.type];
		let doc = editor.doc;
		if (cfg && variable) {
			const name = doc.variables.some((x) => x.name === variable.name)
				? variable.name
				: freeVariable(doc, variable.name);
			cfg.variable = name;
			doc = ensureVariable(doc, name, variable.type);
		}
		const added = insertStep(doc, catalogue, at, comp, cfg);
		editor.apply(added.doc);
		editor.selected = added.id;
		const node = added.doc.nodes.find((n) => n.id === added.id);
		if (node) announce(t('callflows.added_node', { name: say(node) }));
		void focusRow(stepRowOf(added.id));
	}

	function paste(at: Way | null, frag: ReturnType<typeof stepClipboard.take>) {
		if (!at || !frag || readonly) return;
		const refused = frag.nodes.find((node) => restrictedIn(restricted, node));
		if (refused) {
			toast.error(refusal(restricted, refused));
			return;
		}
		const res = pasteSteps(editor.doc, catalogue, at, frag, flowId);
		editor.apply(res.doc);
		announce(
			tn('callflows.story.pasted_one', 'callflows.story.pasted_other', frag.nodes.length, {
				count: formatNumber(frag.nodes.length)
			})
		);
		void focusRow(stepRowOf(res.id));
	}

	async function copy(id: string): Promise<boolean> {
		const frag = copySteps(editor.doc, catalogue, id, wayInto(rows, id), flowId);
		if (!frag) return false;
		await stepClipboard.put(frag);
		const msg = tn('callflows.story.copied_one', 'callflows.story.copied_other', frag.nodes.length, {
			count: formatNumber(frag.nodes.length)
		});
		toast.success(msg);
		return true;
	}

	async function cut(id: string) {
		// Ways into the steps that would lead nowhere: ask, as Remove does (#1058)
		const open = waysLeftOpen(editor.doc, catalogue, id, true, wayInto(rows, id));
		if (open.length) {
			const ways = open.map((w) => {
				const from = nodeById.get(w.from);
				return from ? `${stepName(w.from)}: ${wayText(from, [w.port], t, names)}` : w.port;
			});
			const ok = await confirm({
				title: t('callflows.story.cut_title', { step: stepName(id) }),
				message: t('callflows.story.cut_open_ways', { ways: formatWords(ways) }),
				confirmLabel: t('callflows.story.cut')
			});
			if (!ok) return;
		}
		if (!(await copy(id))) return;
		editor.apply(removeStep(editor.doc, catalogue, id, true));
		editor.selected = null;
	}

	async function remove(id: string) {
		const node = nodeById.get(id);
		if (!node || node.type === 'start' || readonly) return;
		const single = wayGroups(editor.doc, node, catalogue).length <= 1;
		const after = single ? 1 : onlyFrom(editor.doc, id).size;
		// Other ways that lead here would lead nowhere: say which first
		const open = waysLeftOpen(editor.doc, catalogue, id, !single, wayInto(rows, id));
		if (open.length) {
			const ways = open.map((w) => {
				const from = nodeById.get(w.from);
				return from ? `${stepName(w.from)}: ${wayText(from, [w.port], t, names)}` : w.port;
			});
			const ok = await confirm({
				title: t('callflows.story.remove_title', { step: stepName(id) }),
				message: t('callflows.story.remove_open_ways', { ways: formatWords(ways) }),
				confirmLabel: t('callflows.story.remove'),
				danger: true
			});
			if (!ok) return;
		} else if (after > 1) {
			const ok = await confirm({
				title: t('callflows.story.remove_title', { step: stepName(id) }),
				message: tn('callflows.story.remove_message_one', 'callflows.story.remove_message_other', after - 1, {
					count: formatNumber(after - 1)
				}),
				confirmLabel: t('callflows.story.remove'),
				danger: true
			});
			if (!ok) return;
		}
		const at = shown.findIndex((r) => r.key === stepRowOf(id));
		editor.apply(removeStep(editor.doc, catalogue, id, !single));
		editor.selected = null;
		announce(t('callflows.deleted_node', { name: stepName(id) }));
		await tick();
		const next = shown[Math.min(at, shown.length - 1)] ?? shown[0];
		if (next) void focusRow(next.key);
	}

	/** Where Insert and Paste put steps from a row: after a step with one way on, or at an open way */
	function placeOf(r: Row): Way | null {
		if (r.kind === 'step') return wayAfter(editor.doc, catalogue, r.node);
		if (r.kind === 'open' || r.kind === 'jump') return r.via;
		return null;
	}

	function onkey(e: KeyboardEvent, r: Row) {
		const mod = e.ctrlKey || e.metaKey;
		const at = shown.findIndex((x) => x.key === r.key);
		const move = (d: number) => {
			const next = shown[at + d];
			if (next) void focusRow(next.key);
		};
		if (mod && e.key.toLowerCase() === 'z' && !e.shiftKey) {
			e.preventDefault();
			editor.undo();
			return;
		}
		if (mod && (e.key.toLowerCase() === 'y' || (e.key.toLowerCase() === 'z' && e.shiftKey))) {
			e.preventDefault();
			editor.redo();
			return;
		}
		if (mod && e.key.toLowerCase() === 'f') {
			e.preventDefault();
			searchInput?.focus();
			return;
		}
		if (mod && e.key.toLowerCase() === 'c' && r.kind === 'step') {
			e.preventDefault();
			void copy(r.node.id);
			return;
		}
		if (mod && e.key.toLowerCase() === 'x' && r.kind === 'step' && !readonly) {
			e.preventDefault();
			void cut(r.node.id);
			return;
		}
		switch (e.key) {
			case 'ArrowDown':
				e.preventDefault();
				move(1);
				return;
			case 'ArrowUp':
				e.preventDefault();
				move(-1);
				return;
			case 'Home':
				e.preventDefault();
				if (shown[0]) void focusRow(shown[0].key);
				return;
			case 'End':
				e.preventDefault();
				{
					const last = shown.at(-1);
					if (last) void focusRow(last.key);
				}
				return;
			case 'ArrowLeft': {
				e.preventDefault();
				if (r.kind === 'branch' && !folded.has(r.key)) toggleFold(r.key);
				else {
					const above = branchesAbove(rows, r.key).at(-1);
					if (above) void focusRow(above);
				}
				return;
			}
			case 'ArrowRight':
				if (r.kind === 'branch' && folded.has(r.key)) {
					e.preventDefault();
					toggleFold(r.key);
				}
				return;
			case 'Insert': {
				const place = placeOf(r);
				if (place && !readonly) {
					e.preventDefault();
					addAt = place;
				}
				return;
			}
			case 'Delete':
			case 'Backspace':
				if (r.kind === 'step' && !readonly) {
					e.preventDefault();
					void remove(r.node.id);
				}
				return;
		}
	}

	function onpaste(e: ClipboardEvent, r: Row) {
		if (readonly) return;
		const place = placeOf(r);
		if (!place) return;
		const frag = stepClipboard.take(e.clipboardData?.getData('text/plain'));
		if (!frag) return;
		e.preventDefault();
		paste(place, frag);
	}

	function activate(r: Row) {
		focusKey = r.key;
		if (r.kind === 'step') openStep(r.node.id);
		else if (r.kind === 'branch') toggleFold(r.key);
		else if (r.kind === 'jump') void focusRow(stepRowOf(r.to));
		else if (r.kind === 'open' && !readonly) addAt = r.via;
	}

	function searchKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && matches.length) {
			e.preventDefault();
			matchAt = (matchAt + (e.shiftKey ? matches.length - 1 : 1)) % matches.length;
			const key = matches[matchAt];
			if (key) void focusRow(key);
		}
	}

	$effect(() => {
		// A search that changes starts at its first match
		void query;
		matchAt = -1;
	});

	const targets = $derived(
		rows
			.filter((r): r is Extract<Row, { kind: 'step' }> => r.kind === 'step' && r.node.type !== 'start')
			.map((r) => ({ value: r.node.id, label: stepName(r.node.id) }))
	);

	// The row that holds the keyboard's place: the focused one, else the first
	const tabKey = $derived(shown.some((r) => r.key === focusKey) ? focusKey : (shown[0]?.key ?? ''));
	const indent = (depth: number) => `--depth: ${depth}`;
</script>

<div class="story">
	<div class="story-search">
		<SearchField
			bind:element={searchInput}
			label={t('callflows.story.search')}
			value={query}
			oninput={(e) => (query = e.currentTarget.value)}
			onkeydown={searchKey}
		/>
		{#if query.trim()}
			<span class="story-matches" aria-live="polite"
				>{matches.length
					? t('callflows.story.search_count', {
							n: formatNumber(Math.max(1, matchAt + 1)),
							count: formatNumber(matches.length)
						})
					: t('callflows.story.search_none')}</span
			>
		{/if}
	</div>

	<ol class="story-rows" bind:this={list} aria-label={t('callflows.story.label')}>
		{#each shown as r (r.key)}
			{@const problems = r.kind === 'step' ? (byNode[r.node.id] ?? []) : []}
			{@const worst = problems.some((f) => f.severity === 'error')
				? 'error'
				: problems.length
					? 'warning'
					: ''}
			<li
				class={[
					'story-row',
					`is-${r.kind}`,
					r.kind === 'step' && onPath.has(r.node.id) && 'on-path',
					r.kind === 'step' && current === r.node.id && 'is-current',
					matchSet.has(r.key) && 'is-match'
				]}
				style={indent(r.depth)}
			>
				{#if r.kind === 'unreached'}
					<h3 class="story-unreached">{t('callflows.story.unreached')}</h3>
				{:else}
					<div class="story-line">
						<button
							type="button"
							class="story-main"
							data-row={r.key}
							tabindex={r.key === tabKey ? 0 : -1}
							aria-expanded={r.kind === 'step'
								? editor.selected === r.node.id
								: r.kind === 'branch'
									? !folded.has(r.key)
									: undefined}
							onclick={() => activate(r)}
							onkeydown={(e) => onkey(e, r)}
							onpaste={(e) => onpaste(e, r)}
							onfocus={() => (focusKey = r.key)}
						>
							{#if r.kind === 'branch'}
								<Icon name={folded.has(r.key) ? 'chevron_right' : 'expand_more'} />
								<span class="story-way">{wayText(r.node, r.ports, t, names)}</span>
								<!-- A screen reader hears whose way it is (#1016) -->
								<span class="sr-only">{t('callflows.story.branch_of', { step: stepName(r.node.id) })}</span>
								{#if figures}<span class="story-figure">{callsText(branchCalls(r.node, r.ports))}</span>{/if}
							{:else if r.kind === 'step'}
								{#if worst}
									<span class={['story-mark', worst]} aria-hidden="true">{worst === 'error' ? '!' : '?'}</span
									>
								{/if}
								<span class="story-text">
									<span class="story-sentence">{say(r.node)}</span>
									{#if r.node.label}<span class="story-label">{r.node.label}</span>{/if}
									{#if saysLine(r.node, names, t)}<span class="story-says">{saysLine(r.node, names, t)}</span
										>{/if}
								</span>
								{#if worst}<span class="sr-only"
										>{tn('callflows.story.problems_one', 'callflows.story.problems_other', problems.length, {
											count: formatNumber(problems.length)
										})}</span
									>{/if}
								{#if onPath.has(r.node.id)}<span class="sr-only">{t('callflows.story.on_path')}</span>{/if}
								{#if figures}<span class="story-figure">{callsText(figures.steps[r.node.id] ?? 0)}</span>{/if}
							{:else if r.kind === 'jump'}
								<Icon name="arrow_forward" />
								<span class="story-jump">{t('callflows.story.jump', { step: stepName(r.to) })}</span>
							{:else if r.kind === 'open'}
								<span class="story-mark warning" aria-hidden="true">?</span>
								<span class="story-open">{t('callflows.story.open')}</span>
							{/if}
						</button>
						{#if !readonly && r.kind === 'step' && wayAfter(editor.doc, catalogue, r.node)}
							<IconButton
								icon={ICONS.add}
								class="story-add"
								label={t('callflows.story.add_after_step', { step: stepName(r.node.id) })}
								tabindex={-1}
								onclick={() => (addAt = wayAfter(editor.doc, catalogue, r.node))}
							/>
						{:else if !readonly && r.kind === 'open'}
							<IconButton
								icon={ICONS.add}
								class="story-add"
								label={t('callflows.story.add_here')}
								tabindex={-1}
								onclick={() => (addAt = r.via)}
							/>
						{:else if figures && !readonly}
							<!-- Keeps the counts in one column -->
							<span class="story-add-gap" aria-hidden="true"></span>
						{/if}
					</div>
					{#if r.kind === 'step' && problems.length && editor.selected !== r.node.id}
						<ul class="story-problems">
							{#each problems as f, i (i)}
								<li class={f.severity}>
									{f.code === 'required' && f.field
										? t('callflows.story.required_field', { field: fieldLabel(f.field.split('.')[0] ?? '') })
										: f.message}
								</li>
							{/each}
						</ul>
					{/if}
					{#if r.kind === 'step' && editor.selected === r.node.id}
						<StepEditor
							node={r.node}
							reason={stepReason(restricted, editor.doc, r.node)}
							{editor}
							{catalogue}
							{findings}
							{extensions}
							{schedules}
							{promptOptions}
							{queues}
							{flows}
							{departmentId}
							{readonly}
							ways={portsOf(r.node, catalogue).map((port) => ({
								port,
								label: wayText(r.node, [port], t, names),
								to: targetOf(editor.doc, r.node.id, port),
								optional: optionalPorts(r.node, catalogue).has(port)
							}))}
							targets={targets.filter((x) => x.value !== r.node.id)}
							onaddat={(port) => (addAt = { from: r.node.id, port })}
							onsend={(port, to) => editor.apply(connect(editor.doc, r.node.id, port, to))}
							canAddAfter={!!wayAfter(editor.doc, catalogue, r.node)}
							onaddafter={() => (addAt = wayAfter(editor.doc, catalogue, r.node))}
							oncopy={() => void copy(r.node.id)}
							oncut={() => void cut(r.node.id)}
							onremove={() => void remove(r.node.id)}
							onclose={() => closeStep(r.node.id)}
						/>
					{/if}
				{/if}
			</li>
		{/each}
	</ol>
</div>

{#if addAt}
	<AddStep
		{catalogue}
		{restricted}
		{targets}
		canPaste={!!stepClipboard.fragment &&
			!stepClipboard.fragment.nodes.some((node) => restrictedIn(restricted, node))}
		onpick={pick}
		onclose={() => (addAt = null)}
	/>
{/if}

<style>
	.story {
		min-inline-size: 0;
	}
	.story-search {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-3);
		align-items: center;
		margin-block-end: var(--space-4);
		max-inline-size: 28rem;
	}
	.story-matches {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
	.story-rows {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.story-row {
		--step: 1.5rem;
		padding-inline-start: calc(var(--depth) * var(--step));
	}
	@media (max-width: 640px) {
		.story-row {
			--step: 0.875rem;
		}
	}
	.story-line {
		display: flex;
		align-items: flex-start;
		gap: var(--space-1);
	}
	.story-main {
		display: flex;
		align-items: flex-start;
		gap: var(--space-2);
		flex: 1 1 auto;
		min-inline-size: 0;
		min-block-size: 2.75rem;
		padding: var(--space-1) var(--space-2);
		border: 0;
		border-radius: var(--radius);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.story-main:hover {
		background: var(--np-hover);
	}
	.story-main:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.story-text {
		display: grid;
		gap: 2px;
		min-inline-size: 0;
		overflow-wrap: anywhere;
	}
	.is-step .story-sentence {
		font-weight: 500;
	}
	.story-label,
	.story-says {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
	.is-branch .story-main {
		align-items: center;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-weight: var(--strong);
	}
	.story-way {
		overflow-wrap: anywhere;
	}
	.story-figure {
		margin-inline-start: auto;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-weight: 400;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.story-jump,
	.story-open {
		color: var(--np-ink-2);
	}
	.story-mark {
		flex: none;
		display: inline-grid;
		place-items: center;
		inline-size: 1.125rem;
		block-size: 1.125rem;
		margin-block-start: 0.125rem;
		border-radius: var(--np-radius-round);
		color: var(--np-inverse);
		font-size: 0.75rem;
		font-weight: 700;
	}
	.story-mark.error {
		background: var(--np-red);
	}
	.story-mark.warning {
		background: var(--np-amber);
	}
	.on-path > .story-line .story-main::before {
		content: '';
		flex: none;
		inline-size: 0.5rem;
		block-size: 0.5rem;
		margin-block-start: 0.4rem;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
	}
	.is-current > .story-line .story-main {
		background: var(--np-tint);
	}
	.is-match > .story-line .story-main {
		text-decoration: underline;
		text-decoration-color: var(--np-amber);
		text-decoration-thickness: 2px;
	}
	/* Add step is pressed all the time: a full touch target, always there */
	.story-line :global(.story-add),
	.story-add-gap {
		flex: none;
		inline-size: 2.75rem;
		block-size: 2.75rem;
	}
	.story-problems {
		list-style: none;
		margin: 0 0 var(--space-2);
		padding-inline-start: calc(var(--space-2) + 1.125rem + var(--space-2));
		font-size: var(--text-sm);
	}
	.story-problems .error {
		color: var(--np-red-ink);
	}
	.story-problems .warning {
		color: var(--np-amber);
	}
	.story-unreached {
		margin: var(--space-5) 0 var(--space-1);
		font-size: var(--text-md);
	}
	.story-row :global(.step-editor) {
		padding-inline-start: calc(var(--space-2) + 1.125rem + var(--space-2));
	}
</style>
