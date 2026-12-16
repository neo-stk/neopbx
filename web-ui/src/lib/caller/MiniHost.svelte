<!--
  The mini window's content wired to the softphone: the current call or
  the call that rings, with M, H and Escape twice as in the main window.
  Drawn by mini.svelte.ts into the picture-in-picture or desktop window
  `win`; it closes that window when no call is left.
-->
<script lang="ts">
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { keyAction } from './keyboard.ts';
	import MiniCall from './MiniCall.svelte';
	import { mini } from './mini.svelte.ts';
	import { secondNow } from './tick.svelte.ts';
	import { ringingCalls, ui, upCalls } from './ui.svelte.ts';
	import { callView, faxCallView, parkedView, ringingView } from './views.ts';

	let { win }: { win: Window } = $props();

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const up = $derived(upCalls(snap));
	const ringing = $derived(ringingCalls(snap));
	const current = $derived(
		phone?.currentCall && up.some((c) => c.id === phone.currentCall?.id) ? phone.currentCall : (up[0] ?? null)
	);
	const other = $derived(up.find((c) => c.id !== current?.id) ?? null);
	const nameOf = (c: { remote: { number: string; name: string } }) =>
		caller.nameOf(c.remote.number, c.remote.name);
	const ctx = $derived({
		now: secondNow(),
		nameOf,
		muted: snap?.muted ?? false,
		heldSince: ui.heldSince,
		recoveringSince: ui.recoveringSince,
		recordingSince: ui.recordingSince
	});

	// A fax call has Hang up only, as on the call screen
	const faxView = $derived(faxCallView(current ? caller.ownCallOf(current) : null, () => ''));

	// The window goes once nothing is up or ringing any more
	$effect(() => {
		if (!up.length && !ringing.length) mini.hide();
	});

	$effect(() => {
		const onKey = (e: KeyboardEvent) => {
			const a = keyAction(
				{ key: e.key, ctrl: e.ctrlKey, meta: e.metaKey, alt: e.altKey },
				{
					desktop: false,
					layer: false,
					typing: false,
					onButton: false,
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
			if (a.do === 'mute') ui.toggleMute();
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

<MiniCall
	call={current ? { ...callView(current, ctx), fax: faxView } : null}
	ringing={ringing[0]
		? ringingView(ringing[0], nameOf, caller.ringingOwnCall(ringing[0])?.called ?? null)
		: null}
	parkedName={other ? parkedView(other, ctx).name : ''}
	on={{
		mute: () => ui.toggleMute(),
		hold: () => current && ui.toggleHold(current),
		hangup: () => current && ui.hangup(current),
		answer: () => ringing[0] && void ui.answer(ringing[0]),
		decline: () => ringing[0] && ui.decline(ringing[0])
	}}
/>
