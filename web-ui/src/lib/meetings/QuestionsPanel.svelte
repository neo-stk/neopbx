<!--
  Questions to who runs the meeting: the open ones first, those most people
  ask for ahead. Everybody can ask for the answer to another's; who runs the
  meeting answers in writing or aloud, dismisses, deletes and opens again.
  Whoever asked can delete theirs.
-->
<script lang="ts">
	import type { Question, QuestionAction } from '#lib/api/meetings.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import type { MeetingSession } from './session.svelte.ts';

	let { session }: { session: MeetingSession } = $props();

	let text = $state('');
	let failed = $state('');
	/** The question an organiser writes an answer to */
	let answering = $state('');
	let answer = $state('');

	async function ask(e: SubmitEvent) {
		e.preventDefault();
		failed = '';
		if (!text.trim()) return;
		if (await session.ask(text.trim())) text = '';
		else failed = session.error ?? t('meet.action_failed');
	}

	async function act(q: Question, action: QuestionAction, written = '') {
		if (await session.actOnQuestion(q.id, action, written)) return true;
		toast.error(session.error ?? t('meet.action_failed'));
		return false;
	}

	async function remove(q: Question) {
		const ok = await confirm({
			title: t('meet.question_delete_title'),
			message: q.body,
			confirmLabel: t('meet.poll_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok) await act(q, 'delete');
	}

	function write(q: Question) {
		answering = q.id;
		answer = q.answer;
	}

	async function sendAnswer(e: SubmitEvent, q: Question) {
		e.preventDefault();
		if (await act(q, 'answer', answer.trim())) answering = '';
	}
</script>

<div class="questions">
	<ul class="list" aria-live="polite">
		{#each session.questions as q (q.id)}
			<li class="question" data-state={q.state}>
				<div class="head">
					<span class="from">{q.name}</span>
					{#if session.organises || q.mine}
						<MenuButton kebab label={t('meet.actions_for', { name: q.body })}>
							{#if session.organises && q.state !== 'dismissed'}
								<MenuItem icon={ICONS.edit} onselect={() => write(q)}>{t('meet.question_answer')}</MenuItem>
							{/if}
							{#if session.organises && q.state === 'open'}
								<MenuItem icon={ICONS.approve} onselect={() => void act(q, 'answer')}
									>{t('meet.question_aloud')}</MenuItem
								>
								<MenuItem icon={ICONS.reject} onselect={() => void act(q, 'dismiss')}
									>{t('meet.question_dismiss')}</MenuItem
								>
							{:else if session.organises}
								<MenuItem icon="undo" onselect={() => void act(q, 'reopen')}
									>{t('meet.question_reopen')}</MenuItem
								>
							{/if}
							<MenuItem class="question-delete" icon={ICONS.delete} danger onselect={() => void remove(q)}
								>{t('meet.poll_delete_menu')}</MenuItem
							>
						</MenuButton>
					{/if}
				</div>
				<p>{q.body}</p>
				{#if answering === q.id}
					<form class="answer-form" onsubmit={(e) => void sendAnswer(e, q)}>
						<label class="sr-only" for="answer-{q.id}">{t('meet.question_your_answer')}</label>
						<Textarea
							id="answer-{q.id}"
							class="answer-input"
							rows={2}
							maxlength={2000}
							bind:value={answer}
							data-autofocus
						/>
						<Button class="answer-send" size="sm" variant="primary" type="submit" busy={session.busy}
							>{t('meet.send')}</Button
						>
						<Button size="sm" variant="ghost" onclick={() => (answering = '')}>{t('common.cancel')}</Button>
					</form>
				{:else if q.state === 'answered'}
					<p class="answer">{q.answer || t('meet.question_answered')}</p>
				{:else if q.state === 'dismissed'}
					<p class="note">{t('meet.question_dismissed')}</p>
				{:else if q.mine || session.organises}
					{#if q.votes}<p class="note">{t('meet.question_votes', { count: formatNumber(q.votes) })}</p>{/if}
				{:else}
					<Button
						class="question-vote"
						size="sm"
						aria-pressed={q.voted}
						icon="add"
						onclick={() => void act(q, q.voted ? 'unvote' : 'vote')}
						>{t('meet.question_too')}{#if q.votes}
							({formatNumber(q.votes)}){/if}</Button
					>
				{/if}
			</li>
		{:else}
			<li class="note">{t('meet.questions_empty')}</li>
		{/each}
	</ul>
	<form class="compose" onsubmit={ask}>
		<label class="sr-only" for="question-input">{t('meet.question_yours')}</label>
		<Textarea
			id="question-input"
			class="question-input"
			rows={2}
			maxlength={500}
			placeholder={t('meet.question_yours')}
			bind:value={text}
		/>
		<Button class="question-ask" type="submit" busy={session.busy}>{t('meet.question_ask')}</Button>
	</form>
	<FormStatus message={failed} tone="error" />
</div>

<style>
	.questions {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-height: 0;
	}
	.list {
		flex: 1;
		min-height: 8rem;
		overflow-y: auto;
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.question {
		display: grid;
		gap: var(--space-1);
		justify-items: start;
		padding-block: var(--space-2);
		border-block-end: 1px solid var(--rule);
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		width: 100%;
	}
	.from {
		font-weight: 600;
	}
	p {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.answer {
		padding-inline-start: var(--space-3);
	}
	.note {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.compose,
	.answer-form {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: flex-end;
		width: 100%;
	}
	.compose :global(.question-input),
	.answer-form :global(.answer-input) {
		flex: 1 1 100%;
	}
</style>
