<!--
  Settings of the web caller (/phone/settings, the gear), each applies
  right away: audio (speaker, microphone with its level, the ringing
  device, a test sound), the ring tone, the phone system, Your devices
  (the browsers and apps of the person, to rename and remove), setting up
  the phone app, the status and the forwarding rules, notifications and
  push for incoming calls when no tab is open, installing the app, the
  console, and for people with server.config the server's push settings.
  Two columns on the desktop.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import PhoneSetup from '#lib/app-sign-in/PhoneSetup.svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getWebCallerSettings,
		listPushSubscriptions,
		saveWebCallerSettings,
		subscribePush,
		testPush,
		unsubscribePush,
		type PushSubscription as PushSub,
		type WebCallerSettings
	} from '#lib/api/webcaller.ts';
	import Btn from '#lib/caller/Btn.svelte';
	import DeviceSelect from '#lib/caller/DeviceSelect.svelte';
	import FaxSettings from '#lib/caller/FaxSettings.svelte';
	import LevelMeter from '#lib/caller/LevelMeter.svelte';
	import LineRow from '#lib/caller/LineRow.svelte';
	import ListState from '#lib/caller/ListState.svelte';
	import Option from '#lib/caller/Option.svelte';
	import { statusMark } from '#lib/caller/people.ts';
	import PresenceMark from '#lib/caller/PresenceMark.svelte';
	import Rows from '#lib/caller/Rows.svelte';
	import { myStatus } from '#lib/caller/status.svelte.ts';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { formatRelative } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { defaultHref } from '#lib/shell/nav-model.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { browserMedia, RING_TONE_IDS } from '#lib/softphone/media.ts';
	import { can, session } from '#lib/state/session.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { setSmartPaste, smartPasteOn } from '#lib/caller/clipboard.ts';
	import { readPref, writePref } from '#lib/util/storage.ts';
	import { caller, CALLER_PREF } from '#lib/webcaller/caller.svelte.ts';
	import { install, promptInstall, registration } from '#lib/webcaller/install.svelte.ts';
	import { NOTIFY_PREF } from '#lib/webcaller/notify.ts';
	import OwnDevices from '#lib/webcaller/OwnDevices.svelte';
	import { browserLabel, enablePush, pushSupport } from '#lib/webcaller/push.ts';

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const activeSystemDetail = $derived(
		caller.profile?.extension
			? t('caller.system.detail', {
					name: session.raw?.user.display_name ?? '',
					number: caller.profile.extension.number
				})
			: ''
	);

	const RING_KEY: Record<string, string> = {
		chord: 'webcaller.settings.tone_chord',
		classic: 'webcaller.settings.tone_classic',
		bright: 'webcaller.settings.tone_bright',
		soft: 'webcaller.settings.tone_soft'
	};

	/** The id the server gave this browser's subscription, to remove it when push is switched off here */
	const PUSH_ID_PREF = 'neopbx_push_subscription';

	let testing: { stop(): void } | null = null;
	function playTone(kind: 'test' | 'ring', deviceId: string) {
		testing?.stop();
		const tone = browserMedia().tone(kind, deviceId);
		testing = tone;
		setTimeout(
			() => {
				tone.stop();
				if (testing === tone) testing = null;
			},
			kind === 'ring' ? 3000 : 2000
		);
	}
	$effect(() => () => testing?.stop());

	let ringTone = $state(readPref(CALLER_PREF.ringTone) ?? 'chord');

	/* Notifications */
	const supported = typeof window !== 'undefined' && typeof Notification !== 'undefined';
	let permission = $state<NotificationPermission>(supported ? Notification.permission : 'denied');
	let notifyInTab = $state(readPref(NOTIFY_PREF) !== 'off');
	let smartPaste = $state(smartPasteOn());

	async function askPermission() {
		if (!supported) return;
		permission = await Notification.requestPermission();
	}

	const support = $derived(
		typeof window === 'undefined'
			? 'unsupported'
			: pushSupport({
					hasServiceWorker: 'serviceWorker' in navigator,
					hasPushManager: 'PushManager' in window,
					hasNotification: supported,
					ios: /iPhone|iPad/.test(navigator.userAgent),
					standalone: install.installed
				})
	);

	let subs = $state.raw<PushSub[]>([]);
	let subsState = $state<'loading' | 'ready' | 'error'>('loading');
	let thisEndpoint = $state<string | null>(null);
	let pushBusy = $state(false);

	async function loadSubs() {
		try {
			subs = (await listPushSubscriptions()).items;
			subsState = 'ready';
		} catch {
			subsState = 'error';
		}
		try {
			const reg = await registration();
			thisEndpoint = (await reg?.pushManager?.getSubscription())?.endpoint ?? null;
		} catch {
			thisEndpoint = null;
		}
	}

	const pushOn = $derived(thisEndpoint !== null);

	async function togglePush(on: boolean) {
		pushBusy = true;
		try {
			if (on) {
				const reg = await registration();
				if (!reg) throw new Error('no service worker');
				const res = await enablePush(
					{
						permission: () => Notification.permission,
						requestPermission: () => Notification.requestPermission(),
						current: () => reg.pushManager.getSubscription(),
						subscribe: (key) =>
							reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key }),
						save: (input) => subscribePush(input),
						label: browserLabel(navigator.userAgent)
					},
					caller.profile?.push.public_key ?? ''
				);
				permission = Notification.permission;
				if (res.ok) {
					writePref(PUSH_ID_PREF, res.id);
					ui.say(t('webcaller.push.on'));
				} else {
					ui.say(
						t(
							res.reason === 'denied'
								? 'webcaller.push.denied'
								: res.reason === 'push_off'
									? 'webcaller.push.server_off'
									: res.reason === 'dismissed'
										? 'webcaller.push.dismissed'
										: 'webcaller.push.failed'
						)
					);
				}
			} else {
				const reg = await registration();
				const sub = await reg?.pushManager.getSubscription();
				await sub?.unsubscribe();
				// The server would forget it at its next push; remove it now when its id is known
				const id = readPref(PUSH_ID_PREF);
				if (id) await unsubscribePush(id).catch(() => undefined);
				writePref(PUSH_ID_PREF, null);
				ui.say(t('webcaller.push.off'));
			}
		} catch (err) {
			ui.say(err instanceof ApiError && err.message ? err.message : t('webcaller.push.failed'));
		} finally {
			pushBusy = false;
			await loadSubs();
		}
	}

	async function sendTest() {
		try {
			const r = await testPush();
			ui.say(r.sent > 0 ? t('webcaller.push.test_sent', { count: r.sent }) : t('webcaller.push.test_none'));
		} catch (err) {
			ui.say(err instanceof ApiError ? err.message : t('webcaller.push.failed'));
		}
		await loadSubs();
	}

	async function removeSub(s: PushSub) {
		const yes = await confirm({
			title: t('webcaller.push.remove_title', { name: s.label || s.service }),
			message: t('webcaller.push.remove_message'),
			confirmLabel: t('webcaller.push.remove'),
			danger: true
		});
		if (!yes) return;
		try {
			await unsubscribePush(s.id);
			ui.say(t('webcaller.push.removed', { name: s.label || s.service }));
		} catch (err) {
			ui.say(err instanceof ApiError ? err.message : t('webcaller.push.failed'));
		}
		await loadSubs();
	}

	/* Server push settings */
	let server = $state.raw<WebCallerSettings | null>(null);
	async function saveServer(patch: Partial<WebCallerSettings>) {
		try {
			// A browser session proves the password first (decision P26)
			server = await withStepUp(() => saveWebCallerSettings(patch));
			ui.say(t('webcaller.settings.saved'));
			void caller.loadProfile();
		} catch (err) {
			if (server) server = { ...server };
			if (err instanceof StepUpCancelled) return;
			ui.say(err instanceof ApiError ? err.message : t('webcaller.settings.save_failed'));
		}
	}

	onMount(() => {
		void loadSubs();
		if (can('server.config')) {
			getWebCallerSettings()
				.then((s) => (server = s))
				.catch(() => undefined);
		}
	});
