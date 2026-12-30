<!--
  The caller's sheets, one at a time (ui.sheet): the person's own (status,
  account, help, sign out), the rest of the menu on a phone, the phone
  system, audio devices, the keypad of a call, transfer and add a person. Each is
  the one Sheet: a bottom sheet on the phone, a popover next to its
  control elsewhere. Every action says near the call or the pad whether it
  worked (ui.say).
-->
<script lang="ts">
	import { STATUSES } from '#lib/api/forwarding.ts';
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { goto } from '$app/navigation';
	import { link } from '#lib/nav.ts';
	import { signOut } from '#lib/shell/sign-out.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import AudioDevices from './AudioDevices.svelte';
	import Btn from './Btn.svelte';
	import ForwardRows from './ForwardRows.svelte';
	import Keypad from './Keypad.svelte';
	import LineRow from './LineRow.svelte';
	import { areaLinks, arrive, leavesCall, menuPlaces, placeCount } from './menu.svelte.ts';
	import { mini } from './mini.svelte.ts';
	import MoveCallSheet from './MoveCallSheet.svelte';
	import Option from './Option.svelte';
	import { statusMark } from './people.ts';
	import PickTarget, { type Target } from './PickTarget.svelte';
	import PresenceMark from './PresenceMark.svelte';
	import Rows from './Rows.svelte';
	import Sheet from './Sheet.svelte';
	import { myStatus } from './status.svelte.ts';
	import { ui } from './ui.svelte.ts';
	import { MOVE_MOBILE_ID, moveDevices } from './views.ts';
	import { viewport } from './viewport.svelte.ts';

	let { onhelp }: { onhelp: () => void } = $props();

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const kind = $derived(ui.sheet?.kind ?? null);
	const call = $derived(ui.currentCall());
	// A sheet acts on the call it was opened for, never on one that came in its place
	$effect(() => {
		if (ui.sheet?.call && ui.sheet.call !== call?.id) ui.closeSheet();
	});
	const callName = $derived(
		call ? caller.nameOf(call.remote.number, call.remote.name) || formatPhone(call.remote.number) : ''
	);

	let target = $state.raw<Target | null>(null);
	let moveTarget = $state<string | null>(null);
	let replyPick = $state('');
	let replyCustom = $state('');
	let replyBusy = $state(false);
	const moveList = $derived(moveDevices(caller.myDevices, snap?.device_id ?? null, caller.hasMobile));
	const hasMoveTarget = $derived(moveList.some((d) => !d.current));
	const replyCall = $derived(ui.replyTarget);
	const replyName = $derived(
		replyCall
			? caller.nameOf(replyCall.remote.number, replyCall.remote.name) || formatPhone(replyCall.remote.number)
			: ''
	);
	const replyPresets = $derived([
		t('caller.incoming.reply_preset_1'),
		t('caller.incoming.reply_preset_2'),
		t('caller.incoming.reply_preset_3')
	]);
	const replyBody = $derived((replyCustom.trim() || replyPick).trim());
	$effect(() => {
		void kind;
		void replyCall?.id;
		target = null;
		moveTarget = null;
		replyPick = '';
		replyCustom = '';
		replyBusy = false;
	});

	async function sendReply() {
		const c = replyCall;
		const body = replyBody;
		if (!c || !body || replyBusy) return;
		replyBusy = true;
		try {
			await ui.replyToCall(c, body);
		} finally {
			replyBusy = false;
		}
	}

	const TITLE: Record<string, string> = {
		more: 'phone.more',
		system: 'caller.system.title',
		audio: 'caller.call.audio',
		keypad: 'caller.call.keypad',
		add: 'caller.add.title',
		move: 'caller.move.title'
	};
	const title = $derived(
		kind === 'transfer'
			? t('webcaller.transfer.title', { name: callName })
			: kind === 'reply'
				? t('caller.incoming.reply_title', { name: replyName })
				: kind === 'me'
					? session.raw?.user.display_name || (session.raw?.user.username ?? '')
					: kind
						? t(TITLE[kind] ?? '')
						: ''
	);

	async function chooseStatus(s: (typeof STATUSES)[number]) {
		const ext = caller.profile?.extension;
		if (!ext) return;
		ui.say(await myStatus.choose(ext.id, s));
	}

	/** A page outside the caller: it would end a running call, so then it opens in a window of its own */
	function leave(href: string) {
		ui.closeSheet();
		if (leavesCall()) window.open(link(href), '_blank', 'noopener');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		else void goto(link(href));
	}
	function show(href: string) {
		ui.closeSheet();
		arrive();
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(href));
	}
	const systems = $derived(desktopSystems.list.length > 1 || desktopSystems.canManage);

	/** Where a running call's keys begin and end, and where Hang up does: the list of devices leaves them free */
	function hangupAndKeys(): { top: number; right: number; bottom: number } | null {
		const call = ui.sheet?.anchor?.closest('.np-call');
		// What is seen of the keys: their cells are wider
		const keys = [...(call?.querySelectorAll('.controls .face, .controls .label') ?? [])].map((k) =>
			k.getBoundingClientRect()
		);
		const hangup = call?.querySelector('.np-hangup')?.getBoundingClientRect();
		if (!keys.length || !hangup) return null;
		return {
			top: Math.min(...keys.map((k) => k.top)),
			right: Math.max(hangup.right, ...keys.map((k) => k.right)),
			bottom: hangup.top
		};
	}
