<script module lang="ts">
	const EXTENSION_STATES = [
		{ value: 'idle', key: 'callflows.try_ext_free' },
		{ value: 'on_call', key: 'callflows.try_ext_busy' },
		{ value: 'offline', key: 'callflows.try_ext_offline' }
	] as const;
</script>

<!--
  Trying the flow beside the map: what the caller hears and does, line by
  line, and the question the call stands at. A keypad for keys; the office
  hours, a queue, a lookup or another system's answer are asked when the
  call gets there. Nothing reaches a phone, a provider or a mail server;
  requests go out only when asked to. The map marks the way and follows.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { formatDuration } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { Designer } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';
	import { portLabel, PORT_KEY, RESULT_KEY, textOf } from './labels.ts';
	import { portsOf } from './model.ts';
	import { fillVars, readable, sentence } from './sentence.ts';
	import type { TryCall } from './try.svelte.ts';
	import type { Answer, Seen } from './try.ts';

	interface Props {
		d: Designer;
		call: TryCall;
		published: boolean;
		/** Saves what is not saved and calls; the server tries the saved draft */
		onstart: () => void;
		onclose: () => void;
	}

	let { d, call, published, onstart, onclose }: Props = $props();

	const uid = $props.id();
	const PAD = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '*', '0', '#'] as const;
	let digits = $state('');
	let heard = $state('');
	let status = $state('200');
	let body = $state('{}');
	let log = $state<HTMLElement | null>(null);
	let asking = $state<HTMLElement | null>(null);

	interface Line {
		key: number;
		node: string;
		kind: 'hears' | 'presses' | 'does';
		icon: string;
		text: string;
	}

	/** The words of one event's prompts; a spoken text is known by its place among the step's own */
	function said(e: Seen): string[] {
		const own = [...((call.node(e)?.config.prompts ?? []) as Record<string, unknown>[])];
		return e.detail
			.split(/,\s*/)
			.filter(Boolean)
			.map((token) => {
				const at = own.findIndex((it) =>
					it.prompt ? it.prompt === token : !!it.text && token.startsWith('sound:')
				);
				const it = at < 0 ? undefined : own.splice(at, 1)[0];
				if (it?.text) return readable(String(it.text), t);
				if (token === 'tone.beep') return t('callflows.try_beep');
				return fillVars(d.names.prompt(token) ?? token, it?.vars as Record<string, string> | undefined);
			});
	}

	const SPEAKS = new Set(['play', 'menu', 'input', 'record', 'speech_input', 'disconnect']);
	const lines = $derived.by(() => {
		const out: Line[] = [];
		const add = (e: Seen, kind: Line['kind'], icon: string, text: string) =>
			out.push({ key: out.length, node: call.own(e) ? e.node_id : '', kind, icon, text });
		for (const e of call.events) {
			if (e.event === 'said')
				for (const text of said(e)) add(e, 'hears', 'volume_up', t('callflows.story.quote', { text }));
			else if (e.event === 'heard') {
				const last = out.at(-1);
				if (last?.kind === 'presses' && last.key === out.length - 1) last.text += e.detail;
				else add(e, 'presses', 'dialpad', e.detail);
			} else if (e.event === 'entered') {
				const n = call.node(e);
				if (n && n.type !== 'start' && !SPEAKS.has(n.type))
					add(e, 'does', stepIcon(n.type), sentence(n, d.names, t));
			}
		}
		return out;
	});

	// The map marks the way of the call and stands where it stands
	$effect(() => {
		const events = call.events;
		untrack(() => {
			// The map shows the flow tried; steps of one it runs are not on it
			d.trace = events.filter((e) => call.own(e));
			d.at = d.trace.findLast((e) => e.event === 'entered')?.node_id ?? '';
			digits = '';
			heard = '';
		});
		void tick().then(() => {
			log?.scrollTo({ top: log.scrollHeight });
			if (call.ask && !matchMedia('(pointer: coarse)').matches)
				asking?.querySelector<HTMLElement>('button, input, textarea')?.focus({ preventScroll: true });
		});
	});
	$effect(() => () => {
		d.trace = [];
		d.at = '';
	});

	const give = (a: Answer) => void call.answer(a);
	const id = (name: string) => String(call.ask?.node.config[name] ?? '');

	function press(k: string) {
		if (call.ask?.kind === 'menu') {
			give({ kind: 'keys', keys: k });
			return;
		}
		digits += k;
		const stop = String(call.ask?.node.config.stop_key ?? '');
		const most = Number(call.ask?.node.config.max_digits) || 10;
		if (k === stop || digits.length >= most) give({ kind: 'keys', keys: digits });
	}

	function onkeydown(e: KeyboardEvent) {
		if (!call.ask || !['menu', 'input'].includes(call.ask.kind) || e.ctrlKey || e.metaKey || e.altKey) return;
		// What is typed into a field under Setup stays there
		if (e.target instanceof Element && e.target.closest('input, select, textarea')) return;
		if ((PAD as readonly string[]).includes(e.key)) {
			e.preventDefault();
			press(e.key);
		} else if (e.key === 'Backspace' && digits) {
			e.preventDefault();
			digits = digits.slice(0, -1);
		}
	}

	/** The call asked another system, with an answer made up here */
	const requests = $derived(call.events.some((e) => e.type === 'http_request'));
	const good = (r: string) => r === 'transfer' || r === 'disconnect' || r === 'went_back';
	const facts = $derived(
		Object.entries(call.run?.variables ?? {}).map(([k, v]) => ({ label: k, value: String(v) || '–' }))
	);
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="try" aria-labelledby={`${uid}-title`} {onkeydown}>
	<header>
		<h2 id={`${uid}-title`}>{t('callflows.story.try')}</h2>
		{#if call.given.length || call.live}
			<Button size="sm" variant="ghost" icon="undo" onclick={() => void call.back()}
				>{t('callflows.try_back')}</Button
			>
		{/if}
		<Button size="sm" variant="ghost" icon={ICONS.retry} busy={call.busy} onclick={onstart}
			>{t('callflows.try_again')}</Button
		>
		<IconButton icon="close" label={t('common.close')} onclick={onclose} />
	</header>

	<div class="log" bind:this={log}>
		<Disclosure title={t('callflows.try_setup')} level={3}>
			<Field label={t('callflows.test_caller')}>
				{#snippet children(f)}<Input {...f} bind:value={call.caller.number} />{/snippet}
			</Field>
			<Field label={t('callflows.test_did')}>
				{#snippet children(f)}<Input {...f} bind:value={call.caller.did} />{/snippet}
			</Field>
			<Field label={t('callflows.story.try_when')} hint={t('callflows.story.try_when_hint')}>
				{#snippet children(f)}<Input {...f} type="datetime-local" bind:value={call.caller.when} />{/snippet}
			</Field>
			{#if published}
				<Field label={t('callflows.test_source')}>
					{#snippet children(f)}<Select
							{...f}
							options={[
								{ value: 'draft', label: t('callflows.test_draft') },
								{ value: 'published', label: t('callflows.test_published') }
							]}
							bind:value={call.caller.source}
						/>{/snippet}
				</Field>
			{/if}
			<Button size="sm" flush icon={ICONS.retry} onclick={onstart}>{t('callflows.try_again')}</Button>
		</Disclosure>

		{#if call.error}<p class="error" role="alert">{call.error}</p>{/if}
		<ol class="lines" aria-live="polite" aria-label={t('callflows.story.try_heard')}>
			{#each lines as l (l.key)}
				<li>
					<button type="button" class={['line', `is-${l.kind}`]} onclick={() => l.node && (d.at = l.node)}>
						<Icon name={l.icon} />
						<span>{l.kind === 'presses' ? t('callflows.story.try_presses', { keys: l.text }) : l.text}</span>
					</button>
				</li>
			{/each}
		</ol>
		{#if call.run}
			<p class="result">
				<Status
					tone={good(call.run.result) ? 'good' : call.run.result === 'left' ? 'neutral' : 'danger'}
					label={textOf(RESULT_KEY, call.run.result)}
				/>
				{formatDuration(call.run.duration_ms / 1000)}
			</p>
			{#if call.run.mails.length}
				<h3>{t('callflows.test_mails')}</h3>
				<ul>
					{#each call.run.mails as m, i (i)}<li>{m}</li>{/each}
				</ul>
			{/if}
			{#if call.run.messages.length}
				<h3>{t('callflows.test_messages')}</h3>
				<ul>
					{#each call.run.messages as m, i (i)}<li>
							{m.kind === 'sms'
								? t('callflows.test_message_sms', { to: m.to, text: m.text })
								: m.kind === 'chat'
									? t('callflows.test_message_chat', { text: m.text })
									: t('callflows.test_message_webhook', { event: m.text })}
						</li>{/each}
				</ul>
			{/if}
			{#if facts.length}
				<Disclosure title={t('callflows.test_variables')} level={3}><Facts items={facts} /></Disclosure>
			{/if}
			<Disclosure title={t('callflows.test_trace')} level={3}>
				<ol class="trace">
					{#each call.events as e, i (i)}
						{@const n = call.node(e)}
						{#if e.event !== 'entered'}
							<li>
								<button type="button" class="line" onclick={() => call.own(e) && (d.at = e.node_id)}>
									<span
										><b>{n ? n.label || sentence(n, d.names, t) : e.type}</b>
										{#if e.event === 'port' && n}{portLabel(n, e.port)}{/if}
										<span class="detail"
											>{e.event === 'heard'
												? t('callflows.story.try_presses', { keys: e.detail })
												: e.event === 'said'
													? said(e)
															.map((text) => t('callflows.story.quote', { text }))
															.join(' ')
													: e.detail}</span
										></span
									>
								</button>
							</li>
						{/if}
					{/each}
				</ol>
			</Disclosure>
			{#if !call.live && requests}
				<Button size="sm" flush icon={ICONS.send} busy={call.busy} onclick={() => void call.forReal()}
					>{t('callflows.test_live')}</Button
				>
			{/if}
		{/if}
	</div>

	{#if call.ask}
		{@const kind = call.ask.kind}
		<div class="ask" bind:this={asking} role="group" aria-label={sentence(call.ask.node, d.names, t)}>
			{#if kind === 'menu' || kind === 'input'}
				{#if kind === 'input'}<output class="digits" aria-live="polite">{digits}</output>{/if}
				<div class="pad">
					{#each PAD as k (k)}
						<button type="button" class="key" disabled={call.busy} onclick={() => press(k)}>{k}</button>
					{/each}
				</div>
				<div class="more">
					<Button disabled={call.busy} onclick={() => give({ kind: 'keys', keys: '' })}
						>{t('callflows.try_no_key')}</Button
					>
					{#if kind === 'input'}
						<Button disabled={!digits || call.busy} onclick={() => give({ kind: 'keys', keys: digits })}
							>{t('callflows.story.done')}</Button
						>
					{/if}
				</div>
			{:else if kind === 'record'}
				<div class="choices">
					<Button disabled={call.busy} onclick={() => give({ kind: 'record', how: 'speak' })}
						>{t('callflows.try_speak')}</Button
					>
					<Button disabled={call.busy} onclick={() => give({ kind: 'record', how: 'hang_up' })}
						>{t('callflows.try_speak_hang_up')}</Button
					>
					<Button disabled={call.busy} onclick={() => give({ kind: 'record', how: 'silent' })}
						>{t('callflows.try_silent')}</Button
					>
				</div>
			{:else if kind === 'speech'}
				<form
					onsubmit={(e) => {
						e.preventDefault();
						give({ kind: 'speech', heard });
					}}
				>
					<Field label={t('callflows.try_says')}>
						{#snippet children(f)}<Input {...f} bind:value={heard} />{/snippet}
					</Field>
					<Button type="submit" disabled={call.busy}>{t('callflows.story.done')}</Button>
				</form>
			{:else if kind === 'hours'}
				<p class="question">{d.names.schedule(id('schedule_id')) ?? t('callflows.type.office_hours')}</p>
				<div class="choices">
					{#each ['open', 'closed', 'break', 'holiday'] as const as state (state)}
						<Button disabled={call.busy} onclick={() => give({ kind: 'hours', id: id('schedule_id'), state })}
							>{textOf(PORT_KEY, state)}</Button
						>
					{/each}
					<Button
						disabled={call.busy}
						onclick={() => give({ kind: 'hours', id: id('schedule_id'), state: '' })}
						>{t('callflows.story.try_hours_own')}</Button
					>
				</div>
			{:else if kind === 'queue'}
				<p class="question">
					{d.names.destination('queue', id('queue_id')) ?? t('callflows.type.queue_status')}
				</p>
				<div class="choices">
					<Button
						disabled={call.busy}
						onclick={() => give({ kind: 'queue', id: id('queue_id'), look: 'free' })}
						>{t('callflows.story.try_queue_free')}</Button
					>
					<Button
						disabled={call.busy}
						onclick={() => give({ kind: 'queue', id: id('queue_id'), look: 'busy' })}
						>{t('callflows.story.try_queue_busy')}</Button
					>
					<Button
						disabled={call.busy}
						onclick={() => give({ kind: 'queue', id: id('queue_id'), look: 'nobody' })}
						>{t('callflows.story.try_queue_nobody')}</Button
					>
				</div>
			{:else if kind === 'lookup'}
				<div class="choices">
					{#each [true, false] as found (found)}
						<Button
							disabled={call.busy}
							onclick={() => call.ask && give({ kind: 'lookup', node: call.ask.node.id, found })}
							>{t(
								found ? 'callflows.story.try_lookup_found' : 'callflows.story.try_lookup_not_found'
							)}</Button
						>
					{/each}
				</div>
			{:else if kind === 'discord'}
				<p class="question">{t('callflows.story.try_discord')}</p>
				<div class="choices">
					{#each portsOf(call.ask.node, d.catalogue) as end (end)}
						<Button
							disabled={call.busy}
							onclick={() => call.ask && give({ kind: 'discord', node: call.ask.node.id, end })}
							>{portLabel(call.ask.node, end)}</Button
						>
					{/each}
				</div>
			{:else if kind === 'extension'}
				<div class="choices">
					{#each EXTENSION_STATES as s (s.value)}
						<Button
							disabled={call.busy}
							onclick={() => give({ kind: 'extension', id: id('extension_id'), state: s.value })}
							>{t(s.key)}</Button
						>
					{/each}
				</div>
			{:else}
				<Field label={t('callflows.test_answer_of', { name: sentence(call.ask.node, d.names, t) })}>
					{#snippet children(f)}<Textarea {...f} rows={3} bind:value={body} />{/snippet}
				</Field>
				<Field label={t('callflows.test_status')} width="short">
					{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={status} />{/snippet}
				</Field>
				<div class="choices">
					<Button
						disabled={call.busy}
						onclick={() =>
							call.ask &&
							give({
								kind: 'request',
								node: call.ask.node.id,
								status: Number(status) || 200,
								body,
								fail: false
							})}>{t('callflows.try_answers')}</Button
					>
					<Button
						disabled={call.busy}
						onclick={() =>
							call.ask && give({ kind: 'request', node: call.ask.node.id, status: 0, body: '', fail: true })}
						>{t('callflows.test_no_answer')}</Button
					>
				</div>
			{/if}
		</div>
	{/if}
</section>

<style>
	.try {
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
		gap: var(--space-1);
		padding: var(--space-3) var(--space-3) var(--space-2) var(--space-4);
	}
	h2 {
		flex: 1;
		margin: 0;
		font-size: var(--text-md);
	}
	h3 {
		margin: var(--space-3) 0 var(--space-1);
		font-size: var(--text-base);
	}
	.log {
		flex: 1;
		min-block-size: 0;
		padding: 0 var(--space-4) var(--space-4);
		overflow-y: auto;
	}
	.lines,
	.log ul,
	.trace {
		margin: var(--space-2) 0;
		padding: 0;
		list-style: none;
	}
	.line {
		display: flex;
		gap: var(--space-3);
		inline-size: 100%;
		padding: 7px 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.line:hover {
		color: var(--np-blue-ink);
	}
	.line :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
	}
	.line.is-presses {
		font-weight: 600;
	}
	.line.is-does {
		color: var(--np-ink-2);
	}
	.result {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
	}
	.trace {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.detail {
		overflow-wrap: anywhere;
	}
	.error {
		color: var(--danger);
	}
	.ask {
		flex: none;
		padding: var(--space-3) var(--space-4) var(--space-4);
		border-block-start: 1px solid var(--rule);
	}
	.question {
		margin: 0 0 var(--space-2);
		font-weight: 600;
	}
	.pad {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: var(--space-1);
		max-inline-size: 260px;
		margin: 0 auto;
	}
	.key {
		min-block-size: 48px;
		border: 0;
		border-radius: var(--radius);
		background: var(--np-fill);
		color: var(--np-ink);
		font: 500 20px/1 var(--np-font-text);
		cursor: pointer;
	}
	.key:hover {
		background: var(--np-pressed);
	}
	.digits {
		display: block;
		min-block-size: 32px;
		font-size: 22px;
		font-variant-numeric: tabular-nums;
		letter-spacing: 2px;
		text-align: center;
	}
	.more {
		display: flex;
		justify-content: center;
		gap: var(--space-2);
		margin-block-start: var(--space-2);
	}
	.choices {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-2);
	}
</style>