</script>

<section class={['np-settings', viewport.layout === 'wide' && 'wide']}>
	<h1 class="title" tabindex="-1">{t('caller.settings.title')}</h1>
	<div class="columns">
		<div>
			<div class="group">
				<h2 class="label">{t('webcaller.settings.audio')}</h2>
				{#if snap && phone}
					{#if snap.can_choose_speaker}
						<DeviceSelect
							label={t('webcaller.settings.speaker')}
							devices={snap.speakers}
							value={snap.speaker_id}
							unnamed="webcaller.settings.speaker_n"
							onchange={(id) => void phone.phone.selectSpeaker(id)}
						/>
					{/if}
					<DeviceSelect
						label={t('webcaller.settings.microphone')}
						devices={snap.microphones}
						value={snap.microphone_id}
						unnamed="webcaller.settings.microphone_n"
						onchange={(id) => void phone.phone.selectMicrophone(id)}
					/>
					<LevelMeter deviceId={snap.microphone_id} />
					<div class="actions">
						<Btn glyph="audio" onclick={() => playTone('test', snap.speaker_id)}
							>{t('webcaller.settings.test_speaker')}</Btn
						>
					</div>
					{#if !snap.can_choose_speaker}<p class="quiet">{t('webcaller.settings.no_speaker_choice')}</p>{/if}
				{/if}
			</div>

			<div class="group">
				<h2 class="label">{t('caller.tabs.dial')}</h2>
				<LineRow
					label={t('mobile.settings.smart_paste')}
					glyph="paste"
					checked={smartPaste}
					onclick={() => {
						smartPaste = !smartPaste;
						setSmartPaste(smartPaste);
					}}
				/>
			</div>

			<div class="group">
				<h2 class="label">{t('webcaller.settings.ring_tone')}</h2>
				<DeviceSelect
					label={t('caller.settings.sound')}
					value={ringTone}
					options={RING_TONE_IDS.map((id) => ({
						value: id,
						label: t(RING_KEY[id] ?? 'webcaller.settings.tone_chord')
					}))}
					onchange={(id) => {
						ringTone = id;
						caller.chooseRingTone(id);
					}}
				/>
				{#if snap?.can_choose_speaker && phone}
					<DeviceSelect
						label={t('webcaller.settings.ringer')}
						devices={snap.speakers}
						value={snap.ringer_id}
						unnamed="webcaller.settings.speaker_n"
						onchange={(id) => phone.phone.selectRinger(id)}
					/>
				{/if}
				<div class="actions">
					<Btn glyph="bell" onclick={() => playTone('ring', snap?.ringer_id ?? '')}
						>{t('webcaller.settings.play_tone')}</Btn
					>
				</div>
			</div>

			<div class="group">
				<h2 class="label">{t('webcaller.settings.notifications')}</h2>
				{#if !supported}
					<p class="quiet">{t('webcaller.settings.notifications_unsupported')}</p>
				{:else}
					{#if permission === 'default'}
						<LineRow
							label={t('webcaller.settings.allow_notifications')}
							glyph="bell"
							onclick={() => void askPermission()}
						/>
					{:else if permission === 'denied'}
						<p class="quiet">{t('webcaller.settings.permission_denied_hint')}</p>
					{/if}
					<LineRow
						label={t('webcaller.settings.notify_hidden_tab')}
						glyph="bell"
						checked={notifyInTab}
						onclick={() => {
							notifyInTab = !notifyInTab;
							writePref(NOTIFY_PREF, notifyInTab ? null : 'off');
						}}
					/>
				{/if}
				{#if caller.profile && !caller.profile.push.enabled}
					<p class="quiet">{t('webcaller.push.server_off')}</p>
				{:else if support === 'install_first'}
					<p class="quiet">{t('webcaller.push.install_first')}</p>
				{:else if support === 'unsupported'}
					<p class="quiet">{t('webcaller.push.unsupported')}</p>
				{:else}
					<LineRow
						label={t('webcaller.push.this_browser')}
						glyph="bell"
						checked={pushOn}
						disabled={pushBusy}
						onclick={() => void togglePush(!pushOn)}
					/>
					<div class="actions">
						<Btn glyph="bell" disabled={!subs.length} onclick={() => void sendTest()}
							>{t('webcaller.push.send_test')}</Btn
						>
					</div>
				{/if}
				<h3 class="label">{t('webcaller.push.browsers')}</h3>
				{#if subsState === 'loading'}
					<ListState state="loading" />
				{:else if subsState === 'error'}
					<ListState
						state="error"
						message={t('webcaller.push.browsers_failed')}
						onretry={() => void loadSubs()}
					/>
				{:else if subs.length === 0}
					<p class="quiet">{t('webcaller.push.browsers_empty')}</p>
				{:else}
					<div class="rows">
						{#each subs as s (s.id)}
							<div class="sub">
								<span class="copy">
									<strong>{s.label || s.service}</strong>
									<span
										>{s.last_sent_at
											? t('caller.settings.last_sent', { when: formatRelative(s.last_sent_at) })
											: s.service}</span
									>
									{#if s.last_error}<span class="err">{s.last_error}</span>{/if}
								</span>
								<Btn variant="text" onclick={() => void removeSub(s)}>{t('webcaller.push.remove_ask')}</Btn>
							</div>
						{/each}
					</div>
				{/if}
			</div>
		</div>

		<div>
			<div class="group">
				<h2 class="label">{t('caller.settings.systems')}</h2>
				<Rows role="radiogroup" name={t('caller.settings.systems')}>
					{#if desktopSystems.list.length > 0}
						{#each desktopSystems.list as s (s.id)}
							<Option
								title={s.name}
								detail={s.active ? activeSystemDetail : desktopSystems.detail(s)}
								checked={s.active}
								onpick={() => {
									if (!s.active) void desktopSystems.switchTo(s.id);
								}}
							/>
						{/each}
					{:else}
						<Option title={session.appName} detail={activeSystemDetail} checked onpick={() => undefined} />
					{/if}
				</Rows>
				{#if desktopSystems.canManage}
					<LineRow
						label={t('caller.system.manage')}
						glyph="settings"
						onclick={() => desktopSystems.manage()}
					/>
				{/if}
			</div>

			<div class="group">
				<h2 class="label">{t('own_devices.title')}</h2>
				<OwnDevices
					thisDevice={snap?.device_id ?? null}
					onchange={() => void caller.loadMyDevices()}
					onremovedThis={() => phone?.phone.markDeviceRemoved()}
				/>
			</div>

			<div class="group">
				<PhoneSetup surface="caller" />
			</div>

			<div class="group">
				<h2 class="label">{t('caller.settings.status_forwarding')}</h2>
				<div class="rows">
					{#if caller.profile?.features.status && myStatus.current}
						{@const s = myStatus.current.status}
						<button
							type="button"
							class="option"
							aria-haspopup="dialog"
							onclick={(e) => ui.openSheet('status', e.currentTarget)}
						>
							<span class="copy"
								><strong>{t('caller.status.title')}</strong><span
									><PresenceMark mark={statusMark(s)} label={myStatus.word(s)} /></span
								></span
							>
						</button>
					{/if}
					<LineRow label={t('webcaller.status.forwarding')} glyph="transfer" href={link('/phone/status')} />
				</div>
			</div>

			<FaxSettings />

			<div class="group">
				<h2 class="label">{t('webcaller.settings.install')}</h2>
				{#if install.installed}
					<p class="quiet">{t('webcaller.settings.installed')}</p>
				{:else if install.offer}
					<p class="quiet">{t('webcaller.settings.install_hint')}</p>
					<div class="actions">
						<Btn glyph="open" onclick={() => void promptInstall()}
							>{t('webcaller.settings.install_button')}</Btn
						>
					</div>
				{:else}
					<p class="quiet">{t('webcaller.settings.install_manual')}</p>
				{/if}
				{#if session.nav.length > 1}
					<div class="console">
						<LineRow
							label={t('caller.settings.console')}
							glyph="open"
							href={link(defaultHref(session.nav))}
						/>
					</div>
				{/if}
			</div>

			{#if server}
				<div class="group">
					<h2 class="label">{t('webcaller.settings.server')}</h2>
					<LineRow
						label={t('webcaller.settings.server_push')}
						glyph="bell"
						checked={server.enabled}
						onclick={() => server && void saveServer({ enabled: !server.enabled })}
					/>
					<LineRow
						label={t('webcaller.settings.server_show_caller')}
						glyph="bell"
						checked={server.show_caller}
						onclick={() => server && void saveServer({ show_caller: !server.show_caller })}
					/>
					<p class="quiet">{t('webcaller.settings.server_show_caller_hint')}</p>
				</div>
				<StepUpHost />
			{/if}
		</div>
	</div>
</section>

<style>
	.np-settings {
		padding: 0 var(--np-space-5) var(--np-space-6);
	}
	.np-settings.wide {
		padding: 0 var(--np-space-6) var(--np-space-6);
	}
	.title {
		display: flex;
		align-items: center;
		height: 64px;
		margin: 0;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.015em;
		outline: none;
	}
	.columns {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
	}
	.wide .columns {
		grid-template-columns: 1fr 1fr;
		gap: var(--np-space-7);
	}
	.group {
		margin-top: var(--np-space-4);
	}
	.wide .columns > div > .group:first-child {
		margin-top: 0;
	}
	.label {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-1) var(--np-space-2);
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		padding-top: var(--np-space-3);
	}
	.quiet {
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
	}
	.rows {
		border-top: 1px solid var(--np-line);
	}
	.label + .rows,
	.label + :global(.np-rows) {
		border-top: 0;
	}
	.console {
		margin-top: var(--np-space-3);
		border-top: 1px solid var(--np-line);
	}
	.sub,
	.option {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: var(--np-row);
		padding: var(--np-space-2) var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
	}
	.option {
		cursor: pointer;
	}
	.option:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.copy {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.copy strong {
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.copy .err {
		color: var(--np-red);
	}
	@media (hover: hover) {
		.option:hover {
			background: var(--np-hover);
		}
	}
</style>
