<!-- The chat of the meeting with its questions and polls, one at a time; each says what is new in it -->
<script lang="ts">
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import ChatPanel from './ChatPanel.svelte';
	import PollsPanel from './PollsPanel.svelte';
	import QuestionsPanel from './QuestionsPanel.svelte';
	import type { MeetingSession, Talk } from './session.svelte.ts';

	let { session }: { session: MeetingSession } = $props();

	const KEY = { chat: 'meet.chat', questions: 'meet.questions', polls: 'meet.polls' } as const;
	const label = (talk: Talk) =>
		session.news[talk] ? `${t(KEY[talk])} (${formatNumber(session.news[talk])})` : t(KEY[talk]);
</script>

<section class="talk" aria-label={t(KEY[session.talk])}>
	<SegmentedFilter
		class="talk-choice"
		label={t('meet.talk')}
		options={(['chat', 'questions', 'polls'] as const).map((value) => ({ value, label: label(value) }))}
		value={session.talk}
		onchange={(v) => session.openTalk(v)}
	/>
	{#if session.talk === 'chat'}<ChatPanel {session} />{:else if session.talk === 'questions'}<QuestionsPanel
			{session}
		/>{:else}<PollsPanel {session} />{/if}
</section>

<style>
	.talk {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-height: 0;
		height: 100%;
	}
</style>
