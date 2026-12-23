<!--
  The live call, wired to the softphone: the call screen (CallPanel) for
  the current call with the one waiting on hold and a call that rings
  during it, or the incoming call when only a call rings. The phone shows
  it over the screen; the desktop in the right column (`column`), where a
  ringing call without a call up is a compact panel above `children`.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { contactOf, isUnknown } from '#lib/webcaller/contact.ts';
	import { sameNumber } from '#lib/softphone/owncalls.ts';
	import { findChatPeer, prefillContact } from './chat-peer.ts';
	import ContactSheet from './ContactSheet.svelte';
	import { callerFax } from './fax.svelte.ts';
	import CallPanel from './CallPanel.svelte';
	import IncomingPanel from './IncomingPanel.svelte';
	import { microphoneView } from './microphone.ts';
	import { mini } from './mini.svelte.ts';
	import { secondNow } from './tick.svelte.ts';
	import type { CallSnapshot } from '#lib/softphone/types.ts';
	import { openDoor } from '#lib/api/doors.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import type { OwnCall } from '#lib/api/owndevices.ts';
	import type { CallFeatures, DoorView, VideoView } from './types.ts';
	import { ringingCalls, ui, upCalls } from './ui.svelte.ts';
	import {
		callView,
		faxCallView,
		moveAway,
		withFarParty,
		conferenceName,
		moveStatus,
		moveTargetName,
		parkedView,
		ringingView,
		type ViewContext
	} from './views.ts';
	import { viewport } from './viewport.svelte.ts';

	let { column = false, children }: { column?: boolean; children?: Snippet } = $props();

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const up = $derived(upCalls(snap));
	const ringing = $derived(ringingCalls(snap));
	/** A call moved here from another device of the person is named by its far party (#970) */
	const named = (c: CallSnapshot) =>
		withFarParty(c, caller.own.calls, snap?.device_id ?? null, caller.profile?.extension?.number ?? null);
	const current = $derived(
		phone?.currentCall && up.some((c) => c.id === phone.currentCall?.id) ? phone.currentCall : (up[0] ?? null)
	);
	const other = $derived(up.find((c) => c.id !== current?.id) ?? null);
	/** The others of a call of three or more this browser joined (#975) */
	const conference = $derived.by(() => {
		const c = current ? caller.conferences[current.id] : undefined;
		return c?.parties.length ? c : undefined;
	});
	const nameOf = (c: { remote: { number: string; name: string } }) =>
		caller.nameOf(c.remote.number, c.remote.name);

	const ctx = $derived<ViewContext>({
		now: up.length ? secondNow() : Date.now(),
		nameOf,
		muted: snap?.muted ?? false,
		heldSince: ui.heldSince,
		recoveringSince: ui.recoveringSince,
		recordingSince: ui.recordingSince
	});

	const currentMove = $derived(current ? moveAway(caller.moveOf(current), caller.deviceId) : null);
	const movedTo = $derived(
		currentMove && !currentMove.take && currentMove.state === 'moved'
			? moveTargetName(currentMove, (id) => caller.deviceName(id))
			: null
	);
	const moveNote = $derived(movedTo ? null : moveStatus(currentMove, (id) => caller.deviceName(id)));
	const moveBusy = $derived(currentMove?.take === false && currentMove.state === 'ringing');

	// A call the phone system knows as a fax (kind fax, call.fax) is drawn as one:
	// the box, the direction, the page; Take as fax is for answered voice calls from outside
	const fromOutside = $derived(
		!!current &&
			!!current.remote.number &&
			!caller.colleagues.some((x) => sameNumber(x.number, current.remote.number))
	);
	const ownCall = $derived(current ? caller.ownCallOf(current) : null);

	// Video between two web devices (#396): the server says when the call
	// may carry it; the camera goes on only by the person's click
	let cameraBusy = $state(false);
	const video = $derived.by((): VideoView | null => {
		if (!current || current.state !== 'active' || !ownCall?.video) return null;
		const v = caller.phone?.phone.videoOf(current.id) ?? { own: null, far: null };
		return { on: current.camera, busy: cameraBusy, own: v.own, far: current.far_video ? v.far : null };
	});
	// The call left the two web devices (a transfer to a desk phone, a
	// third party, a queue): the camera goes off and the call stays
	$effect(() => {
		if (current?.camera && ownCall && !ownCall.video) caller.phone?.phone.turnOffCamera(current.id);
	});

	async function toggleCamera() {
		if (!current || cameraBusy) return;
		cameraBusy = true;
		try {
			if (current.camera) caller.phone?.phone.turnOffCamera(current.id);
			else await caller.phone?.phone.turnOnCamera(current.id);
		} catch (err) {
			ui.say(ui.errorText(err));
		} finally {
			cameraBusy = false;
		}
	}
	// The number the outside call really shows, once its line took it: the
	// routing may use another line than the chosen number's (#402)
	const shown = $derived(
		(caller.callerIds?.items.length ?? 0) > 1 && ownCall?.shown_number && ownCall.shown_number !== 'anonymous'
			? ownCall.shown_number
			: ''
	);
	const faxView = $derived(
		faxCallView(ownCall, (id) => {
			const box = callerFax.boxes.find((b) => b.id === id);
			return box ? callerFax.boxName(box) : '';
		})
	);
	let takingFax = $state(false);

	async function takeFax() {
		if (!current) return;
		takingFax = true;
		try {
			await caller.takeAsFax(current);
			ui.say(t('caller.call.fax_taken'));
		} catch (err) {
			ui.say(ui.errorText(err));
		} finally {
			takingFax = false;
		}
	}

	// A door station (#1197): the server says whether this person may open
	// it; after an opening the key rests as long as the server does
	let doorState = $state<{ call: string; state: DoorView['state'] }>({ call: '', state: 'shut' });
	function doorOf(own: OwnCall | null): DoorView | null {
		if (!own?.door) return null;
		return {
			call: own.id,
			name: own.door.name,
			canOpen: own.door.can_open,
			camera: own.door.camera,
			state: doorState.call === own.id ? doorState.state : 'shut'
		};
	}
	const door = $derived(doorOf(ownCall));
	async function open(call: string) {
		doorState = { call, state: 'opening' };
		try {
			await openDoor(call);
			doorState = { call, state: 'opened' };
			setTimeout(() => {
				if (doorState.call === call) doorState = { call, state: 'shut' };
			}, 3200);
		} catch (err) {
			doorState = { call, state: 'shut' };
			ui.say(ui.errorText(err));
		}
	}

	const features = $derived<CallFeatures>({
		takeFax: !!current?.answered_at && fromOutside && callerFax.hasOwnBox && !faxView,
		record: caller.profile?.features.record ?? false,
		join: caller.profile?.features.merge ?? false,
		move: caller.profile?.features.move ?? false,
		mini: mini.kind !== null && !mini.open,
		tips: viewport.layout !== 'phone',
		keypad: viewport.layout === 'phone'
	});

	const transferring = $derived(
		!!ui.consult &&
			!!current &&
			!!other &&
			ui.consult.consult === current.id &&
			ui.consult.original === other.id
	);

	const canVoicemail = $derived(caller.demoIncoming || Boolean(caller.profile?.features.voicemail));

	let replyReady = $state(false);
	let replyCheck = 0;
	$effect(() => {
		const c = ringing[0] ?? null;
		const check = ++replyCheck;
		if (!c) {
			replyReady = false;
			return;
		}
		if (caller.demoIncoming) {
			replyReady = true;
			return;
		}
		if (!caller.profile?.features.reply) {
			replyReady = false;
			return;
		}
		const num = c.remote.number;
		const colleague = num ? caller.colleagues.find((x) => sameNumber(x.number, num)) : undefined;
		if (colleague) {
			replyReady = false;
			void findChatPeer(colleague.number).then((peer) => {
				if (check === replyCheck) replyReady = peer !== null;
			});
			return;
		}
		replyReady = Boolean(num && num.toLowerCase() !== 'anonymous' && caller.hasSMS);
	});

	// An emergency call that went out without the microphone (P84)
	let micBusy = $state(false);
	async function turnOnMicrophone(id: string) {
		micBusy = true;
		try {
			await phone?.phone.turnOnMicrophone(id);
		} catch (err) {
			// Blocked, no microphone or in use by another program
			ui.say(ui.errorText(err));
		} finally {
			micBusy = false;
		}
	}

	/** The caller somebody adds to the contacts; kept while the call goes on or ends */
	let adding = $state.raw<{ number: string; name: string } | null>(null);
	let addAnchor = $state<HTMLElement | null>(null);
	let addOpen = $state(false);

	function added(text: string) {
		ui.say(text);
		if (adding) void caller.lookupAgain(adding.number);
	}
