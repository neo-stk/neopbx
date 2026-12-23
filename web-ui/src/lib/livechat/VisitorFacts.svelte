<!--
  What an agent may know of a website visitor: who they said they are,
  the page they are on, where they came from, their browser and address,
  and the rating. Everything except the address and the times comes from
  the visitor's browser, so it is shown as text; the page is a link only
  when it lies on one of the widget's own sites (page_on_site). The chat
  page shows it next to a visitor's conversation, the Live chat page in
  the visitor's sheet. When the visitor gave an e-mail address, the contact
  a lookup provider has for it follows below (docs/lookup.md).
-->
<script lang="ts">
	import { conversationContact, type Visitor } from '#lib/api/livechat.ts';
	import type { LookupContact } from '#lib/api/lookup.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import ContactPanel from '#lib/webcaller/ContactPanel.svelte';
	import { VISITOR_STATE_KEY, VISITOR_STATE_TONE, visitorState } from './widgets.ts';

	let { visitor }: { visitor: Visitor } = $props();

	let contact = $state.raw<LookupContact | null>(null);
	const conversation = $derived(visitor.email ? visitor.conversation_id : '');
	$effect(() => {
		contact = null;
		if (!conversation) return;
		const ctrl = new AbortController();
		conversationContact(conversation, ctrl.signal).then(
			(c) => (contact = c),
			// The visitor's own facts stand without it
			() => {}
		);
		return () => ctrl.abort();
	});

	const status = $derived(visitorState(visitor));
	const items = $derived<Fact[]>([
		{ label: t('live_chat.fact_state'), value: stateValue },
		{ label: t('live_chat.fact_name'), value: visitor.name, empty: t('live_chat.not_given') },
		{
			label: t('live_chat.fact_email'),
			value: visitor.email ? emailValue : '',
			empty: t('live_chat.not_given')
		},
		{ label: t('live_chat.fact_phone'), value: visitor.phone, empty: t('live_chat.not_given') },
		{ label: t('live_chat.fact_widget'), value: visitor.widget_name },
		{ label: t('live_chat.fact_page'), value: visitor.page_url ? pageValue : '' },
		{ label: t('live_chat.fact_referrer'), value: visitor.referrer },
		{ label: t('live_chat.fact_browser'), value: visitor.browser },
		...(visitor.address ? [{ label: t('live_chat.fact_address'), value: addressValue } as Fact] : []),
		{ label: t('live_chat.fact_started'), value: startedValue },
		{ label: t('live_chat.fact_seen'), value: seenValue },
		...(visitor.rating ? [{ label: t('live_chat.fact_rating'), value: ratingText() } as Fact] : [])
	]);

	function ratingText(): string {
		const word = visitor.rating === 'good' ? t('live_chat.rating_good') : t('live_chat.rating_bad');
		return visitor.rating_comment ? `${word}: ${visitor.rating_comment}` : word;
	}
</script>

{#snippet stateValue()}<Status
		tone={VISITOR_STATE_TONE[status]}
		label={t(VISITOR_STATE_KEY[status])}
	/>{/snippet}
{#snippet emailValue()}<ValueCopy
		value={visitor.email}
		mono={false}
		label={t('live_chat.fact_email')}
	/>{/snippet}
{#snippet addressValue()}<ValueCopy value={visitor.address} label={t('live_chat.fact_address')} />{/snippet}
{#snippet startedValue()}<Time value={visitor.created_at} />{/snippet}
{#snippet seenValue()}<Time value={visitor.last_seen_at} />{/snippet}
{#snippet pageValue()}{#if visitor.page_on_site}<a
			class="visitor-page"
			href={visitor.page_url}
			target="_blank"
			rel="noopener noreferrer nofollow">{visitor.page_title || visitor.page_url}</a
		>{:else}<span class="visitor-page-text">{visitor.page_url}</span>{/if}{/snippet}

<Facts {items} label={t('live_chat.facts_label')} />
{#if contact}
	<div class="visitor-contact">
		<h3>{contact.name || contact.company}</h3>
		<ContactPanel {contact} />
	</div>
{/if}

<style>
	.visitor-contact {
		margin-top: var(--space-5);
	}
	h3 {
		font-size: var(--text-md);
	}
	/* The call screen centres this line; here everything starts at the edge */
	.visitor-contact :global(.from) {
		justify-content: flex-start;
	}
	.visitor-page,
	.visitor-page-text {
		overflow-wrap: anywhere;
	}
</style>