</script>

{#snippet done()}
	<Btn variant="primary" onclick={() => ui.closeSheet()}>{t('caller.done')}</Btn>
{/snippet}

<Sheet
	open={kind !== null}
	{title}
	kind={kind ?? undefined}
	mode={kind === 'audio' ? 'popover' : viewport.sheetMode}
	clear={kind === 'audio' ? hangupAndKeys : undefined}
	after={() => ui.sheet?.anchor?.closest('.np-call')?.querySelector<HTMLElement>('.np-hangup')}
	anchor={ui.sheet?.anchor ?? null}
	onclose={() => ui.closeSheet()}
	foot={kind === 'transfer' || kind === 'add'
		? targetFoot
		: kind === 'move'
			? moveFoot
			: kind === 'reply'
				? replyFoot
				: kind === 'audio'
					? undefined
					: done}
>
	{#if kind === 'more'}
		<!-- What the bar of a phone has no room for -->
		{#each menuPlaces().filter((p) => p.id === 'voicemail' || p.id === 'fax') as p (p.id)}
			{@const n = placeCount(p.id, 'dial').count}
			<LineRow
				label={t(p.key)}
				glyph={p.glyph}
				count={n ? formatNumber(n) : ''}
				onclick={() => show(p.href)}
			/>
		{/each}
		{#each areaLinks() as a (a.area.id)}
			<LineRow label={a.area.text} glyph={a.glyph} onclick={() => leave(a.area.href)} />
		{/each}
		<LineRow label={t('caller.settings.title')} glyph="settings" onclick={() => show('/phone/settings')} />
		{#if systems}
			<LineRow
				label={desktopSystems.active?.name || session.appName}
				glyph="system"
				haspopup
				onclick={() => ui.openSheet('system', null)}
			/>
		{/if}
		<LineRow
			label={session.raw?.user.display_name || (session.raw?.user.username ?? '')}
			glyph="person"
			note={caller.profile?.features.status && myStatus.current ? myStatus.word(myStatus.current.status) : ''}
			haspopup
			onclick={() => ui.openSheet('me', null)}
		/>
	{:else if kind === 'me'}
		{#if myStatus.current && caller.profile?.features.status}
			{@const now = myStatus.current.status}
			<Rows role="radiogroup" name={t('caller.status.title')}>
				{#each STATUSES as s (s)}
					<Option title={myStatus.word(s)} checked={now === s} onpick={() => void chooseStatus(s)}>
						{#snippet start()}<PresenceMark mark={statusMark(s)} />{/snippet}
					</Option>
				{/each}
			</Rows>
			<ForwardRows />
		{/if}
		<div>
			{#if mini.kind && !mini.open && viewport.layout !== 'phone'}
				<!-- The pop-out phone (#402): a small window on top with the dial pad and the call -->
				<LineRow
					label={t('caller.mini.popout')}
					glyph="mini"
					onclick={() => {
						ui.closeSheet();
						void mini.show({ dialer: true });
					}}
				/>
			{/if}
			<LineRow label={t('account.title')} glyph="person" onclick={() => leave('/account')} />
			<LineRow
				label={t('nav.help')}
				glyph="help"
				onclick={() => {
					ui.closeSheet();
					onhelp();
				}}
			/>
			<LineRow
				label={t('user_menu.sign_out')}
				glyph="sign_out"
				onclick={() => {
					ui.closeSheet();
					void signOut();
				}}
			/>
		</div>
	{:else if kind === 'system'}
		{@const activeDetail = caller.profile?.extension
			? t('caller.system.detail', {
					name: session.raw?.user.display_name ?? '',
					number: caller.profile.extension.number
				})
			: ''}
		<Rows role="radiogroup" name={t('caller.system.title')}>
			{#if desktopSystems.list.length > 0}
				{#each desktopSystems.list as s (s.id)}
					<Option
						title={s.name}
						detail={s.active ? activeDetail : desktopSystems.detail(s)}
						checked={s.active}
						onpick={() => {
							ui.closeSheet();
							if (!s.active) void desktopSystems.switchTo(s.id);
						}}
					/>
				{/each}
			{:else}
				<Option title={session.appName} detail={activeDetail} checked onpick={() => ui.closeSheet()} />
			{/if}
		</Rows>
		{#if desktopSystems.canManage}
			<LineRow
				label={t('caller.system.manage')}
				glyph="settings"
				onclick={() => {
					ui.closeSheet();
					desktopSystems.manage();
				}}
			/>
		{/if}
	{:else if kind === 'audio' && snap && phone}
		<AudioDevices
			microphones={snap.microphones}
			speakers={snap.can_choose_speaker ? snap.speakers : null}
			microphone={snap.microphone_id}
			opening={snap.microphone_opening}
			speaker={snap.speaker_id}
			onmicrophone={(id) => void phone.phone.selectMicrophone(id).catch((err) => ui.say(ui.errorText(err)))}
			onspeaker={(id) => void phone.phone.selectSpeaker(id)}
		/>
		<div class="noise">
			<LineRow
				label={t('caller.call.noise')}
				checked={snap.noise_suppression}
				onclick={() =>
					void caller.setNoiseSuppression(!snap.noise_suppression).catch((err) => ui.say(ui.errorText(err)))}
			/>
		</div>
	{:else if kind === 'keypad'}
		<output class="readout" aria-label={t('caller.dial.tones_sent')}>{ui.dtmf}</output>
		<Keypad label={t('caller.dial.keys')} small pressed={ui.pressed} onkey={(k) => ui.tone(k)} />
	{:else if kind === 'transfer' || kind === 'add'}
		<PickTarget
			colleagues={caller.others}
			picked={target}
			callBack={!!call && !!caller.ownCallOf(call)?.may_be_callback}
			onpick={(x) => (target = x)}
		/>
	{:else if kind === 'move'}
		{#if !hasMoveTarget}
			<p class="quiet">{t('webcaller.move.none')}</p>
		{/if}
		{#if moveList.length > 0}
			<MoveCallSheet devices={moveList} picked={moveTarget} onpick={(id) => (moveTarget = id)} />
		{/if}
	{:else if kind === 'reply'}
		<Rows role="radiogroup" name={t('caller.incoming.reply_group')}>
			{#each replyPresets as preset (preset)}
				<Option
					title={preset}
					checked={replyPick === preset && replyCustom.trim() === ''}
					onpick={() => {
						replyPick = preset;
						replyCustom = '';
					}}
				/>
			{/each}
		</Rows>
		<label class="reply-field">
			<input
				type="text"
				bind:value={replyCustom}
				oninput={() => {
					if (replyCustom.trim()) replyPick = '';
				}}
				onkeydown={(e) => {
					if (e.key === 'Enter' && replyBody) {
						e.preventDefault();
						void sendReply();
					}
				}}
				placeholder={t('caller.incoming.reply_placeholder')}
				aria-label={t('caller.incoming.reply_custom_label')}
				maxlength="500"
				autocomplete="off"
			/>
		</label>
	{/if}
</Sheet>

{#snippet replyFoot()}
	<Btn variant="primary" disabled={!replyBody || !replyCall || replyBusy} onclick={() => void sendReply()}>
		{t('caller.incoming.reply_send')}
	</Btn>
{/snippet}

{#snippet moveFoot()}
	<Btn
		variant="primary"
		disabled={!moveTarget || !call}
		onclick={() => {
			const c = call;
			const id = moveTarget;
			ui.closeSheet();
			if (c && id) void ui.moveCall(c, id === MOVE_MOBILE_ID ? { to: 'mobile' } : { device_id: id });
		}}>{t('caller.move.title')}</Btn
	>
{/snippet}

{#snippet targetFoot()}
	{#if kind === 'transfer'}
		<Btn
			variant="plain"
			disabled={!call}
			onclick={() => {
				const c = call;
				ui.closeSheet();
				if (c) void ui.park(c);
			}}>{t('supervisor.live_park')}</Btn
		>
		<Btn
			variant="plain"
			disabled={!target}
			onclick={() => {
				if (call && target) ui.sendNow(call, target.number, target.name);
				ui.closeSheet();
			}}>{t('caller.transfer.send_now')}</Btn
		>
		<Btn
			variant="primary"
			disabled={!target || target.quiet}
			onclick={() => {
				const c = call;
				const to = target;
				ui.closeSheet();
				if (c && to) void ui.askFirst(c, to.number);
			}}>{t('webcaller.transfer.ask_first')}</Btn
		>
	{:else}
		<Btn
			variant="primary"
			disabled={!target}
			onclick={() => {
				const c = call;
				const to = target;
				ui.closeSheet();
				if (c && to?.quiet) void ui.addPerson(c, to.number, to.name);
				else if (to) void ui.dial(to.number);
			}}>{t('caller.add.add')}</Btn
		>
	{/if}
{/snippet}

<style>
	/* As the rows of devices above it */
	.noise :global(.np-line-row) {
		min-height: var(--np-touch);
		padding-inline: var(--np-space-1);
		font-size: var(--np-size-3);
		font-weight: 500;
	}
	.readout {
		min-height: var(--np-line-4);
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: 0.04em;
		text-align: center;
	}
	.quiet {
		margin: var(--np-space-2) 0;
		color: var(--np-ink-2);
	}
	.reply-field {
		display: block;
		padding: 4px;
		margin-top: var(--np-space-2);
	}
	.reply-field input {
		width: 100%;
		min-height: 44px;
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-m);
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
	}
	.reply-field input::placeholder {
		color: var(--np-ink-3);
	}
	.reply-field input:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
</style>
