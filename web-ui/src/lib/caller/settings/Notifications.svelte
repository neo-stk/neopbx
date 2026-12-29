<!--
  Settings, Notifications: whether this browser may show them, a call while
  the tab is in the background, calls by push while no tab is open and the
  browsers that get them; for whoever holds server.config also what the
  server pushes.
-->
<script lang="ts">
	import { onMount } from 'svelte';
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
	import LineRow from '#lib/caller/LineRow.svelte';
	import ListState from '#lib/caller/ListState.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import { formatRelative } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { readPref, writePref } from '#lib/util/storage.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { install, registration } from '#lib/webcaller/install.svelte.ts';
	import { NOTIFY_PREF } from '#lib/webcaller/notify.ts';
	import { browserLabel, enablePush, pushSupport } from '#lib/webcaller/push.ts';

	/** The id the server gave this browser's subscription, to remove it when push is switched off here */
	const PUSH_ID_PREF = 'neopbx_push_subscription';

	const supported = typeof window !== 'undefined' && typeof Notification !== 'undefined';
	let permission = $state<NotificationPermission>(supported ? Notification.permission : 'denied');
	let notifyInTab = $state(readPref(NOTIFY_PREF) !== 'off');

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
<h3>{t('webcaller.push.browsers')}</h3>
{#if subsState === 'loading'}
	<ListState state="loading" />
{:else if subsState === 'error'}
	<ListState state="error" message={t('webcaller.push.browsers_failed')} onretry={() => void loadSubs()} />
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
{#if server}
	<h3>{t('webcaller.settings.server')}</h3>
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
	<StepUpHost />
{/if}

<style>
	.quiet {
		max-width: 68ch;
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
		padding-top: 26px;
	}
	h3 {
		margin: 30px 0 6px;
		font-size: 15px;
		font-weight: 600;
		line-height: 20px;
	}
	.sub {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		min-height: 60px;
		padding: var(--np-space-2) 0;
		border-bottom: 1px solid var(--np-line);
	}
	.copy {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.copy strong {
		font-size: 15px;
		font-weight: 500;
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.copy .err {
		color: var(--np-red-ink);
	}
</style>
