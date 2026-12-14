<!--
  The debugger (callflow.edit): runs the draft or the published version
  against an Asterisk simulated on the server, with a scripted caller: the
  keys pressed each time the flow waits (one line each, an empty line
  presses nothing), the caller's number, the answers of the HTTP requests
  and the state of office hours. The result says how the flow ended, the
  path the call took (also drawn on the canvas), every step of the trace
  and the variables at the end. Nothing reaches a phone, a provider or a
  mail server; HTTP requests go out only when asked to.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { testFlow, type FlowDocument, type Run, type Script } from '#lib/api/callflows.ts';
	import { formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import { EVENT_KEY, RESULT_KEY, textOf, typeName } from './labels.ts';
	import { sentence, type Names } from './sentence.ts';

	interface Props {
		flowId: string;
		doc: FlowDocument;
		published: boolean;
		/** The draft has unsaved changes: the run uses the saved draft */
		dirty: boolean;
		/** Names for the steps' sentences and the prompts' texts */
		names?: Names;
		onclose: () => void;
		onrun: (run: Run) => void;
		/** The step a step-by-step look at the run stands at; '' when it shows the whole path */
		onstep?: (nodeId: string) => void;
	}

	let { flowId, doc, published, dirty, names, onclose, onrun, onstep }: Props = $props();
	let when = $state('');
	let at = $state(-1);

	let source = $state<'draft' | 'published'>('draft');
	let caller = $state('+493023125017');
	let did = $state('');
	let keys = $state('');
	let live = $state(false);
	let answers = $state(
		untrack(() => doc.nodes)
			.filter((n) => n.type === 'http_request')
			.map((n) => ({ id: n.id, status: '200', body: '{}', fail: false }))
	);
	let hours = $state<Record<string, string>>({});
	let busy = $state(false);
	let error = $state('');
	let run = $state.raw<Run | null>(null);

	const httpNodes = $derived(doc.nodes.filter((n) => n.type === 'http_request'));
	const hoursNodes = $derived(doc.nodes.filter((n) => n.type === 'office_hours'));
	const records = $derived(doc.nodes.some((n) => n.type === 'record'));
	// The made-up caller says something when the flow records, unless set silent
	let silent = $state(false);
	const queueNodes = $derived(doc.nodes.filter((n) => n.type === 'queue_status'));
	const lookupNodes = $derived(doc.nodes.filter((n) => n.type === 'lookup'));
	/** Whether each lookup finds the caller in the try, by node */
	let lookupFinds = $state<Record<string, 'found' | 'not_found'>>({});
	/** How each checked queue looks in the try, by node: an agent free, all busy, nobody logged in */
	let queueStates = $state<Record<string, 'free' | 'busy' | 'nobody'>>({});
	const QUEUE_LOOK = {
		free: { free: 1, logged_in: 1 },
		busy: { free: 0, logged_in: 1 },
		nobody: { free: 0, logged_in: 0 }
	} as const;
	const name = (id: string) => {
		const n = doc.nodes.find((x) => x.id === id);
		if (!n) return id;
		return n.label || (names ? sentence(n, names, t) : typeName(n.type));
	};

	/** Office hours by their own name, else the step's */
	const hoursName = (n: (typeof doc.nodes)[number]) =>
		names?.schedule(String((n.config as { schedule_id?: string }).schedule_id ?? '')) ?? name(n.id);

	const stateOptions = $derived([
		{ value: '', label: t('callflows.story.try_hours_own') },
		{ value: 'open', label: t('callflows.port.open') },
		{ value: 'closed', label: t('callflows.port.closed') },
		{ value: 'break', label: t('callflows.port.break') },
		{ value: 'holiday', label: t('callflows.port.holiday') }
	]);

	async function start() {
		busy = true;
		error = '';
		const script: Script = {
			caller_number: caller.trim() || undefined,
			did: did.trim() || undefined,
			inputs: keys.split('\n').map((s) => s.trim()),
			live_requests: live,
			start_at: when ? new Date(when).toISOString() : undefined,
			silent_caller: silent,
			responses: live
				? []
				: httpNodes.map((n) => {
						const a = answers.find((x) => x.id === n.id) ?? { status: '200', body: '{}', fail: false };
						return { node_id: n.id, status: Number(a.status) || 200, body: a.body, fail: a.fail };
					}),
			lookups: lookupNodes.map((n) => ({ node_id: n.id, found: (lookupFinds[n.id] ?? 'found') === 'found' })),
			queues: Object.fromEntries(
				queueNodes.map((n) => [
					String((n.config as { queue_id?: string }).queue_id ?? ''),
					QUEUE_LOOK[queueStates[n.id] ?? 'free']
				])
			),
			// A schedule left at its own state is not sent: the server asks it at the call's time
			hours: Object.fromEntries(
				hoursNodes
					.filter((n) => hours[n.id])
					.map((n) => {
						const cfg = n.config as { schedule_id?: string };
						return [cfg.schedule_id ?? '', hours[n.id] as 'open' | 'closed' | 'break' | 'holiday'];
					})
			)
		};
		if (keys.trim() === '') script.inputs = [];
		try {
			run = await testFlow(flowId, source, script);
			at = -1;
			onstep?.('');
			onrun(run);
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('callflows.test_failed');
		} finally {
			busy = false;
		}
	}

	const resultTone = (r: string) =>
		r === 'transfer' || r === 'disconnect' ? 'good' : r === 'left' || r === 'running' ? 'neutral' : 'danger';
	interface TraceRow {
		i: number;
		node: string;
		event: string;
		detail: string;
	}
	const traceRows = $derived<TraceRow[]>(
		(run?.events ?? []).map((ev, i) => ({
			i,
			node: name(ev.node_id),
			event: textOf(EVENT_KEY, ev.event),
			detail: [ev.port ? t('callflows.trace_port', { port: ev.port }) : '', ev.detail]
				.filter(Boolean)
				.join(' ')
		}))
	);
	const traceColumns = $derived<Column<TraceRow>[]>([
		{ id: 'node', label: t('callflows.trace_node'), cell: nodeCell },
		{ id: 'event', label: t('callflows.trace_event'), cell: eventCell },
		{ id: 'detail', label: t('callflows.trace_detail'), cell: detailCell, minWidth: '12rem' }
	]);
	/** What the caller hears and does, in order: prompts said, keys pressed (run together per step) */
	interface Line {
		i: number;
		node: string;
		kind: 'hears' | 'presses';
		text: string;
	}
	const heard = $derived.by(() => {
		const out: Line[] = [];
		(run?.events ?? []).forEach((ev) => {
			if (ev.event === 'said') {
				// One event can say several prompts, named by key and joined with commas
				for (const key of ev.detail.split(/,\s*/).filter(Boolean))
					out.push({ i: out.length, node: ev.node_id, kind: 'hears', text: names?.prompt(key) ?? key });
			} else if (ev.event === 'heard') {
				const last = out.at(-1);
				if (last && last.kind === 'presses' && last.node === ev.node_id) last.text += ev.detail;
				else out.push({ i: out.length, node: ev.node_id, kind: 'presses', text: ev.detail });
			}
		});
		return out;
	});
	function stepTo(i: number) {
		const path = run?.path ?? [];
		at = Math.max(0, Math.min(path.length - 1, i));
		onstep?.(path[at] ?? '');
	}
	const varFacts = $derived(
		run ? Object.entries(run.variables).map(([k, v]) => ({ label: k, value: String(v) })) : []
	);
</script>

{#snippet nodeCell(r: TraceRow)}{r.node}{/snippet}
{#snippet eventCell(r: TraceRow)}{r.event}{/snippet}
{#snippet detailCell(r: TraceRow)}<span class="trace-detail">{r.detail}</span>{/snippet}

<Sheet class="test-sheet" title={t('callflows.test_title')} wide {onclose}>
	<p class="test-about">{t('callflows.test_about')}</p>
	{#if published}
		<ChoiceList
			label={t('callflows.test_source')}
			choices={[
				{
					value: 'draft',
					title: t('callflows.test_draft'),
					description: dirty ? t('callflows.test_draft_unsaved') : undefined
				},
				{ value: 'published', title: t('callflows.test_published') }
			]}
			bind:value={source}
			name="test-source"
		/>
	{:else if dirty}
		<p class="test-note">{t('callflows.test_draft_unsaved')}</p>
	{/if}
	<Field label={t('callflows.test_keys')} hint={t('callflows.test_keys_hint')}>
		{#snippet children(f)}<Textarea {...f} class="test-keys" rows={3} bind:value={keys} />{/snippet}
	</Field>
	<Field label={t('callflows.story.try_when')} hint={t('callflows.story.try_when_hint')} width="medium">
		{#snippet children(f)}<Input {...f} type="datetime-local" bind:value={when} />{/snippet}
	</Field>
	<Field label={t('callflows.test_caller')} hint={t('callflows.test_caller_hint')} width="medium">
		{#snippet children(f)}<Input {...f} class="test-caller" bind:value={caller} />{/snippet}
	</Field>
	<Field label={t('callflows.test_did')} hint={t('callflows.test_did_hint')} width="medium">
		{#snippet children(f)}<Input {...f} bind:value={did} />{/snippet}
	</Field>
	{#each hoursNodes as n (n.id)}
		<Field label={t('callflows.test_hours_of', { name: hoursName(n) })} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={stateOptions}
					value={hours[n.id] ?? ''}
					onchange={(e) => (hours[n.id] = e.currentTarget.value)}
				/>{/snippet}
		</Field>
	{/each}
	{#if records}
		<Checkbox
			label={t('callflows.test_silent')}
			hint={t('callflows.test_silent_hint')}
			bind:checked={silent}
		/>
	{/if}
	{#each lookupNodes as n (n.id)}
		<Field label={name(n.id)} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={[
						{ value: 'found', label: t('callflows.story.try_lookup_found') },
						{ value: 'not_found', label: t('callflows.story.try_lookup_not_found') }
					]}
					value={lookupFinds[n.id] ?? 'found'}
					onchange={(e) => (lookupFinds[n.id] = e.currentTarget.value as 'found' | 'not_found')}
				/>{/snippet}
		</Field>
	{/each}
	{#each queueNodes as n (n.id)}
		<Field
			label={t('callflows.story.try_queue_of', {
				name:
					names?.destination('queue', String((n.config as { queue_id?: string }).queue_id ?? '')) ??
					name(n.id)
			})}
			width="medium"
		>
			{#snippet children(f)}<Select
					{...f}
					options={[
						{ value: 'free', label: t('callflows.story.try_queue_free') },
						{ value: 'busy', label: t('callflows.story.try_queue_busy') },
						{ value: 'nobody', label: t('callflows.story.try_queue_nobody') }
					]}
					value={queueStates[n.id] ?? 'free'}
					onchange={(e) => (queueStates[n.id] = e.currentTarget.value as 'free' | 'busy' | 'nobody')}
				/>{/snippet}
		</Field>
	{/each}
	{#if httpNodes.length}
		<Checkbox label={t('callflows.test_live')} hint={t('callflows.test_live_hint')} bind:checked={live} />
		{#if !live}
			{#each answers as a (a.id)}
				<fieldset class="answer">
					<legend>{t('callflows.test_answer_of', { name: name(a.id) })}</legend>
					<Checkbox label={t('callflows.test_no_answer')} bind:checked={a.fail} />
					{#if !a.fail}
						<Field label={t('callflows.test_status')} width="short">
							{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={a.status} />{/snippet}
						</Field>
						<Field label={t('callflows.test_body')}>
							{#snippet children(f)}<Textarea {...f} rows={3} bind:value={a.body} />{/snippet}
						</Field>
					{/if}
				</fieldset>
			{/each}
		{/if}
	{/if}
	<div class="test-run">
		<Button variant="primary" class="test-start" {busy} onclick={() => void start()}
			>{t('callflows.test_run')}</Button
		>
		<FormStatus message={error} tone="error" />
	</div>

	{#if run}
		<section class="test-result" aria-labelledby="test-result-title" aria-live="polite">
			<h3 id="test-result-title">{t('callflows.test_result')}</h3>
			<p>
				<Status tone={resultTone(run.result)} label={textOf(RESULT_KEY, run.result)} />
				{t('callflows.test_summary', {
					steps: formatNumber(run.path.length),
					inputs: formatNumber(run.inputs_used),
					duration: formatDuration(run.duration_ms / 1000)
				})}
			</p>
			{#if heard.length}
				<h4>{t('callflows.story.try_heard')}</h4>
				<ol class="test-heard">
					{#each heard as l (l.i)}<li>
							{l.kind === 'hears'
								? t('callflows.story.try_hears', { text: t('callflows.story.quote', { text: l.text }) })
								: t('callflows.story.try_presses', { keys: l.text })}
						</li>{/each}
				</ol>
			{/if}
			<h4>{t('callflows.test_path')}</h4>
			<ol class="test-path">
				{#each run.path as id, i (i)}<li class={{ 'is-at': i === at }}>{name(id)}</li>{/each}
			</ol>
			{#if onstep && run.path.length > 1}
				<p class="test-steps">
					<Button size="sm" disabled={at <= 0} onclick={() => stepTo(at - 1)}
						>{t('callflows.story.try_previous')}</Button
					>
					<Button size="sm" disabled={at >= run.path.length - 1} onclick={() => stepTo(at + 1)}
						>{t('callflows.story.try_next')}</Button
					>
					{#if at >= 0}<span aria-live="polite"
							>{t('callflows.story.try_step_of', {
								n: formatNumber(at + 1),
								count: formatNumber(run.path.length)
							})}</span
						>{/if}
				</p>
			{/if}
			{#if run.mails.length}
				<h4>{t('callflows.test_mails')}</h4>
				<ul>
					{#each run.mails as m, i (i)}<li>{m}</li>{/each}
				</ul>
			{/if}
			{#if run.messages.length}
				<h4>{t('callflows.test_messages')}</h4>
				<ul>
					{#each run.messages as m, i (i)}<li>
							{m.kind === 'sms'
								? t('callflows.test_message_sms', { to: m.to, text: m.text })
								: m.kind === 'chat'
									? t('callflows.test_message_chat', { text: m.text })
									: t('callflows.test_message_webhook', { event: m.text })}
						</li>{/each}
				</ul>
			{/if}
			{#if varFacts.length}
				<h4>{t('callflows.test_variables')}</h4>
				<Facts items={varFacts} />
			{/if}
			<Disclosure title={t('callflows.test_trace')} level={4}>
				<Table
					rows={traceRows}
					columns={traceColumns}
					key={(r) => String(r.i)}
					label={t('callflows.test_trace')}
				/>
			</Disclosure>
		</section>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.test-about,
	.test-note {
		color: var(--text-muted);
		margin: 0 0 var(--space-4);
		max-inline-size: var(--measure);
	}
	.answer {
		border: 0;
		padding: 0;
		margin: 0 0 var(--space-4);
	}
	.answer legend {
		padding: 0;
		font-weight: var(--strong);
	}
	.test-heard {
		margin: 0;
		padding-inline-start: var(--space-5);
	}
	.test-path .is-at {
		font-weight: 600;
	}
	.test-steps {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.test-run {
		display: flex;
		gap: var(--space-3);
		align-items: center;
		margin: var(--space-4) 0;
	}
	.test-result h3 {
		margin: var(--space-5) 0 var(--space-2);
	}
	.test-result h4 {
		margin: var(--space-4) 0 var(--space-2);
		font-size: var(--text-md);
	}
	.test-path {
		margin: 0;
		padding-inline-start: var(--space-5);
	}
	.trace-detail {
		overflow-wrap: anywhere;
	}
</style>
