<!--
  The running call as a bar under the field: who, the number and the time,
  then mute, hold, keypad, transfer, "open large" and Hang up, round and
  without words (each has its name and tooltip). The page below stays
  usable. On a phone it is a strip with the name, the time, mute and Hang
  up; a press on the name brings the call back over the screen.
-->
<script lang="ts">
	import { formatClock, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Avatar from './Avatar.svelte';
	import Control from './Control.svelte';
	import Glyph from './Glyph.svelte';
	import QualityBars from './QualityBars.svelte';
	import type { CallFeatures, CallView } from './types.ts';

	interface Props {
		call: CallView;
		features: Pick<CallFeatures, 'tips'>;
		/** A second call is up: the transfer waits */
		two?: boolean;
		phone?: boolean;
		/** A move of the call: how it goes, or why it failed */
		note?: { message: string; error?: boolean } | null;
		on: {
			mute: () => void;
			hold: () => void;
			keypad: (anchor: HTMLElement) => void;
			transfer: (anchor: HTMLElement) => void;
			large: () => void;
			hangup: () => void;
		};
	}

	let { call, features, two = false, phone = false, note = null, on }: Props = $props();

	const reconnecting = $derived(call.reconnectingSeconds !== null);
	const off = $derived(reconnecting || !call.talking);
	const plain = $derived(!call.fax && !call.movedTo);
	const clock = (s: number) => formatClock(s, { pad: true });
	const tip = (id: string, key: string) =>
		features.tips ? { id: `np-bar-tip-${call.id}-${id}`, key } : null;
	const anchor = (e: MouseEvent) => e.currentTarget as HTMLElement;
	/** What the call does now when it does not simply talk */
	const words = $derived(
		joinParts(
			[
				call.fax
					? call.fax.box
						? t(call.fax.direction === 'in' ? 'caller.call.fax_in' : 'caller.call.fax_out', {
								box: call.fax.box
							})
						: t(call.fax.direction === 'in' ? 'caller.fax.received' : 'caller.fax.sent')
					: '',
				call.movedTo ? t('caller.move.now_on', { device: call.movedTo }) : '',
				reconnecting
					? t('caller.call.reconnecting', { seconds: formatNumber(call.reconnectingSeconds ?? 0) })
					: call.held
						? t('caller.call.on_hold', { time: clock(call.heldSeconds ?? 0) })
						: call.seconds === null
							? call.stateWord
							: ''
			].filter(Boolean)
		)
	);
	const talking = $derived(!reconnecting && !call.held && call.seconds !== null);
</script>

<section class={['np-callbar', phone && 'phone']} aria-label={t('caller.call.label', { name: call.name })}>
	<button type="button" class="who" onclick={on.large}>
		{#if !phone}<Avatar name={call.name} number={call.number} size="m" />{/if}
		<span class="copy">
			<strong>{call.name}</strong>
			<span class="line">
				{#if !call.fax && !phone && call.meta}<bdi dir="auto">{call.meta}</bdi>{/if}
				{#if words}<span>{words}</span>{/if}
				{#if talking}<span role="timer" aria-label={t('caller.call.duration')}
						>{clock(call.seconds ?? 0)}</span
					>{/if}
				{#if call.recordingSeconds !== null}<span class="rec"
						><span class="dot" aria-hidden="true"></span>{t('caller.call.record')}</span
					>{/if}
				{#if call.quality === 'weak' && talking}<QualityBars level={call.quality} /><span class="weak"
						>{call.weakText}</span
					>{/if}
			</span>
			{#if note}<span class={['note', note.error && 'err']} role="status">{note.message}</span>{/if}
		</span>
		<span class="sr-only">{t('caller.call.open_large')}</span>
	</button>
	<div class="controls" role="group" aria-label={t('caller.call.controls')}>
		{#if plain}
			<Control
				bare
				label={t('caller.call.mute')}
				glyph={call.muted ? 'mic_off' : 'mic'}
				pressed={call.muted}
				disabled={off}
				tip={tip('mute', 'M')}
				onclick={on.mute}
			/>
			{#if !phone}
				<Control
					bare
					label={call.held ? t('caller.call.resume') : t('caller.call.hold')}
					glyph={call.held ? 'play' : 'pause'}
					disabled={reconnecting || !(call.talking || call.held)}
					tip={tip('hold', 'H')}
					onclick={on.hold}
				/>
				<Control
					bare
					label={t('caller.call.keypad')}
					glyph="dialpad"
					haspopup
					disabled={off}
					onclick={(e) => on.keypad(anchor(e))}
				/>
				<Control
					bare
					label={t('caller.call.transfer')}
					glyph="transfer"
					haspopup
					disabled={off || two}
					onclick={(e) => on.transfer(anchor(e))}
				/>
			{/if}
		{/if}
		{#if !phone}<Control bare label={t('caller.call.open_large')} glyph="down" onclick={on.large} />{/if}
		<button
			type="button"
			class="end"
			aria-label={t('caller.call.hangup')}
			title={t('caller.call.hangup')}
			aria-keyshortcuts={features.tips ? 'Escape' : undefined}
			onclick={on.hangup}><Glyph name="end" /></button
		>
	</div>
</section>

<style>
	.np-callbar {
		--np-control: 52px;
		display: flex;
		align-items: center;
		gap: var(--np-space-4);
		min-height: 84px;
		padding: var(--np-space-2) 28px;
		border-bottom: 1px solid var(--np-line);
		background: var(--np-tint);
	}
	.phone {
		--np-control: 44px;
		gap: var(--np-space-2);
		min-height: 60px;
		padding: var(--np-space-1) var(--np-space-4);
	}
	.who {
		display: flex;
		flex: 1;
		align-items: center;
		gap: 14px;
		min-width: 0;
		min-height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.copy {
		display: grid;
		min-width: 0;
	}
	strong {
		overflow: hidden;
		font: 600 20px/24px var(--np-font-display);
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.phone strong {
		font-size: var(--np-size-3);
		line-height: 20px;
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0 var(--np-space-2);
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.rec {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--np-ink);
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-red);
	}
	.weak {
		color: var(--np-amber);
	}
	.note.err {
		color: var(--np-red-ink);
	}
	.controls {
		display: flex;
		flex: none;
		align-items: center;
		gap: 14px;
	}
	.phone .controls {
		gap: var(--np-space-2);
	}
	.end {
		display: grid;
		place-items: center;
		width: var(--np-control);
		height: var(--np-control);
		padding: 0;
		border: 0;
		border-radius: 50%;
		background: var(--np-red);
		color: var(--np-on-red);
		cursor: pointer;
	}
	.end:active {
		background: var(--np-red-pressed);
	}
	.who:focus-visible,
	.end:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (max-width: 1099px) {
		.np-callbar:not(.phone) {
			padding-inline: var(--np-space-4);
		}
		.controls {
			gap: var(--np-space-2);
		}
	}
	@media (hover: hover) {
		.end:hover {
			background: var(--np-red-hover);
		}
	}
</style>
