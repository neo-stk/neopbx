<!--
  The call screen, drawn flat: the name large, the number under it, the
  timer (with the quality bars and their sentence only when the call goes
  bad), then every action of the call as a round key with its word under
  it, four to a row, and Hang up at the bottom, the widest thing on the
  screen. On hold the time says "On hold 00:42" and Resume is the lime
  action. The other call (on hold, or ringing during this one) is a plain
  row at the top with its actions as pills. While a call rings out or
  reconnects, the keys that will work again stay in place, dimmed, and
  Hang up works. Everything comes in through props (types.ts); the
  component keeps no call state.
-->
<script lang="ts">
	import type { LookupContact } from '#lib/api/lookup.ts';
	import { formatClock, formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import FaxCallPace from '#lib/fax/FaxCallPace.svelte';
	import Avatar from './Avatar.svelte';
	import Btn from './Btn.svelte';
	import Control from './Control.svelte';
	import Glyph from './Glyph.svelte';
	import Hangup from './Hangup.svelte';
	import LineRow from './LineRow.svelte';
	import Pill from './Pill.svelte';
	import QualityBars from './QualityBars.svelte';
	import ContactPanel from '#lib/webcaller/ContactPanel.svelte';
	import { hasDetails } from '#lib/webcaller/contact.ts';
	import DoorPicture from './DoorPicture.svelte';
	import type { CallFeatures, CallView, DoorView, ParkedView, RingingView, VideoView } from './types.ts';

	interface Props {
		call: CallView;
		features: CallFeatures;
		parked?: ParkedView | null;
		/** The second call is the target of a transfer that asked first */
		transferring?: boolean;
		waiting?: RingingView | null;
		/** The desktop's column: less space above the name, popovers to its side */
		column?: boolean;
		/** The call outlived the person's session (EmergencyOnly.svelte): Mute and Hang up, and Resume while it is on hold */
		only?: boolean;
		/** Where you are: "phone" or "computer", for Move back */
		here?: 'phone' | 'computer';
		/** What a lookup provider knows about the other side, such as a NeoDesk contact with their computers (docs/lookup.md) */
		contact?: LookupContact | null;
		/** A move of this call is ringing right now */
		moveBusy?: boolean;
		/** Status of a move of this call (ringing on the target, or why it failed) */
		moveNote?: { message: string; error?: boolean } | null;
		/**
		 * An emergency call the far end can't hear yet (P84, P84a): the note
		 * while `off`, and while the microphone is `missing` the one action
		 * that turns it on.
		 */
		microphone?: { off: boolean; missing: boolean; turnOn: () => void; busy: boolean } | null;
		/** The call may carry video now (#396): the camera toggle and the pictures; null for an audio call */
		video?: VideoView | null;
		/** The other side is a door station this person may open: its camera and the key that opens it */
		door?: DoorView | null;
		on: {
			mute: () => void;
			/** Turns the camera on or off (video) */
			camera?: () => void;
			hold: () => void;
			keypad: (anchor: HTMLElement) => void;
			audio: (anchor: HTMLElement) => void;
			transfer: (anchor: HTMLElement) => void;
			add: (anchor: HTMLElement) => void;
			record: () => void;
			hangup: () => void;
			swap: () => void;
			join: () => void;
			completeTransfer: () => void;
			answerWaiting: () => void;
			declineWaiting: () => void;
			move: (anchor: HTMLElement) => void;
			moveBack: () => void;
			mini: () => void;
			/** Take as fax (features.takeFax) */
			takeFax?: () => void;
			/** Opens the door (door) */
			openDoor?: () => void;
			/** Adds the other side to the contacts: nobody knows the number */
			addContact?: (anchor: HTMLElement) => void;
		};
		/** Take as fax is on its way */
		takingFax?: boolean;
	}

	let {
		call,
		features,
		parked = null,
		transferring = false,
		waiting = null,
		column = false,
		only = false,
		here = 'computer',
		contact = null,
		moveBusy = false,
		moveNote = null,
		microphone = null,
		video = null,
		door = null,
		on,
		takingFax = false
	}: Props = $props();

	/** Shows a stream in a video element and follows it when it changes */
	function showStream(el: HTMLVideoElement, stream: MediaStream) {
		el.srcObject = stream;
		return {
			update(next: MediaStream) {
				if (el.srcObject !== next) el.srcObject = next;
			},
			destroy() {
				el.srcObject = null;
			}
		};
	}

	const reconnecting = $derived(call.reconnectingSeconds !== null);
	/** Answered (talking, on hold or reconnecting): the controls belong to it */
	const answered = $derived(call.talking || call.held);
	const off = $derived(reconnecting || !call.talking);
	const two = $derived(!!parked);
	const clock = (s: number) => formatClock(s, { pad: true });
	const tip = (id: string, key: string) => (features.tips ? { id: `np-tip-${call.id}-${id}`, key } : null);

	function anchor(e: MouseEvent): HTMLElement {
		return e.currentTarget as HTMLElement;
	}
</script>

<section
	class={['np-call', column && 'column', two && 'two', only && 'only']}
	aria-label={t('caller.call.label', { name: call.name })}
>
	{#if waiting}
		<div class="other" role="group" aria-label={t('caller.call.second_call')}>
			<p class="other-who">
				<strong>{waiting.name}</strong>{#if waiting.detail}<span>{waiting.detail}</span>{/if}
			</p>
			<div class="other-actions">
				<Pill tone="red" glyph="end" label={t('webcaller.incoming.decline')} onclick={on.declineWaiting} />
				<Pill tone="lime" glyph="call" label={t('caller.call.hold_and_answer')} onclick={on.answerWaiting} />
			</div>
		</div>
	{/if}

	{#if parked}
		<div class="other" role="group" aria-label={t('caller.call.label', { name: parked.name })}>
			<p class="other-who">
				<strong>{parked.name}</strong><span
					>{t('caller.call.on_hold', { time: clock(parked.heldSeconds) })}</span
				>
			</p>
			<div class="other-actions">
				<Pill tone="plain" glyph="swap" label={t('caller.call.swap')} onclick={on.swap} />
				{#if features.join}<Pill
						tone="plain"
						glyph="merge"
						label={t('caller.call.join')}
						onclick={on.join}
					/>{/if}
				{#if transferring}<Pill
						tone="plain"
						glyph="transfer"
						label={t('caller.call.transfer')}
						onclick={on.completeTransfer}
					/>{/if}
			</div>
		</div>
	{/if}

	<div
		class={[
			'party',
			call.held && 'held',
			call.fax && 'fax',
			video?.far && 'has-pictures',
			door?.camera && 'at-door'
		]}
	>
		{#if call.fax}
			<span class="fax-mark" aria-hidden="true"><Glyph name="fax" size={40} /></span>
		{:else if video?.far || video?.own}
			<!-- The far picture large, the own small in a corner; the sound plays on the speaker -->
			<div class={['pictures', !video.far && 'own-only']}>
				{#if video.far}
					<video class="far" use:showStream={video.far} autoplay playsinline muted aria-label={call.name}
					></video>
				{:else}
					<Avatar name={call.name} number={call.number} size="l" pictureOnly />
				{/if}
				{#if video.own}
					<video
						class="own"
						use:showStream={video.own}
						autoplay
						playsinline
						muted
						aria-label={t('caller.call.camera_own')}
					></video>
				{/if}
			</div>
		{:else if door?.camera}
			<DoorPicture call={door.call} name={door.name}
				><Avatar name={call.name} number={call.number} size="l" pictureOnly /></DoorPicture
			>
		{:else}
			<Avatar name={call.name} number={call.number} size="l" pictureOnly />
		{/if}
		<h2 class="name">{call.name}</h2>
		{#if call.fax}
			<p class="meta">
				{call.fax.box
					? t(call.fax.direction === 'in' ? 'caller.call.fax_in' : 'caller.call.fax_out', {
							box: call.fax.box
						})
					: t(call.fax.direction === 'in' ? 'caller.fax.received' : 'caller.fax.sent')}
			</p>
		{:else if call.meta}<p class="meta">{call.meta}</p>{/if}
		{#if call.shown && !call.fax}<p class="meta">
				{t('caller.call.shown', { number: formatPhone(call.shown) })}
			</p>{/if}
		{#if call.fax && call.fax.page !== null}
			<p class="time">
				{call.fax.pages
					? t('fax.progress.page_of', { page: call.fax.page, pages: call.fax.pages })
					: t('fax.progress.page', { page: call.fax.page })}
			</p>
			<FaxCallPace fax={call.fax.fax} />
		{:else if reconnecting}
			<p class="time quiet">
				{t('caller.call.reconnecting', { seconds: formatNumber(call.reconnectingSeconds) })}
			</p>
		{:else if call.held}
			<p class="time">{t('caller.call.on_hold', { time: clock(call.heldSeconds ?? 0) })}</p>
		{:else if call.seconds !== null}
			<p class="time">
				<span role="timer" aria-label={t('caller.call.duration')}>{clock(call.seconds)}</span>
				{#if call.quality === 'weak'}<QualityBars level={call.quality} />{/if}
			</p>
		{:else}
			<p class="time quiet">{call.stateWord}</p>
		{/if}
		{#if call.weakText && call.quality === 'weak' && !reconnecting && !call.held}<p class="weak">
				{call.weakText}
			</p>{/if}
	</div>

	{#if call.held && !reconnecting && !call.movedTo}
		<button type="button" class="resume" onclick={on.hold}
			><Glyph name="play" /><span>{t('caller.call.resume')}</span></button
		>
	{/if}

	{#if door?.canOpen && !call.movedTo && !call.held}
		<button
			type="button"
			class="resume"
			disabled={reconnecting || door.state !== 'shut'}
			onclick={on.openDoor}
			><Glyph name="door" /><span aria-live="polite"
				>{door.state === 'opened' ? t('caller.door.opened') : t('caller.door.open')}</span
			></button
		>
	{/if}

	{#if call.fax}
		<!-- A fax call has no controls: the machines talk, only Hang up stays -->
	{:else if call.movedTo}
		<div class="moved">
			<p class="moved-line">
				<Glyph name="move" /><span>{t('caller.move.now_on', { device: call.movedTo })}</span>
			</p>
			<Btn variant="plain" onclick={on.moveBack}
				>{here === 'phone' ? t('caller.move.back_phone') : t('caller.move.back_computer')}</Btn
			>
		</div>
	{:else}
		<!--
		  Every action of the call as a round key with its word. An action that
		  comes back by itself (while the call rings out or reconnects, Transfer
		  and Add person while a second call is up) stays in its place, dimmed,
		  so the grid never jumps; one the server or this device cannot do
		  (Record, Move this call, Keypad beside a dial pad) is not drawn at
		  all.
		-->
		<div class="controls" role="group" aria-label={t('caller.call.controls')}>
			<Control
				label={t('caller.call.mute')}
				glyph={call.muted ? 'mic_off' : 'mic'}
				pressed={call.muted}
				disabled={off}
				tip={tip('mute', 'M')}
				onclick={on.mute}
			/>
			{#if !only}
				{#if video && on.camera}
					<Control
						label={t('caller.call.camera')}
						glyph={video.on ? 'camera' : 'camera_off'}
						pressed={video.on}
						disabled={video.busy || off}
						onclick={on.camera}
					/>
				{/if}
				<Control
					label={t('caller.call.hold')}
					glyph="pause"
					pressed={call.held}
					disabled={reconnecting || !answered}
					tip={tip('hold', 'H')}
					onclick={on.hold}
				/>
				{#if features.keypad}
					<Control
						label={t('caller.call.keypad')}
						glyph="dialpad"
						haspopup
						disabled={off}
						onclick={(e) => on.keypad(anchor(e))}
					/>
				{/if}
				<Control
					label={t('caller.call.transfer')}
					glyph="transfer"
					haspopup
					disabled={off || two}
					onclick={(e) => on.transfer(anchor(e))}
				/>
				<Control
					label={t('caller.call.add')}
					glyph="person_add"
					haspopup
					disabled={off || two}
					onclick={(e) => on.add(anchor(e))}
				/>
				{#if features.record}
					<Control
						label={t('caller.call.record')}
						glyph="record"
						pressed={call.recordingSeconds !== null}
						recording={call.recordingSeconds !== null ? clock(call.recordingSeconds) : ''}
						disabled={off}
						onclick={on.record}
					/>
				{/if}
				<Control
					label={t('caller.call.audio')}
					glyph="audio"
					haspopup
					disabled={reconnecting}
					onclick={(e) => on.audio(anchor(e))}
				/>
				{#if features.move}
					<Control
						label={t('caller.move.title')}
						glyph="move"
						haspopup
						disabled={off || moveBusy}
						onclick={(e) => on.move(anchor(e))}
					/>
				{/if}
				{#if features.takeFax && on.takeFax}
					<Control
						label={t('caller.call.take_fax')}
						glyph="fax"
						disabled={off || takingFax}
						onclick={on.takeFax}
					/>
				{/if}
			{/if}
		</div>
		{#if features.mini}
			<!-- The mini window shows the call somewhere else rather than doing anything to it: one quiet line, so the grid stays at two rows on a phone -->
			<button type="button" class="mini-line" onclick={on.mini}
				><Glyph name="mini" size={20} /><span>{t('caller.mini.open')}</span></button
			>
		{/if}
		<!-- In the page empty first and filled when it applies, so a screen reader announces it -->
		{#if microphone}<p class="mic-off" role="status">{microphone.off ? t('caller.call.mic_off') : ''}</p>{/if}
		{#if microphone?.missing}
			<div class="mic-on">
				<Btn variant="primary" disabled={microphone.busy} onclick={microphone.turnOn}
					>{t('caller.call.mic_turn_on')}</Btn
				>
			</div>
		{/if}
		{#if moveNote}
			<p class={['move-note', moveNote.error && 'err']} role="status">{moveNote.message}</p>
		{/if}
	{/if}

	{#if contact && hasDetails(contact) && !call.movedTo}
		<div class="contact"><ContactPanel {contact} /></div>
	{:else if on.addContact && !call.movedTo && !two}
		<div class="contact add">
			<LineRow
				label={t('caller.recent.add_contact')}
				glyph="person_add"
				haspopup
				onclick={(e) => on.addContact?.(anchor(e))}
			/>
		</div>
	{/if}

	<div class="end">
		<Hangup
			label={t('caller.call.hangup')}
			tip={features.tips ? { id: `np-tip-${call.id}-end`, label: t('caller.call.hangup'), key: 'Esc' } : null}
			onclick={on.hangup}
		/>
	</div>
</section>

<style>
	.np-call {
		display: flex;
		flex-direction: column;
		width: 100%;
		max-width: 560px;
		min-height: 100%;
		margin-inline: auto;
		padding: 0 var(--np-space-5) var(--np-space-4);
	}
	.column {
		padding-bottom: var(--np-space-5);
	}
	.party {
		padding-top: var(--np-space-7);
		text-align: center;
	}
	/* A fax call shows the fax mark where a voice call shows the person, without a frame */
	.fax-mark {
		display: grid;
		place-items: center;
		height: var(--np-avatar-call);
		margin: 0 auto var(--np-space-4);
		color: var(--np-ink);
	}
	.party > :global(.np-avatar) {
		margin: 0 auto var(--np-space-4);
	}
	/*
	 * The door's camera takes the height the call screen has left, so Open
	 * the door and Hang up stay in view, on a phone above the tab bars
	 */
	.at-door > :global(.np-door-picture) {
		max-height: clamp(140px, 100dvh - 680px, 300px);
	}
	@media (max-width: 719px) {
		.party.at-door {
			padding-top: var(--np-space-4);
		}
		.at-door > :global(.np-door-picture) {
			max-height: clamp(140px, 100dvh - 744px, 300px);
		}
	}
	.pictures {
		position: relative;
		margin: 0 auto var(--np-space-4);
		width: 100%;
	}
	/*
	 * The far picture takes the height the call screen has left, so Mute
	 * and Hang up stay where they are on a phone (above the tab bars)
	 */
	.party.has-pictures {
		display: flex;
		flex: 1 1 0;
		flex-direction: column;
		align-items: center;
		min-height: 0;
	}
	.has-pictures .pictures {
		flex: 1 1 0;
		align-self: stretch;
		min-height: 140px;
		max-height: 480px;
	}
	.pictures.own-only {
		width: fit-content;
	}
	.pictures.own-only > :global(.np-avatar) {
		margin: 0 auto;
	}
	.far {
		display: block;
		width: 100%;
		height: 100%;
		border-radius: var(--np-radius-m);
		background: var(--np-fill);
		object-fit: cover;
	}
	.own {
		position: absolute;
		inset-inline-end: var(--np-space-2);
		bottom: var(--np-space-2);
		width: 28%;
		min-width: 72px;
		max-width: 160px;
		aspect-ratio: 3 / 4;
		border-radius: var(--np-radius-s);
		background: var(--np-fill);
		object-fit: cover;
		/* The person sees themselves as in a mirror */
		transform: scaleX(-1);
	}
	.own-only .own {
		inset-inline-end: calc(var(--np-space-2) * -6);
		width: 72px;
	}
	.column .party,
	.two .party {
		padding-top: var(--np-space-5);
	}
	.name {
		margin: 0;
		font: 500 var(--np-size-5) / var(--np-line-5) var(--np-font-display);
		letter-spacing: -0.02em;
		overflow-wrap: anywhere;
		unicode-bidi: plaintext;
	}
	.held .name {
		color: var(--np-ink-2);
	}
	.meta {
		margin: var(--np-space-1) 0 0;
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
		unicode-bidi: plaintext;
	}
	.time {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-3);
		margin: var(--np-space-3) 0 0;
		font-size: var(--np-size-4);
		font-variant-numeric: var(--np-numbers);
		line-height: var(--np-line-4);
	}
	.time.quiet {
		color: var(--np-ink-2);
	}
	.weak {
		margin: var(--np-space-1) 0 0;
		color: var(--np-amber);
	}
	.resume {
		display: inline-flex;
		align-self: center;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-width: 200px;
		height: 48px;
		margin-top: var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-lime);
		color: var(--np-on-lime);
		font: inherit;
		font-size: var(--np-size-3);
		font-weight: 600;
		cursor: pointer;
		transition: transform var(--np-motion-press) var(--np-ease-out);
	}
	.resume:disabled {
		opacity: 0.6;
		cursor: default;
	}
	.resume:active:not(:disabled) {
		transform: scale(var(--np-press-scale));
	}
	/*
	 * The keys: four to a row (three on the narrowest phones), each a 64 px
	 * disc with its word; the grid keeps its place between states
	 */
	.controls {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		row-gap: var(--np-space-4);
		justify-items: center;
		margin-top: var(--np-space-6);
	}
	.only .controls {
		grid-template-columns: minmax(0, 1fr);
	}
	.column .controls,
	.two .controls {
		margin-top: var(--np-space-5);
	}
	.mini-line {
		display: inline-flex;
		align-self: center;
		align-items: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		margin-top: var(--np-space-3);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink-2);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.resume:focus-visible,
	.mini-line:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.mini-line:hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
	.move-note {
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
		text-align: center;
	}
	.move-note.err {
		color: var(--np-red);
	}
	.mic-off {
		margin: var(--np-space-3) 0 0;
		color: var(--np-red);
		text-align: center;
	}
	.mic-off:empty {
		margin: 0;
	}
	.mic-on {
		display: flex;
		justify-content: center;
		margin-top: var(--np-space-2);
	}
	.contact {
		margin-top: var(--np-space-4);
	}
	/* On a short phone Hang up keeps its place; Recent has the same row */
	@media (max-width: 719px) and (max-height: 700px) {
		.add {
			display: none;
		}
	}
	.end {
		margin-top: auto;
		padding-top: var(--np-space-5);
	}
	.column .end {
		padding-top: var(--np-space-4);
	}
	.moved {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--np-space-4);
		margin-top: var(--np-space-6);
	}
	.moved-line {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		margin: 0;
		font-size: var(--np-size-3);
		font-weight: 500;
	}
	/*
	 * The other call: a plain row with a hairline under it, its name and
	 * state, then its actions as pills a thumb can hit
	 */
	.other {
		display: grid;
		gap: var(--np-space-3);
		padding: var(--np-space-3) 0 var(--np-space-4);
		border-bottom: 1px solid var(--np-line);
	}
	.other-who {
		display: grid;
		min-width: 0;
		margin: 0;
	}
	.other-who strong {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.other-who span {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	/* Side by side, as wide as they can be; long words (German) wrap to a second line */
	.other-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
	}
	.other-actions > :global(.np-pill) {
		flex: 1 1 0;
		min-width: max-content;
	}
	@media (hover: hover) {
		.resume:hover {
			background: var(--np-lime-hover);
		}
	}
	@media (max-width: 359px) {
		.np-call {
			padding-inline: var(--np-space-4);
		}
		.np-call:not(.only) .controls {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
</style>