</script>

{#if current}
	{@const waitingCall = ringing[0]}
	<CallPanel
		call={{
			...callView(named(current), ctx),
			movedTo,
			fax: faxView,
			shown,
			...(conference
				? { name: conferenceName(conference.parties, (n, f) => caller.nameOf(n, f)), meta: '' }
				: {})
		}}
		{features}
		{column}
		here={viewport.layout === 'phone' ? 'phone' : 'computer'}
		parked={other ? parkedView(named(other), ctx) : null}
		{transferring}
		contact={contactOf(caller.names[current.remote.number])}
		waiting={waitingCall
			? ringingView(named(waitingCall), nameOf, caller.ringingOwnCall(waitingCall)?.called ?? null)
			: null}
		{moveBusy}
		{moveNote}
		microphone={{
			...microphoneView(current),
			turnOn: () => void turnOnMicrophone(current.id),
			busy: micBusy
		}}
		{video}
		{door}
		on={{
			mute: () => ui.toggleMute(),
			camera: () => void toggleCamera(),
			hold: () => ui.toggleHold(current),
			keypad: (a) => ui.openSheet('keypad', a),
			audio: (a) => ui.openSheet('audio', a),
			transfer: (a) => ui.openSheet('transfer', a),
			add: (a) => ui.openSheet('add', a),
			record: () => void ui.toggleRecord(current),
			hangup: () => ui.hangup(current),
			swap: () => other && ui.swap(other),
			join: () => other && void ui.join(other, current),
			completeTransfer: () => void ui.completeTransfer(),
			answerWaiting: () => waitingCall && void ui.answer(waitingCall),
			declineWaiting: () => waitingCall && ui.decline(waitingCall),
			move: (a) => ui.openSheet('move', a),
			moveBack: () => currentMove && void ui.takeHere(currentMove.call_id, movedTo ?? ''),
			mini: () => void mini.show(),
			takeFax: () => void takeFax(),
			openDoor: () => door && void open(door.call),
			addContact:
				!conference && !faxView && isUnknown(caller.names[current.remote.number], current.remote.number)
					? (a) => {
							adding = { number: current.remote.number, name: current.remote.name };
							addAnchor = a;
							addOpen = true;
						}
					: undefined
		}}
		{takingFax}
	/>
{:else}
	{#each ringing.slice(0, 1) as call (call.id)}
		<IncomingPanel
			call={ringingView(named(call), nameOf, caller.ringingOwnCall(call)?.called ?? null)}
			panel={column}
			door={doorOf(caller.ringingOwnCall(call))}
			onanswer={() => void ui.answer(call)}
			ondecline={() => ui.decline(call)}
			onvoicemail={canVoicemail ? () => void ui.sendToVoicemail(call) : undefined}
			onreply={replyReady ? (a) => ui.openReply(call, a) : undefined}
		/>
	{/each}
	{#if column && children}{@render children()}{/if}
{/if}

{#if adding}
	<ContactSheet
		bind:open={addOpen}
		scope="personal"
		chooseScope={can('phonebook.edit')}
		initial={prefillContact(adding.name === adding.number ? '' : adding.name, adding.number)}
		anchor={addAnchor}
		onsaved={(e) => added(t('webcaller.contacts.added', { name: e.display_name }))}
		onadded={(c) =>
			added(t('webcaller.contacts.added_at', { name: c.name || c.company, provider: c.provider_name }))}
	/>
{/if}
