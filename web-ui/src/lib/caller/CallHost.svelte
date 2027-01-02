<!--
  Every call of the person, wired to the softphone. It draws two things
  into the layout's grid: the rows under the field (the running call as
  its bar, a call that rings during it, one on hold, one on another device,
  parked ones), and over the page the running call large, or a call that
  rings while no other one is up. The page behind stays mounted and is only
  covered, so nothing somebody typed is lost; a call that rings while they
  type is a row, so it does not even cover it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { formatClock, formatPhone } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { link } from '#lib/nav.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { contactOf, isUnknown } from '#lib/webcaller/contact.ts';
	import { sameNumber } from '#lib/softphone/owncalls.ts';
	import CallBar from './CallBar.svelte';
	import CallRow from './CallRow.svelte';
	import { findChatPeer } from './chat-peer.ts';
	import EmergencyQuestion from './EmergencyQuestion.svelte';
	import { callerFax } from './fax.svelte.ts';
	import CallPanel from './CallPanel.svelte';
	import IncomingPanel from './IncomingPanel.svelte';
	import { isEmergency } from './emergency-call.ts';
	import { microphoneView } from './microphone.ts';
	import { parked } from './parked.svelte.ts';
	import { numberParty } from './party.ts';
	import Pill from './Pill.svelte';
	import { placeOf } from './places.ts';
	import { mini } from './mini.svelte.ts';
	import { secondNow } from './tick.svelte.ts';
	import { CALL_LABEL } from '#lib/softphone/labels.ts';
	import { SoftphoneError, type CallSnapshot } from '#lib/softphone/types.ts';
	import { openDoor } from '#lib/api/doors.ts';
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

	const onPhone = $derived(viewport.layout === 'phone');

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
	const others = $derived(up.filter((c) => c.id !== current?.id));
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

	const currentFar = $derived(current ? named(current).remote : null);

	// A call the phone system knows as a fax (kind fax, call.fax) is drawn as one:
	// the box, the direction, the page; Take as fax is for answered voice calls from outside
	const fromOutside = $derived(
		!!currentFar?.number && !caller.colleagues.some((x) => sameNumber(x.number, currentFar.number))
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

	/** Why a call did not come back: this page could not answer it, or the server says no more */
	function lostWhy(err: unknown): string {
		return err instanceof SoftphoneError ? ui.errorText(err) : t('caller.lost.failed');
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
		takeFax:
			!!current?.answered_at && fromOutside && !isEmergency(current) && callerFax.hasOwnBox && !faxView,
		record: caller.profile?.features.record ?? false,
		join: caller.profile?.features.merge ?? false,
		move: caller.profile?.features.move ?? false,
		mini: mini.kind !== null && !mini.open && !onPhone,
		tips: !onPhone,
		keypad: true
	});

	const canCompleteTransfer = (o: CallSnapshot) =>
		!!ui.consult &&
		!!current &&
		!isEmergency(current) &&
		!isEmergency(o) &&
		((ui.consult.consult === current.id && ui.consult.original === o.id) ||
			(ui.consult.original === current.id && ui.consult.consult === o.id));
	/** The emergency call keeps its place in the bar; the call beside it has its actions in its row */
	const besideEmergency = $derived(!!current && isEmergency(current) && current.state !== 'held');
	const JOINABLE = new Set(['active', 'held', 'remote_held']);
	const canJoin = (o: CallSnapshot) =>
		features.join &&
		!!current &&
		!movedTo &&
		!faxView &&
		JOINABLE.has(current.state) &&
		JOINABLE.has(o.state) &&
		caller.ownCallOf(o)?.kind !== 'fax';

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

	/** Nobody knows the number: their page opens with the contact to fill in */
	function addContact(call: CallSnapshot) {
		const far = named(call).remote;
		const label = caller.nameOf(far.number, far.name === far.number ? '' : far.name);
		ui.large = false;
		ui.open(numberParty(far.number, label), true);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/recent'));
	}

	/** The page of the other side, over whatever list is shown; the settings and a phone's keypad have none */
	const canOpenPerson = $derived(
		!!current && !!currentFar?.number && !conference && !movedTo && !isEmergency(current)
	);
	function openPerson() {
		if (!current) return;
		const far = named(current).remote;
		ui.large = false;
		ui.open(numberParty(far.number, caller.nameOf(far.number, far.name)));
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (!['calls', 'people', 'chat', 'voicemail', 'fax'].includes(here)) void goto(link('/phone/recent'));
	}
	const here = $derived(placeOf(page.url.pathname.replace(/\/$/, ''), viewport.layout));
	const microphone = $derived(
		current && {
			...microphoneView(current),
			turnOn: () => void ui.turnOnMicrophone(current.id),
			busy: ui.micBusy
		}
	);

	// A new call starts as its bar, on a phone over the screen, unless it was
	// answered from the row while the person typed
	const inCall = $derived(!!current);
	$effect(() => {
		if (inCall)
			untrack(() => {
				if (onPhone && !ui.quietRing) ui.large = true;
			});
	});
	// What the bar has no room for opens the call large, once: an emergency
	// service that can't hear the person, a door's camera, a picture from the far side
	const needsRoom = $derived(
		!current
			? ''
			: microphoneView(current).missing || microphoneView(current).off
				? 'mic' + current.id
				: door?.camera
					? 'door' + current.id
					: video?.far
						? 'video' + current.id
						: ''
	);
	$effect(() => {
		if (needsRoom) untrack(() => (ui.large = true));
	});

	const ring = $derived(ringing[0] ?? null);
	const ringView = $derived(
		ring ? ringingView(named(ring), nameOf, caller.ringingOwnCall(ring)?.called ?? null) : null
	);
	/** The call that rings fills the page */
	const ringLarge = $derived(!!ring && !current && !ui.quietRing);
	/** Calls on other devices of the person */
	const elsewhere = $derived(caller.profile?.features.move ? caller.own.elsewhere : []);
	const registered = $derived(snap?.registration === 'registered');
	const view = $derived(
		current
			? {
					...callView(named(current), ctx),
					emergency: isEmergency(current),
					movedTo,
					fax: faxView,
					shown,
					...(conference
						? { name: conferenceName(conference.parties, (n, f) => caller.nameOf(n, f)), meta: '' }
						: {})
				}
			: null
	);
	const waitedFor = (at: string) =>
		formatClock(Math.max(0, Math.floor((secondNow() - Date.parse(at)) / 1000)), { pad: true });
