<!--
  A fax in the list: the other side, one line (where a live fax stands,
  or its subject or pages), the time. An unread fax is bold with a dot;
  otherwise an arrow says received or sent. A live fax has a thin meter
  under its line while its pages go.
-->
<script lang="ts">
	import type { Fax } from '#lib/api/fax.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import Row from '#lib/caller/Row.svelte';
	import { whenText } from '#lib/caller/when.ts';
	import { isFailed, isLive, isUnread, share, stateText } from './faxes.ts';
	import type { FaxStore } from './store.svelte.ts';

	interface Props {
		fax: Fax;
		/** The list the fax is in: its progress, boxes and names */
		store: FaxStore;
		selected?: boolean;
		/** Name the box in the line: the list shows several */
		showBox?: boolean;
		onclick: () => void;
		/** Picking several: whether this one is picked; undefined while the list is not picking */
		checked?: boolean;
	}

	let { fax: f, store, selected = false, showBox = false, onclick, checked }: Props = $props();

	const p = $derived(store.progressFor(f));
	const unread = $derived(isUnread(f));
	const failed = $derived(isFailed(f, p));
	const line = $derived.by(() => {
		const state = stateText(f, p);
		if (state && (isLive(f, p) || failed || f.status === 'cancelled')) return state;
		const parts = [f.subject || tn('caller.fax.pages_one', 'caller.fax.pages_other', f.pages)];
		// A sentence of its own ends with a stop; inside the line it does not
		if (state) parts.push(state.replace(/\.$/, ''));
		const box = showBox ? store.boxes.find((b) => b.id === f.box_id) : undefined;
		if (box && store.boxName(box) === box.name) parts.push(box.name);
		return joinParts(parts);
	});
	const meter = $derived(share(f, p));
</script>

<div class={['np-fax-row', failed && 'failed']}>
	<Row title={store.nameOf(f)} strong={unread} {selected} pressed={checked} {onclick}>
		{#snippet start()}
			{#if checked !== undefined}
				<span class={['pick', checked && 'on']} aria-hidden="true"
					>{#if checked}<Glyph name="check" size={16} />{/if}</span
				>
			{:else if unread}
				<span class="dot" role="img" aria-label={t('caller.fax.unread')}></span>
			{:else}
				<span role="img" aria-label={t(f.direction === 'in' ? 'caller.fax.received' : 'caller.fax.sent')}
					><Glyph name={f.direction === 'in' ? 'incoming' : 'outgoing'} size={20} /></span
				>
			{/if}
		{/snippet}
		{#snippet sub()}
			<span class="line">{line}</span>
			{#if meter !== null}<span class="meter" aria-hidden="true"
					><span style:inline-size={`${Math.round(meter * 100)}%`}></span></span
				>{/if}
		{/snippet}
		{#snippet end()}{whenText(f.created_at)}{/snippet}
	</Row>
</div>

<style>
	/* The box of a row that can be picked: empty, or filled with a tick */
	.pick {
		display: inline-grid;
		place-items: center;
		width: 20px;
		height: 20px;
		border: 1.5px solid var(--np-ink-2);
		border-radius: 4px;
	}
	.pick.on {
		border-color: var(--np-ink);
		background: var(--np-ink);
		color: var(--np-bg);
	}
	.np-fax-row :global(.np-row .copy > span) {
		display: grid;
		gap: 6px;
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-ink);
	}
	.line {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.failed .line {
		color: var(--np-ink);
	}
	.meter {
		display: block;
		block-size: 2px;
		background: var(--np-line);
	}
	.meter > span {
		display: block;
		block-size: 100%;
		background: var(--np-ink);
		transition: inline-size 400ms var(--np-ease-out);
	}
	@media (prefers-reduced-motion: reduce) {
		.meter > span {
			transition: none;
		}
	}
</style>
