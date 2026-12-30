<!--
  The mini window's content wired to the softphone: the current call or
  the call that rings, with M, H and Escape twice as in the main window.
  Drawn by mini.svelte.ts into the picture-in-picture, desktop or pop-up
  window `win`; it closes that window when no call is left, unless it is
  the pop-out phone, which shows its dial pad then (#402).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import type { CallSnapshot } from '#lib/softphone/types.ts';
	import AudioDevices from './AudioDevices.svelte';
	import EmergencyQuestion from './EmergencyQuestion.svelte';
	import { keyAction } from './keyboard.ts';
	import { microphoneView } from './microphone.ts';
	import MiniCall from './MiniCall.svelte';
	import MiniDialer from './MiniDialer.svelte';
	import { mini } from './mini.svelte.ts';
	import { secondNow } from './tick.svelte.ts';
	import { ringingCalls, ui, upCalls } from './ui.svelte.ts';
	import { callView, conferenceName, faxCallView, parkedView, ringingView, withFarParty } from './views.ts';

	let { win }: { win: Window } = $props();

	let choosing = $state(false);

	/** How much higher the window is while the list of devices is open */
	const LIST_HEIGHT = 260;

	function choose(open: boolean) {
		if (open === choosing) return;
		choosing = open;
		try {
			if (!mini.dialer) win.resizeBy(0, open ? LIST_HEIGHT : -LIST_HEIGHT);
		} catch {
			// A window that keeps its size scrolls the list
		}
	}

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const up = $derived(upCalls(snap));
	const ringing = $derived(ringingCalls(snap));
	const current = $derived(
		phone?.currentCall && up.some((c) => c.id === phone.currentCall?.id) ? phone.currentCall : (up[0] ?? null)
	);
	const other = $derived(up.find((c) => c.id !== current?.id) ?? null);
	const named = (c: CallSnapshot) =>
		withFarParty(c, caller.own.calls, snap?.device_id ?? null, caller.profile?.extension?.number ?? null);
	const conference = $derived.by(() => {
		const c = current ? caller.conferences[current.id] : undefined;
		return c?.parties.length ? c : undefined;
	});
	const nameOf = (c: { remote: { number: string; name: string } }) =>
		caller.nameOf(c.remote.number, c.remote.name);
	const ctx = $derived({
		now: secondNow(),
		nameOf,
		heldSince: ui.heldSince,
		recoveringSince: ui.recoveringSince,
		recordingSince: ui.recordingSince
	});

	// A fax call has Hang up only, as on the call screen
	const faxView = $derived(faxCallView(current ? caller.ownCallOf(current) : null, () => ''));

	// The list belongs to the call it was opened in
	const currentId = $derived(current?.id);
	$effect(() => {
		void currentId;
		untrack(() => choose(false));
	});

	// The window goes once nothing is up or ringing any more; the pop-out phone stays
	$effect(() => {
		if (!up.length && !ringing.length && !mini.dialer) mini.hide();
	});

	$effect(() => {
		const onKey = (e: KeyboardEvent) => {
			const a = keyAction(
				{ key: e.key, ctrl: e.ctrlKey, meta: e.metaKey, alt: e.altKey, handled: e.defaultPrevented },
				{
					desktop: false,
					layer: false,
					typing: false,
					onButton: !!(e.target as Element | null)?.closest?.('button'),
					ringing: !current && ringing.length > 0,
					inCall: !!current,
					fax: !!faxView,
					dialing: false,
					hasNumber: false,
					escapeAt: ui.escapeAt,
					now: Date.now()
				}
			);
			if (a.do === 'none') return;
			e.preventDefault();
			if (a.do === 'mute') ui.toggleMute(current);
			else if (a.do === 'hold' && current) ui.toggleHold(current);
			else if (a.do === 'arm_hangup') ui.escapeAt = Date.now();
			else if (a.do === 'hangup' && current) ui.hangup(current);
			else if (a.do === 'answer' && ringing[0]) void ui.answer(ringing[0]);
			else if (a.do === 'decline' && ringing[0]) ui.decline(ringing[0]);
		};
		win.document.addEventListener('keydown', onKey);
		return () => win.document.removeEventListener('keydown', onKey);
	});
</script>

{#if mini.dialer && !current && !ringing.length && !ui.question}
	<MiniDialer {win} />
{:else}
	<!-- In the taller pop-out phone the call keeps its own height, in the middle -->
	<div class={['call', mini.dialer && 'popout', ui.question && 'asks']}>
		<MiniCall
			brief={!!ui.question && !mini.dialer}
			call={current
				? {
						...callView(named(current), ctx),
						fax: faxView,
						...(conference
							? { name: conferenceName(conference.parties, (n, f) => caller.nameOf(n, f)), meta: '' }
							: {})
					}
				: null}
			ringing={ringing[0]
				? ringingView(named(ringing[0]), nameOf, caller.ringingOwnCall(ringing[0])?.called ?? null)
				: null}
			microphone={current && {
				...microphoneView(current),
				busy: ui.micBusy,
				turnOn: () => void ui.turnOnMicrophone(current.id)
			}}
			parkedName={other?.state === 'held' ? parkedView(named(other), ctx).name : ''}
			on={{
				mute: () => ui.toggleMute(current),
				hold: () => current && ui.toggleHold(current),
				hangup: () => current && ui.hangup(current),
				answer: () => ringing[0] && void ui.answer(ringing[0]),
				decline: () => ringing[0] && ui.decline(ringing[0]),
				audio: () => choose(!choosing)
			}}
			devices={choosing && current ? devices : null}
		/>
		{#if ui.question}{#key ui.question}<EmergencyQuestion small />{/key}{/if}
	</div>
{/if}

{#snippet devices()}
	{#if snap && phone}
		<AudioDevices
			microphones={snap.microphones}
			speakers={snap.can_choose_speaker ? snap.speakers : null}
			microphone={snap.microphone_id}
			opening={snap.microphone_opening}
			speaker={snap.speaker_id}
			onmicrophone={(id) => void phone.phone.selectMicrophone(id).catch((err) => ui.say(ui.errorText(err)))}
			onspeaker={(id) => void phone.phone.selectSpeaker(id)}
		/>
	{/if}
{/snippet}

<style>
	.call {
		height: 100%;
	}
	.popout {
		display: flex;
		flex-direction: column;
		justify-content: center;
		background: var(--np-bg);
	}
	/* The question under the call, all in the window's 120 px */
	.asks {
		display: flex;
		flex-direction: column;
	}
	.popout :global(.np-mini) {
		height: auto;
	}
</style>
