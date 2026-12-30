<!--
  The keypad, a page of its own on a phone: the typed number, large; under
  it up to two people it may belong to, or with nothing typed the redial
  and what the clipboard holds; the keys; the lime Call button, which stays
  on the screen without scrolling. Above it the call forwards that are on,
  since a phone has no other place that shows them.
-->
<script lang="ts">
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import CallButton from './CallButton.svelte';
	import CallFrom from './CallFrom.svelte';
	import { Finder } from './finder.svelte.ts';
	import ForwardRows from './ForwardRows.svelte';
	import Keypad from './Keypad.svelte';
	import PadOffers from './PadOffers.svelte';
	import { presenceOf, statusMark } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import { myStatus } from './status.svelte.ts';
	import TypedNumber from './TypedNumber.svelte';
	import { ui } from './ui.svelte.ts';

	const finder = new Finder(() => true);
	const matches = $derived(ui.number ? finder.hits.filter((h) => h.name && h.number).slice(0, 2) : []);
	const redial = $derived(ui.choice.length ? null : finder.redial);
	/** One's own status, while calls may not ring here as usual */
	const away = $derived(
		caller.profile?.features.status && myStatus.current?.status !== 'available' ? myStatus.current : null
	);

	/** Whom Call calls: the typed number, or for letters of a keyboard the best match */
	const target = $derived.by((): { number: string; name: string } | null => {
		if (finder.number) return { number: finder.number, name: finder.named?.name ?? '' };
		const best = matches[0];
		return best ? { number: best.number, name: best.name } : null;
	});

	function call() {
		if (target) void ui.dial(target.number);
		else if (!ui.number && redial) ui.number = redial.callback;
	}

	const callLabel = $derived(
		target
			? t('caller.dial.call_name', { name: target.name || formatPhone(target.number) })
			: redial && !ui.number
				? t('caller.dial.fill_redial', { name: redial.name || formatPhone(redial.callback) })
				: t('caller.dial.call')
	);
</script>

<section class="np-dial" aria-label={t('caller.dial.title')}>
	{#if away}
		<button
			type="button"
			class="status"
			aria-haspopup="dialog"
			onclick={(e) => ui.openSheet('me', e.currentTarget)}
			><PresenceMark mark={statusMark(away.status)} label={myStatus.word(away.status)} /></button
		>
	{/if}
	<TypedNumber
		value={ui.number}
		placeholder={t('caller.dial.empty')}
		emptyLabel={t('caller.dial.nothing_typed')}
	/>
	<div class="assist">
		<CallFrom to={target?.number ?? ''} />
		<ForwardRows one />
		{#if finder.emergencyDown}
			<p class="failed" role="alert">{t('softphone.error.emergency_unavailable')}</p>
		{:else if ui.failure && !ui.number}
			<p class="failed" role="status">{ui.failure}</p>
		{/if}
		{#each matches as m (m.key)}
			<button type="button" class="match" onclick={() => void ui.dial(m.number)}>
				<span class="sr-only">{t('caller.dial.call')}</span><span class="mark"
					>{#if m.colleague}<PresenceMark mark={presenceOf(m.colleague).mark} />{/if}</span
				>
				<span class="m-name">{m.name}</span>
				<span class="m-number">{formatPhone(m.number)}</span>
			</button>
		{/each}
		<PadOffers {redial} />
	</div>
	<Keypad
		label={t('caller.dial.keys')}
		pressed={ui.pressed}
		onkey={(k) => ui.type(k)}
		edit={{
			plus: !ui.number,
			erase: !!ui.number,
			onplus: () => ui.type('+'),
			onerase: () => ui.erase()
		}}
	/>
	<CallButton
		text={t('caller.dial.call')}
		label={callLabel}
		disabled={!finder.ready || (!target && (!!ui.number || !redial))}
		onclick={call}
	/>
</section>

<style>
	.np-dial {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: stretch;
		justify-content: flex-end;
		height: 100%;
		padding: var(--np-space-3) var(--np-space-5);
	}
	.status {
		display: inline-flex;
		align-self: center;
		align-items: center;
		min-height: var(--np-touch);
		margin-bottom: auto;
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.status:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.assist {
		display: flex;
		flex: 0 1 132px;
		flex-direction: column;
		min-height: var(--np-touch);
		margin: var(--np-space-1) 0 var(--np-space-2);
		overflow: hidden auto;
		scrollbar-width: thin;
	}
	/* Why the last call failed: in place, until the next key, call or click */
	.failed {
		display: flex;
		align-items: center;
		min-height: var(--np-touch);
		margin: 0;
		padding: 0 var(--np-space-3);
		font-weight: 500;
	}
	.match {
		display: grid;
		flex: none;
		grid-template-columns: 16px minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.mark {
		display: grid;
		place-items: center;
	}
	.m-name {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.m-number {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
		white-space: nowrap;
	}
	.match:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (max-width: 359px) {
		.np-dial {
			padding-inline: var(--np-space-3);
		}
		.np-dial :global(.np-keypad) {
			column-gap: var(--np-space-4);
		}
	}
	/* Short phones, and rows of calls above the page: smaller keys, so Call stays on the screen */
	@media (max-height: 740px) {
		.np-dial {
			--np-key: 60px;
			--np-call-button: 48px;
		}
		.np-dial :global(.np-keypad) {
			gap: 6px 32px;
		}
	}
	@media (max-height: 600px) {
		.np-dial {
			--np-key: 50px;
		}
	}
</style>
