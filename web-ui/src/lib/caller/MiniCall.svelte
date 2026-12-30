<!--
  The mini window's content: the call in one line (name, and the timer or
  "On hold 00:42" or "Reconnecting, 4 s"), with Mute, Hold and Hang up; a
  ringing call with Decline and Answer. When the emergency service can't
  hear the person it says so, with the button that turns the microphone on
  in place of Mute and Hold. It is drawn into the browser's
  picture-in-picture window or the desktop app's small window that stays
  on top (mini.ts), and in the kit.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { formatClock, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from './Glyph.svelte';
	import KeyTip from './KeyTip.svelte';
	import type { CallView, RingingView } from './types.ts';

	interface Props {
		call: CallView | null;
		ringing: RingingView | null;
		/** The name of the call on hold behind this one */
		parkedName?: string;
		/** Only who it is and Hang up, while a question stands under it */
		brief?: boolean;
		/** The far end can't hear the person (microphone.ts) */
		microphone?: { off: boolean; missing: boolean; busy: boolean; turnOn: () => void } | null;
		on: {
			mute: () => void;
			hold: () => void;
			hangup: () => void;
			answer: () => void;
			decline: () => void;
			/** Opens the list of microphones and speakers, and closes it again */
			audio?: () => void;
		};
		/** The list, in the place of the call's name and time while it is open */
		devices?: Snippet | null;
	}

	let {
		call,
		ringing,
		parkedName = '',
		brief = false,
		microphone = null,
		on,
		devices = null
	}: Props = $props();

	const clock = (s: number) => formatClock(s, { pad: true });
	const state = $derived.by(() => {
		if (!call) return '';
		if (call.reconnectingSeconds !== null)
			return t('caller.call.reconnecting', { seconds: formatNumber(call.reconnectingSeconds) });
		if (call.held) return t('caller.call.on_hold', { time: clock(call.heldSeconds ?? 0) });
		if (call.seconds !== null) return clock(call.seconds);
		return call.stateWord;
	});
</script>

{#if ringing && !call}
	<div
		class="np-mini incoming"
		role="group"
		aria-label={t('webcaller.incoming.announce', { name: ringing.name })}
	>
		<div class="copy"><strong>{ringing.name}</strong><span>{ringing.line}</span></div>
		<div class="actions">
			<button
				type="button"
				class="round red"
				aria-label={t('webcaller.incoming.decline')}
				onclick={on.decline}><Glyph name="end" /></button
			>
			<button type="button" class="round lime" aria-label={t('webcaller.incoming.answer')} onclick={on.answer}
				><Glyph name="call" /></button
			>
		</div>
	</div>
{:else if call}
	<div
		class={['np-mini', brief ? 'brief' : microphone?.off && 'unheard', devices && 'choosing']}
		role="group"
		aria-label={t('caller.call.label', { name: call.name })}
	>
		{#if devices}<div class="devices">{@render devices()}</div>{/if}
		<div class="copy">
			<strong>{call.name}</strong><span
				>{parkedName ? t('caller.mini.with_parked', { state, name: parkedName }) : state}</span
			>
		</div>
		<!-- In the window empty first and filled when it applies, so a screen reader announces it -->
		{#if microphone && !brief}<p class="mic" role="status">
				{microphone.off ? t('caller.call.mic_off') : ''}
			</p>{/if}
		<div class="actions">
			{#if brief}
				<!-- Mute and Hold come back with the answer -->
			{:else if microphone?.missing}
				<button type="button" class="mic-on" disabled={microphone.busy} onclick={microphone.turnOn}
					>{t('caller.call.mic_turn_on')}</button
				>
			{:else if !call.fax}
				<!-- A fax call has Hang up only --><button
					type="button"
					class="key np-has-tip"
					aria-label={t('caller.call.mute')}
					aria-pressed={call.muted}
					aria-describedby="np-mini-tip-{call.id}-mute"
					disabled={call.reconnectingSeconds !== null || !call.talking}
					onclick={on.mute}
					><Glyph name={call.muted ? 'mic_off' : 'mic'} /><KeyTip
						id="np-mini-tip-{call.id}-mute"
						label={t('caller.call.mute')}
						keys={['M']}
					/></button
				>
				<button
					type="button"
					class="key np-has-tip"
					aria-label={t('caller.call.hold')}
					aria-pressed={call.held}
					aria-describedby="np-mini-tip-{call.id}-hold"
					disabled={call.reconnectingSeconds !== null || !(call.talking || call.held)}
					onclick={on.hold}
					><Glyph name="pause" /><KeyTip
						id="np-mini-tip-{call.id}-hold"
						label={t('caller.call.hold')}
						keys={['H']}
					/></button
				>{#if on.audio}<button
						type="button"
						class="key"
						aria-label={t('caller.call.audio')}
						title={t('caller.call.audio')}
						aria-expanded={!!devices}
						disabled={call.reconnectingSeconds !== null}
						onclick={on.audio}><Glyph name="audio" /></button
					>{/if}{/if}
			<button
				type="button"
				class={['hangup', (brief || microphone?.missing) && 'small']}
				aria-label={t('caller.call.hangup')}
				onclick={on.hangup}><Glyph name="end" /><span>{t('caller.call.hangup')}</span></button
			>
		</div>
	</div>
{:else}
	<p class="np-mini empty">{t('caller.mini.empty')}</p>
{/if}

<style>
	.np-mini {
		display: grid;
		grid-template-rows: auto 1fr;
		box-sizing: border-box;
		height: 100%;
		min-height: 120px;
		margin: 0;
		padding: var(--np-space-3) var(--np-space-4);
		background: var(--np-bg);
		color: var(--np-ink);
		font-family: var(--np-font-text);
		font-size: var(--np-size-2);
		font-variant-numeric: var(--np-numbers);
		line-height: var(--np-line-2);
	}
	/* The two lines of the sentence and the buttons still fit the window's 120 px */
	.unheard {
		grid-template-rows: auto auto 1fr;
		padding-block: 6px;
	}
	/* The list over the call, in a window made higher for it */
	.choosing {
		grid-template-rows: minmax(0, 1fr) auto auto;
		gap: var(--np-space-2);
	}
	.devices {
		overflow-y: auto;
		margin-inline: calc(-1 * var(--np-space-4));
		padding-inline: var(--np-space-4);
	}
	.mic {
		margin: 0;
		color: var(--np-red-ink);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	/* Out of the rows, but there for the screen reader */
	.mic:empty {
		position: absolute;
	}
	.mic-on {
		flex: 1;
		min-width: 0;
		height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
		color: var(--np-inverse);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.mic-on:disabled {
		opacity: 0.38;
		cursor: default;
	}
	.hangup.small {
		flex: none;
		width: 64px;
	}
	.hangup.small > span {
		display: none;
	}
	.brief {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-3);
		height: auto;
		min-height: 0;
		padding: 4px var(--np-space-3) 0;
	}
	.brief .copy {
		flex: 1;
	}
	.brief .hangup {
		height: 32px;
	}
	.np-mini.empty {
		place-items: center;
		grid-template-rows: 1fr;
		background: var(--np-bg);
		box-shadow: none;
		color: var(--np-ink-2);
	}
	.incoming {
		grid-template-columns: 1fr auto;
		grid-template-rows: 1fr;
		align-items: center;
	}
	.copy {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--np-space-3);
		min-width: 0;
	}
	.incoming .copy {
		flex-direction: column;
		gap: 0;
	}
	strong {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 600;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		unicode-bidi: plaintext;
	}
	.copy span {
		color: var(--np-ink-2);
		white-space: nowrap;
	}
	.actions {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
	}
	.key,
	.round {
		position: relative;
		display: grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 1px solid var(--np-line-strong);
		border-radius: 50%;
		background: var(--np-bg);
		color: var(--np-ink);
		cursor: pointer;
		transition:
			background-color var(--np-motion-fill),
			color var(--np-motion-fill);
	}
	.key[aria-pressed='true'],
	.key[aria-expanded='true'] {
		border-color: var(--np-ink);
		background: var(--np-ink);
		color: var(--np-inverse);
	}
	.key:disabled {
		opacity: 0.38;
		cursor: default;
	}
	.hangup {
		display: flex;
		flex: 1;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		height: var(--np-touch);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-red);
		color: var(--np-on-red);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.round.red {
		border-color: var(--np-red);
		background: var(--np-red);
		color: var(--np-on-red);
	}
	.round.lime {
		border-color: var(--np-lime);
		background: var(--np-lime);
		color: var(--np-on-lime);
	}
	.key:focus-visible,
	.mic-on:focus-visible,
	.round:focus-visible,
	.hangup:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.np-mini :global(.np-tip) {
		inset-block-end: calc(100% + 4px);
	}
	@media (hover: hover) {
		.key:not([aria-pressed='true'], [aria-expanded='true']):not(:disabled):hover {
			background: var(--np-hover);
		}
		.hangup:hover,
		.round.red:hover {
			background: var(--np-red-hover);
		}
		.round.lime:hover {
			background: var(--np-lime-hover);
		}
	}
</style>
