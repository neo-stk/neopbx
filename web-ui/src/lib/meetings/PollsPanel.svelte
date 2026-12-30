<!--
  Polls: who runs the meeting starts one, everybody votes once, and the
  result shows to everybody when it is closed. Nobody sees who chose what;
  with few people the poll and its result say that the result can tell.
-->
<script lang="ts">
	import type { Poll } from '#lib/api/meetings.ts';
	import { formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import type { MeetingSession } from './session.svelte.ts';

	let { session }: { session: MeetingSession } = $props();

	const MOST = 10;
	let making = $state(false);
	let question = $state('');
	let options = $state<string[]>(['', '']);
	let several = $state(false);
	let failed = $state('');
	/** What the person ticked, by poll, until they vote */
	let picked = $state<Record<string, number[]>>({});

	const kept = $derived(options.map((o) => o.trim()).filter(Boolean));

	async function start(e: SubmitEvent) {
		e.preventDefault();
		failed = '';
		if (await session.startPoll({ question: question.trim(), options: kept, several })) {
			making = several = false;
			question = '';
			options = ['', ''];
		} else failed = session.error ?? t('meet.action_failed');
	}

	function pick(poll: Poll, i: number, on: boolean) {
		const had = picked[poll.id] ?? [];
		picked[poll.id] = !poll.several ? [i] : on ? [...had, i] : had.filter((x) => x !== i);
	}

	async function vote(e: SubmitEvent, poll: Poll) {
		e.preventDefault();
		if (await session.vote(poll.id, picked[poll.id] ?? [])) picked[poll.id] = [];
		else toast.error(session.error ?? t('meet.action_failed'));
	}

	async function act(poll: Poll, action: 'close' | 'delete') {
		if (action === 'delete') {
			const ok = await confirm({
				title: t('meet.poll_delete_title'),
				message: poll.question,
				confirmLabel: t('meet.poll_delete'),
				confirmIcon: ICONS.delete,
				danger: true
			});
			if (!ok) return;
		}
		if (!(await session.actOnPoll(poll.id, action))) toast.error(session.error ?? t('meet.action_failed'));
	}
</script>

<div class="polls">
	{#if session.organises && !making}
		<Button class="poll-new" size="sm" icon={ICONS.add} onclick={() => (making = true)}
			>{t('meet.poll_new')}</Button
		>
	{/if}
	{#if making}
		<form class="new" onsubmit={start}>
			<Field label={t('meet.poll_question')} required>
				{#snippet children(f)}<Input
						{...f}
						class="poll-question"
						maxlength={500}
						bind:value={question}
					/>{/snippet}
			</Field>
			{#each options as _, i (i)}
				<Field label={t('meet.poll_option', { n: formatNumber(i + 1) })}>
					{#snippet children(f)}<Input
							{...f}
							class="poll-option"
							maxlength={200}
							bind:value={options[i]}
						/>{/snippet}
				</Field>
			{/each}
			{#if options.length < MOST}
				<Button class="poll-more" size="sm" icon={ICONS.add} onclick={() => (options = [...options, ''])}
					>{t('meet.poll_more')}</Button
				>
			{/if}
			<Checkbox class="poll-several" label={t('meet.poll_several')} bind:checked={several} />
			<div class="row">
				<Button
					class="poll-start"
					variant="primary"
					type="submit"
					busy={session.busy}
					disabled={!question.trim() || kept.length < 2}>{t('meet.poll_start')}</Button
				>
				<Button variant="ghost" onclick={() => (making = false)}>{t('common.cancel')}</Button>
			</div>
			<FormStatus message={failed} tone="error" />
		</form>
	{/if}
	<ul class="list">
		{#each session.polls as poll (poll.id)}
			<li class="poll" data-state={poll.state}>
				<form onsubmit={(e) => void vote(e, poll)}>
					<fieldset>
						<legend>{poll.question}</legend>
						{#if poll.state === 'open' && !poll.voted}
							{#each poll.options as o, i (i)}
								<label class="choice"
									><input
										type={poll.several ? 'checkbox' : 'radio'}
										name="poll-{poll.id}"
										checked={picked[poll.id]?.includes(i) ?? false}
										onchange={(e) => pick(poll, i, e.currentTarget.checked)}
									/><span>{o.text}</span></label
								>
							{/each}
							<p class="note">{t(poll.few ? 'meet.poll_few' : 'meet.poll_secret')}</p>
							<Button
								class="poll-vote"
								size="sm"
								variant="primary"
								type="submit"
								busy={session.busy}
								disabled={!picked[poll.id]?.length}>{t('meet.poll_vote')}</Button
							>
						{:else}
							{#each poll.options as o, i (i)}
								<div class="result">
									<span class="text">{o.text}</span>
									{#if o.votes !== null}
										<span class="count"
											>{formatNumber(o.votes)} ({formatPercent(poll.voters ? o.votes / poll.voters : 0, {
												fraction: true
											})})</span
										>
										<span class="bar" style:--share={poll.voters ? o.votes / poll.voters : 0}></span>
									{/if}
								</div>
							{/each}
							{#if poll.state === 'open'}
								<p class="note">{t('meet.poll_voted')}</p>
							{:else if poll.voters === 1}
								<p class="note">{t('meet.poll_single')}</p>
							{:else if poll.few}
								<p class="note">{t('meet.poll_few_voted')}</p>
							{/if}
						{/if}
					</fieldset>
				</form>
				{#if poll.state === 'open' || poll.voters !== 1}
					<p class="note">{t('meet.poll_voters', { count: formatNumber(poll.voters) })}</p>
				{/if}
				{#if session.organises}
					<div class="row">
						{#if poll.state === 'open'}
							<Button class="poll-close" size="sm" onclick={() => void act(poll, 'close')}
								>{t('meet.poll_close')}</Button
							>
						{/if}
						<Button class="poll-delete" size="sm" variant="ghost" onclick={() => void act(poll, 'delete')}
							>{t('meet.poll_delete_menu')}</Button
						>
					</div>
				{/if}
			</li>
		{:else}
			{#if !making}<li class="note">{t('meet.polls_empty')}</li>{/if}
		{/each}
	</ul>
</div>

<style>
	.polls {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		/* Room for the focus ring, which the scrolling edge cuts off */
		padding: 4px;
		margin: -4px;
		display: grid;
		align-content: start;
		justify-items: start;
		gap: var(--space-3);
	}
	.new,
	.list {
		width: 100%;
	}
	.new {
		display: grid;
		gap: var(--space-3);
	}
	.new > :global(button) {
		justify-self: start;
	}
	.new :global(:is(.poll-question, .poll-option)) {
		width: 100%;
		max-width: none;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.poll {
		display: grid;
		gap: var(--space-2);
		padding-block: var(--space-3);
		border-block-end: 1px solid var(--rule);
	}
	fieldset {
		display: grid;
		gap: var(--space-2);
		justify-items: start;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	legend {
		padding: 0;
		margin-block-end: var(--space-2);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.choice {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 32px;
		overflow-wrap: anywhere;
	}
	.result {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: var(--space-1) var(--space-2);
		width: 100%;
	}
	.text {
		overflow-wrap: anywhere;
	}
	.bar {
		grid-column: 1 / -1;
		height: 6px;
		border-radius: 3px;
		background: linear-gradient(var(--accent), var(--accent)) no-repeat 0 0 / calc(var(--share) * 100%) 100%
			var(--bg-subtle);
	}
	:global([dir='rtl']) .bar {
		background-position: 100% 0;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