</script>

<div class="np-calls">
	{#each caller.own.lost as oc (oc.id)}
		{@const mv = caller.own.moves[oc.id] ?? null}
		{@const coming = !!ui.taking[oc.id] || mv?.state === 'ringing'}
		{@const err = coming
			? ''
			: (ui.takeErrors[oc.id] ?? (mv?.state === 'failed' ? lostWhy(caller.own.why[oc.id]) : ''))}
		<CallRow
			label={t('caller.lost.label')}
			title={oc.emergency
				? t('caller.lost.emergency')
				: caller.nameOf(oc.remote.extension || oc.remote.number, oc.remote.name) ||
					oc.remote.extension ||
					formatPhone(oc.remote.number) ||
					t('webcaller.history.hidden_number')}
			detail={coming || err ? '' : t('caller.lost.label')}
			glyph="call"
			status={err || (coming ? t('caller.lost.coming') : '')}
			error={!!err}
		>
			<Pill
				tone="lime"
				glyph="call"
				label={t('caller.lost.back')}
				disabled={coming}
				onclick={() => void ui.backTo(oc.id)}
			/>
		</CallRow>
	{/each}
	{#if current && view && !ui.large}
		<CallBar
			call={view}
			{features}
			two={others.length > 0}
			phone={onPhone}
			note={moveNote}
			{microphone}
			on={{
				mute: () => ui.toggleMute(current),
				hold: () => ui.toggleHold(current),
				keypad: (a) => ui.openSheet('keypad', a),
				transfer: (a) => ui.openSheet('transfer', a),
				large: () => (ui.large = true),
				person: canOpenPerson ? openPerson : undefined,
				hangup: () => ui.hangup(current)
			}}
		/>
	{/if}
	{#if ui.question}{#key ui.question}<EmergencyQuestion />{/key}{/if}
	{#if ring && ringView && !ringLarge}
		<CallRow
			label={current
				? t('caller.call.second_call')
				: t('webcaller.incoming.announce', { name: ringView.name })}
			title={ringView.name}
			detail={joinParts([ringView.line || t('webcaller.history.incoming'), ringView.detail].filter(Boolean))}
			number={ringView.number}
			onopen={current ? undefined : () => (ui.quietRing = false)}
		>
			<Pill
				tone="lime"
				glyph="call"
				label={current && !isEmergency(current)
					? t('caller.call.hold_and_answer')
					: t('webcaller.incoming.answer')}
				onclick={() => void ui.answer(ring)}
			/>
			<Pill
				tone="plain"
				glyph="end"
				label={t('webcaller.incoming.decline')}
				onclick={() => ui.decline(ring)}
			/>
			{#if canVoicemail}<Pill
					tone="plain"
					glyph="voicemail"
					label={t('caller.tabs.voicemail')}
					onclick={() => void ui.sendToVoicemail(ring)}
				/>{/if}
		</CallRow>
	{/if}
	{#each others as other (other.id)}
		{@const held = parkedView(named(other), ctx)}
		<CallRow
			label={t('caller.call.label', { name: held.name })}
			title={held.name}
			detail={other.state === 'held'
				? t('caller.call.on_hold', { time: formatClock(held.heldSeconds, { pad: true }) })
				: t(CALL_LABEL[other.state].key)}
			number={other.remote.number}
			apart={(!!current && isEmergency(current)) || isEmergency(other)}
		>
			{#if canCompleteTransfer(other)}<Pill
					tone="plain"
					glyph="transfer"
					label={t('caller.call.transfer')}
					onclick={() => void ui.completeTransfer()}
				/>{/if}
			{#if besideEmergency && !isEmergency(other)}
				{#if other.state === 'active' || other.state === 'remote_held'}<Pill
						tone="plain"
						glyph={other.muted ? 'mic_off' : 'mic'}
						label={t('caller.call.mute')}
						pressed={other.muted}
						onclick={() => ui.toggleMute(other)}
					/>{/if}
				{#if other.state !== 'dialing' && other.state !== 'ringing_out'}<Pill
						tone="plain"
						glyph={other.state === 'held' ? 'play' : 'pause'}
						label={t(other.state === 'held' ? 'caller.call.resume' : 'caller.call.hold')}
						onclick={() => ui.toggleHold(other)}
					/>{/if}
				<Pill tone="plain" glyph="end" label={t('caller.call.hangup')} onclick={() => ui.hangup(other)} />
			{:else}
				<Pill tone="plain" glyph="swap" label={t('caller.call.swap')} onclick={() => ui.swap(other)} />
			{/if}
			{#if canJoin(other) && current}<Pill
					tone="plain"
					glyph="merge"
					label={t('caller.call.join')}
					onclick={() => void ui.join(other, current)}
				/>{/if}
		</CallRow>
	{/each}
	{#each elsewhere as oc (oc.id)}
		{@const device = oc.device_name || oc.device_id}
		{@const mv = caller.own.moves[oc.id] ?? null}
		{@const taking = mv?.take === true && mv.state === 'ringing'}
		{@const failed = mv?.take === true && mv.state === 'failed'}
		{@const err = ui.takeErrors[oc.id] ?? ''}
		{@const heading = t('caller.move.on_device', { device })}
		<CallRow
			label={heading}
			title={caller.nameOf(oc.remote.extension || oc.remote.number, oc.remote.name) ||
				oc.remote.extension ||
				formatPhone(oc.remote.number)}
			detail={heading}
			glyph="deskphone"
			status={err ||
				(taking
					? t('webcaller.elsewhere.taking')
					: failed
						? t('webcaller.elsewhere.take_failed', { device })
						: '')}
			error={!!err || failed}
		>
			<Pill
				tone="plain"
				glyph="call"
				label={t('caller.move.take_here')}
				disabled={taking || !!ui.taking[oc.id] || !registered}
				onclick={() => void ui.takeHere(oc.id, device)}
			/>
		</CallRow>
	{/each}
	{#each parked.items as p (p.call_id)}
		{@const who =
			caller.nameOf(p.party.extension || p.party.number, p.party.name) ||
			formatPhone(p.party.extension || p.party.number) ||
			t('webcaller.history.hidden_number')}
		{@const where = t('caller.park.on_slot', {
			slot: parked.slotOf(p),
			name: p.parker.name || p.parker.extension || p.parker.number
		})}
		<CallRow label={where} title={who} detail={joinParts([where, waitedFor(p.parked_at)])} glyph="pause">
			<Pill
				tone="plain"
				glyph="call"
				label={t('caller.park.take')}
				disabled={parked.taking === p.call_id || !registered}
				onclick={() => void parked.take(p).catch((err: unknown) => ui.say(ui.errorText(err)))}
			/>
		</CallRow>
	{/each}
</div>

{#if current && view && ui.large}
	<div class="np-large">
		<CallPanel
			call={view}
			{features}
			here={onPhone ? 'phone' : 'computer'}
			two={others.length > 0}
			onshrink={() => (ui.large = false)}
			contact={currentFar ? contactOf(caller.names[currentFar.number]) : null}
			{moveBusy}
			{moveNote}
			{microphone}
			{video}
			{door}
			on={{
				mute: () => ui.toggleMute(current),
				camera: () => void toggleCamera(),
				hold: () => ui.toggleHold(current),
				keypad: (a) => ui.openSheet('keypad', a),
				audio: (a) => ui.openSheet('audio', a),
				transfer: (a) => ui.openSheet('transfer', a),
				add: (a) => ui.openSheet('add', a),
				record: () => void ui.toggleRecord(current),
				hangup: () => ui.hangup(current),
				person: canOpenPerson ? openPerson : undefined,
				move: (a) => ui.openSheet('move', a),
				moveBack: () => currentMove && void ui.takeHere(currentMove.call_id, movedTo ?? ''),
				mini: () => void mini.show(),
				takeFax: () => void takeFax(),
				openDoor: () => door && void open(door.call),
				addContact:
					!conference &&
					!faxView &&
					currentFar &&
					isUnknown(caller.names[currentFar.number], currentFar.number)
						? () => addContact(current)
						: undefined
			}}
			{takingFax}
		/>
	</div>
{:else if ring && ringView && ringLarge}
	{#key ring.id}
		<div class="np-large">
			<IncomingPanel
				call={ringView}
				door={doorOf(caller.ringingOwnCall(ring))}
				onanswer={() => void ui.answer(ring)}
				ondecline={() => ui.decline(ring)}
				onvoicemail={canVoicemail ? () => void ui.sendToVoicemail(ring) : undefined}
				onreply={replyReady ? (a) => ui.openReply(ring, a) : undefined}
			/>
		</div>
	{/key}
{/if}

<style>
	.np-calls {
		grid-area: calls;
		min-width: 0;
		max-height: 60vh;
		overflow-y: auto;
	}
	/* Over the page, which stays as it was behind it */
	.np-large {
		grid-area: page;
		z-index: 2;
		min-height: 0;
		overflow: auto;
		background: var(--np-bg);
		scrollbar-width: thin;
	}
	@media (max-width: 719px) {
		/* A phone's screen is the call's: the field and the bar at the bottom are gone meanwhile (the layout) */
		.np-large {
			grid-row: page-start / bar-end;
		}
	}
</style>
