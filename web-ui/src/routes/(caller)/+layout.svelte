<!--
  The web caller (/phone and below), in the caller's own design "Quiet"
  (docs/caller-design.md). It starts the session like the console does,
  then the softphone (lib/webcaller/caller.svelte.ts), and draws one of
  three layouts by the window's width (lib/caller/viewport.svelte.ts):

    phone  the top bar, one screen, the tab bar (dial pad, recent, team,
           chat, voicemail); a live call covers the screen, and while the
           person looks at a tab the "Back to the call" strip leads back
    split  the dial pad beside that screen, the tabs on top
    wide   the dial pad, the lists with their tabs, and a third column
           with the call, the chosen item or the favourites; the search
           (Ctrl+K) in the top bar

  The keyboard map (lib/caller/keyboard.ts) and the sheets (SheetHost)
  live here, so the dial pad and the call act on one state wherever they
  are drawn. An incoming call is announced to screen readers and, while
  the tab is hidden, shown as a notification when the person allowed them.
-->
<script lang="ts">
	import { promptAddressOnce } from '#lib/account/address-prompt.ts';
	import type { Snippet } from 'svelte';
	import { onMount, untrack } from 'svelte';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { getUnread } from '#lib/api/chat.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { onImpersonationChange } from '#lib/api/impersonation.ts';
	import { listMyBoxes } from '#lib/api/voicemail.ts';
	import CallArea from '#lib/caller/CallArea.svelte';
	import DeskCallStrip from '#lib/caller/DeskCallStrip.svelte';
	import DialPad from '#lib/caller/DialPad.svelte';
	import { callerFax, callerPrintouts } from '#lib/caller/fax.svelte.ts';
	import type { FaxEvent } from '#lib/fax/store.svelte.ts';
	import EmergencyOnly from '#lib/caller/EmergencyOnly.svelte';
	import FirstRun from '#lib/caller/FirstRun.svelte';
	import Glyph from '#lib/caller/Glyph.svelte';
	import { keyAction } from '#lib/caller/keyboard.ts';
	import { mini } from '#lib/caller/mini.svelte.ts';
	import { missed } from '#lib/caller/missed.svelte.ts';
	import NoMicrophone from '#lib/caller/NoMicrophone.svelte';
	import { PARKED_POLL_MS, changesParked, parked } from '#lib/caller/parked.svelte.ts';
	import { QUEUE_MISSED_POLL_MS, queueMissed } from '#lib/caller/queuemissed.svelte.ts';
	import { recent } from '#lib/caller/recent.svelte.ts';
	import ReturnStrip from '#lib/caller/ReturnStrip.svelte';
	import SearchBox from '#lib/caller/SearchBox.svelte';
	import SheetHost from '#lib/caller/SheetHost.svelte';
	import SideDetail from '#lib/caller/SideDetail.svelte';
	import { markHandled } from '#lib/caller/clipboard.ts';
	import { pastedNumber } from '#lib/caller/smartpaste.ts';
	import StatusButton from '#lib/caller/StatusButton.svelte';
	import { myStatus } from '#lib/caller/status.svelte.ts';
	import SystemButton from '#lib/caller/SystemButton.svelte';
	import { CALLER_TABS, tabOf, type CallerTab } from '#lib/caller/tabs.ts';
	import '#lib/caller/tokens.css';
	import { ringingCalls, ui, upCalls } from '#lib/caller/ui.svelte.ts';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import {
		connectDesktop,
		desktopBridge,
		isDialable,
		type DesktopStateExtras,
		type RecentNumber
	} from '#lib/desktop/bridge.ts';
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { formatClock, formatPhone } from '#lib/i18n/format.ts';
	import { savedLanguage, t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { rateLimitedText, unreachableText } from '#lib/i18n/loading.ts';
	import { link } from '#lib/nav.ts';
	import BrandLogo from '#lib/shell/BrandLogo.svelte';
	import HelpPanel from '#lib/shell/HelpPanel.svelte';
	import IdleWarning from '#lib/shell/IdleWarning.svelte';
	import { onConsoleEvents, resetLiveEvents } from '#lib/shell/live-events.svelte.ts';
	import { resetNotifications } from '#lib/shell/notifications.svelte.ts';
	import PhoneBottomRail from '#lib/shell/PhoneBottomRail.svelte';
	import Rail from '#lib/shell/Rail.svelte';
	import RailIcon from '#lib/shell/RailIcon.svelte';
	import { ringsFor } from '#lib/webcaller/callmatch.ts';
	import { hasRail } from '#lib/shell/nav-model.ts';
	import { phoneMoreEntries } from '#lib/shell/phone-nav.ts';
	import {
		dismissEnding,
		goLogin,
		guard,
		staySignedIn,
		startGuard,
		stopGuard
	} from '#lib/shell/session-guard.svelte.ts';
	import { sessionOver } from '#lib/shell/session-over.svelte.ts';
	import { signOut } from '#lib/shell/sign-out.ts';
	import ViewingAs from '#lib/shell/ViewingAs.svelte';
	import { viewedName, viewingTitle } from '#lib/shell/viewing-as.ts';
	import { EMERGENCY_NOTICE_KEY, ERROR_KEY } from '#lib/softphone/labels.ts';
	import type { CallSnapshot } from '#lib/softphone/types.ts';
	import { poll } from '#lib/state/live.ts';
	import { emergencyHere } from '#lib/state/keep-page.ts';
	import {
		clearSession,
		session,
		startRefusedByAddress,
		startRefusedFor,
		startUnreachableFor,
		startSession
	} from '#lib/state/session.svelte.ts';
	import { initTheme } from '#lib/state/theme.svelte.ts';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import DialogHost from '#lib/ui/DialogHost.svelte';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { openLayers } from '#lib/ui/layers.ts';
	import SkipLink from '#lib/ui/SkipLink.svelte';
	import ToastHost from '#lib/ui/ToastHost.svelte';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { cleanNumber } from '#lib/webcaller/dial.ts';
	import { onAnswerRequest, sendTexts, startInstall } from '#lib/webcaller/install.svelte.ts';
	import { closeIncoming, notifyIncoming } from '#lib/webcaller/notify.ts';
	import { secondNow } from '#lib/caller/tick.svelte.ts';

	let { children }: { children: Snippet } = $props();

	let starting = $state(false);
	let main = $state<HTMLElement | null>(null);
	let search = $state<HTMLInputElement | null>(null);
	let helpOpen = $state(false);
	let helpButton = $state<HTMLButtonElement | null>(null);
	let moreOpen = $state(false);
	let moreButton = $state<HTMLButtonElement | null>(null);
	const uid = $props.id();
	const helpId = `${uid}-help`;
	const inDesktopApp = $derived(typeof window !== 'undefined' && !!desktopBridge());
	const showAreaRail = $derived(hasRail(session.nav) && !inDesktopApp);
	const moreEntries = $derived(phoneMoreEntries(session.nav));
	let desktopUnreadChats = $state(0);
	let desktopUnreadVoicemails = $state(0);
	let desktopExtrasNotify: (() => void) | null = null;
	/** Stops what the desktop app gets besides the calls */
	let stopDesktopLists: () => void = () => undefined;

	/** Starts the caller with everything after a start; set once mounted (onMount) */
	let launch: () => void = () => void start();
	let again: ReturnType<typeof setTimeout> | undefined;
	/** Failed tries in a row without an answer: the pause before the next grows with them (#974) */
	let unanswered = 0;

	async function start() {
		clearTimeout(again);
		starting = true;
		// The last sentence stays while it tries again, so the screen does not flash
		try {
			await startSession();
			session.error = null;
			unanswered = 0;
			const boot = session.raw;
			if (boot) initTheme(boot.branding.theme_mode, boot.palettes, boot.user.theme);
			void promptAddressOnce();
		} catch (err) {
			if (err instanceof ApiError && err.status === 401) {
				goLogin(err.code);
				return;
			}
			// Refused for the server's rate limit: say so, wait as long as it
			// asks and try again by itself (#802)
			const wait = startRefusedFor(err);
			if (wait !== null) {
				const byAddress = startRefusedByAddress(err);
				session.error = tf(
					byAddress ? 'shell.rate_limited_address' : 'shell.rate_limited',
					rateLimitedText(savedLanguage(), globalThis.navigator?.languages ?? [], wait, byAddress),
					{ seconds: wait }
				);
				again = setTimeout(() => launch(), wait * 1000);
				return;
			}
			// No answer from the server: say so and try again by itself, with a growing pause (#974)
			const pause = startUnreachableFor(err, unanswered);
			if (pause !== null) {
				unanswered++;
				session.error = tf(
					'shell.unreachable',
					unreachableText(savedLanguage(), globalThis.navigator?.languages ?? [], pause),
					{ seconds: pause }
				);
				again = setTimeout(() => launch(), pause * 1000);
				return;
			}
			session.error = tf('shell.start_failed', 'The console could not start.');
		} finally {
			starting = false;
		}
	}

	function onIncoming(call: CallSnapshot) {
		const name = caller.nameOf(call.remote.number, call.remote.name) || call.remote.number;
		announce(t('webcaller.incoming.announce', { name }), { assertive: true });
		void notifyIncoming(call, name, t('webcaller.incoming.title'));
	}

	/** Builds the non-softphone fields reported to the desktop app's tray and badges. */
	function desktopExtras(): DesktopStateExtras {
		if (sessionOver.shown)
			return { missed_calls: 0, unread_voicemails: 0, unread_chats: 0, recent_numbers: [] };
		const extById = new Map(caller.colleagues.map((c) => [c.extension_id, c.number]));
		const rows = recent.rows((id) => extById.get(id) ?? '');
		const recent_numbers: RecentNumber[] = [];
		for (const r of rows) {
			const cleaned = cleanNumber(r.callback || r.number);
			if (!isDialable(cleaned)) continue;
			if (recent_numbers.some((x) => x.number === cleaned)) continue;
			recent_numbers.push({ number: cleaned, name: r.name });
			if (recent_numbers.length >= 3) break;
		}
		const st = myStatus.current;
		return {
			...(st ? { user_status: st.status, status_names: st.names } : {}),
			missed_calls: missed.unseen,
			unread_voicemails: desktopUnreadVoicemails,
			unread_chats: desktopUnreadChats,
			recent_numbers
		};
	}

	/** Connects the desktop app's bridge, when the page runs in the app (docs/apps.md) */
	function startDesktop(): () => void {
		desktopSystems.syncCapabilities();
		const bridge = desktopBridge();
		const phone = caller.phone;
		if (!bridge || !phone) return () => undefined;
		const refreshCounts = async () => {
			await Promise.all([
				getUnread()
					.then((u) => (desktopUnreadChats = u.messages))
					.catch(() => undefined),
				listMyBoxes()
					.then((p) => (desktopUnreadVoicemails = p.items.reduce((sum, b) => sum + (b.new_messages ?? 0), 0)))
					.catch(() => undefined)
			]);
		};
		const stopCountsPoll = poll(refreshCounts, { every: 30_000 });
		const stopCountsEvents = onConsoleEvents((ev) => {
			if (ev.type.startsWith('chat.') || ev.type.startsWith('voicemail.') || ev.type === 'resync') {
				void refreshCounts();
			}
		});
		const findActive = (id: string) =>
			id
				? (phone.snapshot.calls.find((x) => x.id === id) ?? null)
				: (phone.currentCall ?? upCalls(phone.snapshot)[0] ?? null);
		const stopBridge = connectDesktop(bridge, {
			subscribe: (l) => phone.phone.subscribe(l),
			answer: (id) => {
				const c = phone.snapshot.calls.find((x) => x.id === id);
				return c ? ui.answer(c) : Promise.resolve();
			},
			decline: (id) => phone.phone.hangup(id),
			hangup: (id) => {
				const c = findActive(id);
				if (c) ui.hangup(c);
			},
			hold: (id) => {
				const c = findActive(id);
				if (c) phone.phone.hold(c.id);
			},
			dial: (n) => caller.place(n),
			prefill: (n) => {
				if (sessionOver.shown) return;
				caller.prefill = n;
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(link('/phone'));
			},
			nameOf: (n, f) => caller.nameOf(n, f),
			extras: desktopExtras,
			subscribeExtras: (fn) => {
				desktopExtrasNotify = fn;
				return () => {
					if (desktopExtrasNotify === fn) desktopExtrasNotify = null;
				};
			},
			onSystems: (snap) => desktopSystems.setSnapshot(snap),
			onStatusChange: (status) => {
				const ext = caller.profile?.extension;
				if (ext) void myStatus.choose(ext.id, status);
			},
			onQuiet: (quiet) => phone.phone.setRingMuted(quiet),
			onSystemEvent: (ev) => {
				if (sessionOver.shown) return;
				if (ev.type === 'resume' || (ev.type === 'network' && ev.online)) {
					phone.phone.recoverConnection();
					void caller.loadColleagues();
					void recent.reload();
					void missed.load();
					if (caller.profile?.features.status) void myStatus.load();
					void refreshCounts();
				}
			},
			failed: () => ui.say(t('webcaller.call_failed'))
		});
		// Printouts of the app's fax printer open the fax sender (lib/fax/printouts.svelte.ts)
		const stopPrintouts = callerPrintouts.start(bridge);
		stopDesktopLists = () => {
			stopPrintouts();
			stopCountsPoll();
			stopCountsEvents();
			desktopExtrasNotify?.();
			stopDesktopLists = () => undefined;
		};
		return () => {
			stopDesktopLists();
			stopBridge();
			desktopSystems.clear();
		};
	}

	onMount(() => {
		// The narrow layout shows the logo only once the window narrows,
		// maybe while the server restarts (#2372): both files load now, so
		// the browser has them then
		for (const background of ['light', 'dark'])
			new Image().src = link(`/img/brand/logo-on-${background}.svg`);
		let offDesktop: () => void = () => undefined;
		let offFollow: () => void = () => undefined;
		const offViewport = viewport.watch();
		const offImpersonation = onImpersonationChange(() => location.reload());
		launch = () => void boot();
		const boot = () =>
			start().then(async () => {
				if (!session.ready) return;
				startGuard(session.raw?.session_policy);
				// A push notification opens /phone?answer=<call id>; a link may
				// bring a number to dial with /phone?dial=<number>
				caller.answerCall = page.url.searchParams.get('answer');
				caller.prefill = cleanNumber(page.url.searchParams.get('dial') ?? '');
				// Builds with the component kit play a stand-in far end with ?demo=<scenario> (lib/caller/demo.ts)
				const demoName = __NEOPBX_KIT__ ? page.url.searchParams.get('demo') : null;
				if (demoName !== null) {
					const { demoLine } = await import('#lib/caller/demo.ts');
					const demo = demoLine('', session.raw?.user.display_name ?? '');
					caller.start(demo.deps, {
						onIncoming,
						skipLookup: true,
						onDemoVoicemail: (call) => demo.voicemail(call),
						onDemoReply: (call, body) => demo.reply(call, body)
					});
					(window as unknown as { neopbxDemo?: unknown }).neopbxDemo = demo;
					if (caller.phone) void demo.play(demoName, caller.phone.phone);
				} else {
					caller.start(undefined, { onIncoming });
					ui.startFirstRun();
				}
				if (caller.phone) offFollow = caller.phone.phone.subscribe((s) => ui.follow(s));
				offDesktop = startDesktop();
				mini.detect();
				// The browser call tests (e2e/calls) read the softphone of the app as
				// they read the test page's; only builds with the component kit have it
				if (__NEOPBX_KIT__)
					(window as unknown as { neopbxWebCaller?: unknown }).neopbxWebCaller = caller.phone;
				startInstall();
				sendTexts({
					incoming: t('webcaller.incoming.title'),
					open_to_answer: t('webcaller.push.open_to_answer'),
					missed: t('webcaller.push.missed'),
					missed_fax: t('caller.recent.missed_fax'),
					fax: t('webcaller.push.fax_title'),
					fax_body: t('webcaller.push.fax_body'),
					voicemail: t('webcaller.push.voicemail_title'),
					voicemail_body: t('webcaller.push.voicemail_body'),
					test: t('webcaller.push.test_title'),
					test_body: t('webcaller.push.test_body'),
					chat: t('webcaller.push.chat_title'),
					chat_body: t('webcaller.push.chat_body')
				});
			});
		launch();
		// A click on a push notification while this tab is open: take that call
		const offAnswer = onAnswerRequest((id) => {
			caller.answerCall = id;
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/phone'));
		});
		return () => {
			offViewport();
			offImpersonation();
			offFollow();
			offDesktop();
			offAnswer();
			clearTimeout(again);
			stopGuard();
			mini.hide();
			caller.stop();
		};
	});

	// The session ended during an emergency call here (#2598): the call goes
	// on, and nothing else of the session does
	$effect(() => {
		if (!sessionOver.shown) return;
		untrack(() => {
			clearTimeout(again);
			stopGuard();
			resetLiveEvents();
			resetNotifications();
			stopDesktopLists();
			mini.hide();
			caller.endSession(sessionOver.signedIn);
			// Its phone still asks for its credentials until the call is over
			if (!sessionOver.signedIn) clearSession();
		});
	});
	// Another page of the app would end that call
	beforeNavigate((nav) => {
		if (sessionOver.shown && emergencyHere() && !nav.willUnload) nav.cancel();
	});

	// The profile names the extension: its status and its recent calls.
	// The loads run untracked: they read and write their own state, and an
	// effect that followed that state would load again after every answer.
	$effect(() => {
		const id = caller.profile?.extension?.id;
		const withStatus = caller.profile?.features.status;
		if (!id) {
			missed.reset();
			return;
		}
		untrack(() => {
			void recent.load(id);
			void missed.load();
			if (withStatus) void myStatus.load();
			void callerFax.loadBoxes();
		});
	});

	// Missed calls: another device saw them, a call ended, or the socket came back
	$effect(() => onConsoleEvents((ev) => void missed.event(ev)));

	// Faxes that arrive or change: the tab's count, the list, and a line about a fax that arrived
	$effect(() =>
		onConsoleEvents((ev) => {
			if (ev.type === 'fax.changed' && ev.fax && typeof ev.fax === 'object') {
				void callerFax.changed(ev.fax as FaxEvent);
			} else if (ev.type === 'resync') {
				void recent.reload();
				if (caller.profile?.features.status) void myStatus.load();
				void callerFax.loadBoxes();
				if (callerFax.state === 'ready') void callerFax.load();
			}
		})
	);

	afterNavigate(({ from, to, type }) => {
		if (type === 'enter' || !from || !to || from.url.pathname === to.url.pathname) return;
		main?.querySelector<HTMLElement>('h1')?.focus({ preventScroll: true });
	});

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const up = $derived(upCalls(snap));
	const ringing = $derived(ringingCalls(snap));
	const live = $derived(up.length > 0 || ringing.length > 0);
	const current = $derived(phone?.currentCall ?? up[0] ?? null);
	const here = $derived(page.url.pathname.replace(/\/$/, ''));
	const tab = $derived(tabOf(here, viewport.layout));

	/** The count a tab shows: missed calls not seen yet on Recent, unread faxes on Fax */
	function tabCount(id: CallerTab): number {
		if (id === 'recent') return tab === 'recent' ? 0 : missed.unseen + queueMissed.items.length;
		return id === 'fax' ? callerFax.unread : 0;
	}

	function tabCountText(id: CallerTab): string {
		return id === 'recent' ? t('caller.recent.unseen') : t('caller.fax.unread');
	}
	const settingsOpen = $derived(tab === 'settings');
	/** The tabs of this person: Fax only for someone who reads a fax box */
	const tabs = $derived(CALLER_TABS.filter((tb) => tb.id !== 'fax' || callerFax.available));
	/** On the desktop the Fax tab takes the list and the side column while no call is up */
	const faxWide = $derived(viewport.layout === 'wide' && tab === 'fax' && !live);
	/** Pages that take the list and the side column together on the desktop */
	const wideRoute = $derived(tab === 'settings');
	const reg = $derived(snap?.registration ?? 'off');
	/** A strip above the screen: another tab, a registration problem, or a call on another device */
	const hasStrip = $derived(
		reg === 'other_tab' ||
			(reg === 'failed' && !!snap?.error) ||
			(!ui.firstRun && !!caller.profile?.features.move && caller.own.elsewhere.length > 0) ||
			(!ui.firstRun && parked.items.length > 0)
	);

	// Abandoned calls of one's queues to follow up (#309): read at the start,
	// when a queue changes or someone handled one, and once a minute; a
	// hidden page reads nothing
	$effect(() => {
		if (!caller.profile) {
			queueMissed.reset();
			return;
		}
		let soon: ReturnType<typeof setTimeout> | null = null;
		const stopPoll = poll(() => queueMissed.load(), { every: QUEUE_MISSED_POLL_MS });
		const stopEvents = onConsoleEvents((ev) => {
			if (document.visibilityState === 'hidden' || !queueMissed.changes(ev)) return;
			if (soon) clearTimeout(soon);
			soon = setTimeout(() => void queueMissed.load(), 500);
		});
		return () => {
			stopPoll();
			stopEvents();
			if (soon) clearTimeout(soon);
		};
	});

	// Parked calls one may take back: read with the extension, when a slot
	// changes or a call of one's own does, and once a minute as a
	// fallback; a hidden page reads nothing
	$effect(() => {
		const own = caller.profile?.extension?.id;
		if (!own) {
			parked.reset();
			return;
		}
		let soon: ReturnType<typeof setTimeout> | null = null;
		const stopPoll = poll(() => parked.load(), { every: PARKED_POLL_MS });
		const stopEvents = onConsoleEvents((ev) => {
			if (document.visibilityState === 'hidden' || !changesParked(ev, own)) return;
			if (soon) clearTimeout(soon);
			soon = setTimeout(() => void parked.load(), 500);
		});
		return () => {
			stopPoll();
			stopEvents();
			if (soon) clearTimeout(soon);
		};
	});

	// A call that ended loads the recent calls again
	let lastUp = 0;
	$effect(() => {
		const n = up.length;
		if (n < lastUp) setTimeout(() => void recent.reload(), 1500);
		lastUp = n;
	});

	// The notification of a call that stopped ringing goes away
	let shownRinging: string[] = [];
	$effect(() => {
		const now = ringing.map((c) => c.id);
		for (const id of shownRinging) if (!now.includes(id)) void closeIncoming(id);
		shownRinging = now;
	});

	// A number a link or the desktop app brought: into the dial pad, ready to call
	$effect(() => {
		const n = caller.prefill;
		if (!n) return;
		caller.prefill = null;
		ui.number = n;
		ui.browsing = up.length > 0;
	});

	// A call a push notification asked to take: picked up if it still rings at one's extension
	$effect(() => {
		const id = caller.answerCall;
		const ext = caller.profile?.extension;
		if (!id || reg !== 'registered' || !ext) return;
		caller.answerCall = null;
		import('#lib/api/calls.ts')
			.then(({ liveCalls }) => liveCalls())
			.then(({ items: live }) => {
				const c = live.find((x) => x.id === id);
				if (!c || c.state === 'ended') return ui.say(t('webcaller.push_call.ended'));
				if (!ringsFor(c, ext.id)) return ui.say(t('webcaller.push_call.taken'));
				return caller.takePushed(c);
			})
			.catch((err) => ui.say(ui.errorText(err)));
	});

	// The second Escape counts only during the same call
	$effect(() => {
		if (!live) ui.escapeAt = 0;
	});

	// Viewing Recent marks the missed calls seen, on every device of the account
	$effect(() => {
		if (tab === 'recent' && missed.unseen > 0) void untrack(() => missed.seen());
	});

	// Re-report desktop tray status, unread counts and recent numbers when they change
	$effect(() => {
		void [
			myStatus.current,
			recent.calls,
			missed.unseen,
			desktopUnreadChats,
			desktopUnreadVoicemails,
			caller.colleagues
		];
		desktopExtrasNotify?.();
	});

	function onkeydown(e: KeyboardEvent) {
		if (sessionOver.shown) return;
		const target = e.target as HTMLElement | null;
		const typing = !!target?.closest('input, textarea, select, [contenteditable="true"]');
		const onButton = !!target?.closest('button, a, [role="option"]') && !target?.closest('.np-key');
		const dialing =
			!ui.firstRun &&
			(viewport.layout === 'phone'
				? tab === 'dial' && !ui.micPrompt
				: !settingsOpen || viewport.layout === 'wide');
		const a = keyAction(
			{ key: e.key, ctrl: e.ctrlKey, meta: e.metaKey, alt: e.altKey },
			{
				desktop: viewport.layout !== 'phone',
				layer: openLayers() > 0,
				typing,
				onButton,
				ringing: ringing.length > 0,
				inCall: !!current && !(viewport.layout === 'phone' && ui.browsing),
				fax: !!current && caller.ownCallOf(current)?.kind === 'fax',
				dialing,
				hasNumber: ui.number.length > 0,
				escapeAt: ui.escapeAt,
				now: Date.now()
			}
		);
		if (a.do === 'none') return;
		e.preventDefault();
		switch (a.do) {
			case 'search':
				if (viewport.layout === 'wide') search?.focus();
				break;
			case 'digit':
				ui.type(a.key);
				break;
			case 'letter':
				ui.typeLetter(a.key);
				break;
			case 'tone':
				ui.tone(a.key);
				break;
			case 'erase':
				ui.erase();
				break;
			case 'call':
				document.querySelector<HTMLButtonElement>('.np-call-button')?.click();
				break;
			case 'answer':
				if (ringing[0]) void ui.answer(ringing[0]);
				break;
			case 'decline':
				if (ringing[0]) ui.decline(ringing[0]);
				break;
			case 'mute':
				ui.toggleMute();
				break;
			case 'hold':
				if (current) ui.toggleHold(current);
				break;
			case 'arm_hangup':
				ui.escapeAt = Date.now();
				ui.say(t('caller.call.escape_again'));
				break;
			case 'hangup':
				ui.escapeAt = 0;
				if (current) ui.hangup(current);
				break;
		}
	}

	function onpaste(e: ClipboardEvent) {
		if (sessionOver.shown) return;
		const target = e.target as HTMLElement | null;
		if (target?.closest('input, textarea, [contenteditable="true"]') || up.length) return;
		// The same rules as Paste and the phone app (lib/caller/smartpaste.ts)
		const n = pastedNumber(e.clipboardData?.getData('text') ?? '');
		if (!n) return;
		e.preventDefault();
		markHandled(n);
		ui.paste(n);
	}

	function openTab(href: string) {
		ui.selected = null;
		if (current && viewport.layout !== 'wide') ui.browsing = true;
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(href));
	}

	const returnTime = $derived(
		current?.answered_at
			? formatClock(Math.max(0, Math.floor((secondNow() - current.answered_at) / 1000)), { pad: true })
			: ''
	);
	/** The call covers the screen on the phone and in the split layout's main column */
	const callCovers = $derived(viewport.layout !== 'wide' && live && !(ui.browsing && up.length > 0));
	// Before the strings load (a refused start) the title says Phone, never its key
	const baseTitle = $derived(`${tf('webcaller.title', 'Phone')} - ${session.appName}`);
	const docTitle = $derived(
		session.impersonation
			? viewingTitle(t('impersonation.tab_title', { username: viewedName(session.user) }), baseTitle)
			: baseTitle
	);
</script>

<svelte:head>
	<title>{docTitle}</title>
	<link rel="manifest" href={link('/manifest.webmanifest')} />
	<link rel="apple-touch-icon" href={link('/img/brand/app-icon-180.png')} />
	<meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)" />
	<meta name="theme-color" content="#141616" media="(prefers-color-scheme: dark)" />
</svelte:head>

<svelte:window
	{onkeydown}
	{onpaste}
	onpointerdown={() => {
		if (ui.failure) ui.failure = '';
	}}
/>

{#snippet listTabs(viaOpen = false)}
	<nav class="list-tabs" aria-label={t('caller.sections')}>
		{#each tabs.slice(1) as tb (tb.id)}
			{@const count = tabCount(tb.id)}
			<a
				href={link(tb.href)}
				class="list-tab"
				aria-current={tab === tb.id ? 'page' : undefined}
				onclick={(e) => {
					if (!viaOpen) return;
					e.preventDefault();
					openTab(tb.href);
				}}
				>{count ? `${t(tb.key)} ` : t(tb.key)}{#if count}<span class="list-count">{count}</span><span
						class="sr-only">{` ${tabCountText(tb.id)}`}</span
					>{/if}</a
			>
		{/each}
	</nav>
{/snippet}

{#if sessionOver.shown}
	<EmergencyOnly />
{:else if session.ready}
	<SkipLink />
	{#if session.impersonation}<ViewingAs />{/if}
	<div class="caller-frame">
		{#if showAreaRail}
			<Rail
				areas={session.nav}
				activeAreaId="phone"
				{helpOpen}
				{helpId}
				bind:helpButton
				onhelp={() => (helpOpen = !helpOpen)}
			/>
		{/if}
		<div class={['np-app', `layout-${viewport.layout}`, ui.firstRun && 'first-run', hasStrip && 'has-strip']}>
			<header class="np-bar">
				{#if showAreaRail && viewport.layout !== 'phone'}
					<a class="site-link" href={link('/phone')}>{session.serverName || session.appName}</a>
				{:else}
					<a class="logo" href={link('/phone')}><BrandLogo name="NeoPBX" /></a>
				{/if}
				{#if viewport.layout === 'wide' && !ui.firstRun}
					<SearchBox
						bind:element={search}
						oncall={(n) => void ui.dial(n)}
						onrecent={(id) => {
							const row = recent.rows().find((r) => r.id === id);
							if (row)
								ui.selected = { kind: 'recent', row, call: recent.calls.find((c) => c.id === id) ?? null };
							// eslint-disable-next-line svelte/no-navigation-without-resolve
							void goto(link('/phone/recent'));
						}}
					/>
				{/if}
				<span class="fill"></span>
				{#if !ui.firstRun}
					{#if viewport.layout !== 'phone'}<StatusButton />{/if}
					{#if desktopSystems.list.length > 1 || desktopSystems.canManage}<SystemButton />{/if}
					<a
						class="icon-link"
						href={link(settingsOpen ? '/phone' : '/phone/settings')}
						aria-label={settingsOpen ? t('caller.close_settings') : t('caller.settings.title')}
						aria-current={settingsOpen ? 'page' : undefined}><Glyph name="settings" /></a
					>
					{#if !inDesktopApp && (moreEntries.length > 0 || !showAreaRail)}
						<button
							bind:this={moreButton}
							type="button"
							class="icon-link more-btn"
							aria-label={tf('phone.more', 'More')}
							aria-haspopup="menu"
							aria-expanded={moreOpen}
							aria-controls={moreOpen ? `${uid}-more` : undefined}
							onclick={() => (moreOpen = !moreOpen)}
						>
							<RailIcon name="more" />
						</button>
						<Menu
							bind:open={moreOpen}
							anchor={moreButton}
							align="end"
							id={`${uid}-more`}
							label={tf('phone.more', 'More')}
							onclose={(ret) => {
								if (ret) moreButton?.focus();
							}}
						>
							{#each moreEntries as entry (entry.id)}
								<MenuItem href={link(entry.href)}>{entry.text}</MenuItem>
							{/each}
							{#if moreEntries.length > 0}<MenuDivider />{/if}
							{#if mini.kind && !mini.open && viewport.layout !== 'phone'}
								<!-- The pop-out phone (#402): a small window on top with the dial pad and the call -->
								<MenuItem onselect={() => void mini.show({ dialer: true })}
									>{t('caller.mini.popout')}</MenuItem
								>
							{/if}
							<MenuItem href={link('/account')}>{t('account.title')}</MenuItem>
							<MenuItem onselect={() => (helpOpen = true)}>{t('nav.help')}</MenuItem>
							<MenuDivider />
							<MenuItem onselect={signOut}>{t('user_menu.sign_out')}</MenuItem>
						</Menu>
					{/if}
				{/if}
			</header>

			{#if hasStrip}
				<div class="np-strips">
					{#if reg === 'other_tab' || (reg === 'failed' && snap?.error)}
						<div class="np-strip" role="status">
							{#if reg === 'other_tab'}
								<span>{t('webcaller.other_tab')}</span>
								<button type="button" onclick={() => phone?.phone.takeOver()}
									>{t('webcaller.take_over')}</button
								>
							{:else if snap?.error}
								<span>{t(ERROR_KEY[snap.error])}</span>
								{#if snap.error !== 'no_extension' && snap.error !== 'unsupported_browser'}
									<button type="button" onclick={() => phone?.start()}>{t('errors.try_again')}</button>
								{/if}
							{/if}
						</div>
					{/if}
					{#if !ui.firstRun && caller.profile?.features.move}
						{#each caller.own.elsewhere as oc (oc.id)}
							{@const device = oc.device_name || oc.device_id}
							{@const name =
								caller.nameOf(oc.remote.extension || oc.remote.number, oc.remote.name) ||
								oc.remote.extension ||
								oc.remote.number}
							{@const mv = caller.own.moves[oc.id] ?? null}
							{@const taking = mv?.take === true && mv.state === 'ringing'}
							{@const failed = mv?.take === true && mv.state === 'failed'}
							{@const err = ui.takeErrors[oc.id] ?? ''}
							<DeskCallStrip
								{device}
								{name}
								busy={taking || !!ui.taking[oc.id]}
								disabled={snap?.registration !== 'registered'}
								status={err ||
									(taking
										? t('webcaller.elsewhere.taking')
										: failed
											? t('webcaller.elsewhere.take_failed', { device })
											: '')}
								error={!!err || failed}
								ontake={() => void ui.takeHere(oc.id, device)}
							/>
						{/each}
					{/if}
					{#if !ui.firstRun}
						{#each parked.items as p (p.call_id)}
							{@const who =
								caller.nameOf(p.party.extension || p.party.number, p.party.name) ||
								formatPhone(p.party.extension || p.party.number) ||
								t('webcaller.history.hidden_number')}
							{@const by = p.parker.name || p.parker.extension || p.parker.number}
							<DeskCallStrip
								device=""
								glyph="pause"
								title={t('caller.park.on_slot', { slot: parked.slotOf(p), name: by })}
								name={t('caller.park.waiting', {
									name: who,
									time: formatClock(Math.max(0, Math.floor((secondNow() - Date.parse(p.parked_at)) / 1000)), {
										pad: true
									})
								})}
								action={t('caller.park.take')}
								busy={parked.taking === p.call_id}
								disabled={snap?.registration !== 'registered'}
								ontake={() => void parked.take(p).catch((err: unknown) => ui.say(ui.errorText(err)))}
							/>
						{/each}
					{/if}
				</div>
			{/if}

			{#if ui.firstRun}
				<main bind:this={main} id="main-content" class="np-main setup" tabindex="-1">
					<FirstRun />
				</main>
			{:else}
				<main bind:this={main} id="main-content" class="np-main" tabindex="-1">
					{#if viewport.layout !== 'phone'}
						<div class="col np-dial-col"><DialPad column /></div>
					{/if}
					{#if viewport.layout === 'wide'}
						{#if wideRoute && !live}
							<div class="col col-wide">{@render children()}</div>
						{:else if faxWide}
							<div class="col col-wide col-list">
								{@render listTabs()}
								<div class="col-scroll">{@render children()}</div>
							</div>
						{:else}
							<div class="col col-list">
								{#if !wideRoute}{@render listTabs()}{/if}
								<div class="col-scroll">{@render children()}</div>
							</div>
							<div class={['col', 'np-live-col', live && 'live']}>
								<div class="col-scroll">
									{#if ui.micPrompt}<NoMicrophone />{:else}
										<CallArea column><SideDetail /></CallArea>
									{/if}
								</div>
							</div>
						{/if}
					{:else}
						<div class="col col-screen">
							{#if viewport.layout === 'split' && !callCovers}
								{@render listTabs(true)}
							{/if}
							<div
								class={[
									'screen',
									callCovers && 'np-live-col',
									callCovers && viewport.layout === 'split' && 'live'
								]}
							>
								{#if callCovers}
									<CallArea />
								{:else}
									{#if current && ui.browsing}
										<ReturnStrip
											name={caller.nameOf(current.remote.number, current.remote.name) ||
												current.remote.number}
											time={returnTime}
											onclick={() => (ui.browsing = false)}
										/>
									{/if}
									{#if ui.micPrompt}<NoMicrophone />{:else}{@render children()}{/if}
								{/if}
							</div>
						</div>
					{/if}
				</main>
				{#if viewport.layout === 'phone'}
					<nav class="np-tabbar" aria-label={t('caller.sections')}>
						{#each tabs as tb (tb.id)}
							{@const count = tabCount(tb.id)}
							<a
								href={link(tb.href)}
								class="tab"
								aria-current={tab === tb.id && !callCovers ? 'page' : undefined}
								onclick={(e) => {
									e.preventDefault();
									openTab(tb.href);
								}}
								><span class="tab-icon"
									><Glyph name={tb.glyph} />{#if count}<span class="tab-count" aria-hidden="true"
											>{count}</span
										>{/if}</span
								><span>{t(tb.key)}</span>{#if count}<span class="sr-only"
										>{` ${count} ${tabCountText(tb.id)}`}</span
									>{/if}</a
							>
						{/each}
					</nav>
				{/if}
			{/if}
			{#if showAreaRail}
				<div class="np-areas">
					<PhoneBottomRail areas={session.nav} activeAreaId="phone" inline />
				</div>
			{/if}
		</div>
	</div>
	{#if phone?.snapshot.emergency_notice}
		<!-- An emergency call whose signalling waits: it stays until closed, other notices wait behind it -->
		<div class="np-notice np-notice-stays" role="alert" data-testid="emergency-notice">
			<span>{t(EMERGENCY_NOTICE_KEY[phone.snapshot.emergency_notice.code])}</span>
			<button
				type="button"
				class="np-notice-close"
				aria-label={t('caller.close')}
				onclick={() => phone?.phone.dismissEmergencyNotice()}><Glyph name="close" size={16} /></button
			>
		</div>
	{:else if ui.notice}<div class="np-notice" role="status">{ui.notice}</div>{/if}
	<HelpPanel
		bind:open={helpOpen}
		docked={false}
		id={helpId}
		opener={showAreaRail ? helpButton : moreButton}
	/>
	<SheetHost />
	<IdleWarning {guard} onstay={staySignedIn} ondismiss={dismissEnding} />
	<DialogHost />
	<ToastHost />
{:else if session.error}
	<div class="start-error" role="alert">
		<p>{session.error}</p>
		<button type="button" onclick={() => launch()} disabled={starting}
			>{tf('errors.try_again', 'Try again')}</button
		>
	</div>
{:else}
	<div class="start-frame" aria-busy="true"></div>
{/if}

<style>
	:global(html:has(.np-app)),
	:global(body:has(.np-app)) {
		background: var(--np-bg);
	}
	.caller-frame {
		display: flex;
		height: calc(100vh - var(--viewing-banner-h, 0px));
		height: calc(100dvh - var(--viewing-banner-h, 0px));
		overflow: hidden;
	}
	.np-app {
		display: grid;
		flex: 1;
		grid-template-rows: 56px auto minmax(0, 1fr) auto auto;
		grid-template-areas: 'bar' 'strip' 'main' 'tabs' 'areas';
		min-width: 0;
		height: 100%;
		overflow: hidden;
	}
	.np-areas {
		grid-area: areas;
	}
	.more-btn {
		padding: 0;
		border: 0;
		background: transparent;
		cursor: pointer;
	}
	.np-bar {
		grid-area: bar;
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		min-width: 0;
		padding: 0 var(--np-space-3) 0 var(--np-space-5);
		border-bottom: 1px solid var(--np-line);
	}
	.layout-wide .np-bar,
	.layout-split .np-bar {
		gap: var(--np-space-1);
	}
	.logo {
		display: block;
		flex: none;
		width: 96px;
	}
	.site-link {
		flex: none;
		max-width: 220px;
		margin-inline-end: 8px;
		overflow: hidden;
		color: var(--np-ink);
		font-size: 14px;
		font-weight: 600;
		text-decoration: none;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.fill {
		flex: 1;
	}
	.icon-link {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		border-radius: var(--np-radius-m);
		color: var(--np-ink);
	}
	.icon-link[aria-current='page'] {
		background: var(--np-fill);
	}
	.icon-link:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.np-strips {
		grid-area: strip;
		display: flex;
		flex-direction: column;
	}
	/* The sentence and its one action on one line: the button beside the words, not under them */
	.np-strip {
		display: flex;
		align-items: center;
		gap: var(--np-space-2) var(--np-space-4);
		padding: var(--np-space-2) var(--np-space-5);
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink-2);
	}
	.np-strip > span {
		flex: 1 1 auto;
		min-width: 0;
	}
	.np-strip button {
		flex: none;
	}
	/* The one action of a strip: a filled pill a finger hits, no frame */
	.np-strip button,
	.start-error button {
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: color-mix(in srgb, var(--np-ink) 8%, var(--np-bg));
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.np-main {
		grid-area: main;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		min-height: 0;
		outline: none;
	}
	.layout-split .np-main {
		grid-template-columns: 312px minmax(0, 1fr);
	}
	.layout-wide .np-main {
		grid-template-columns: 312px minmax(0, 1fr) clamp(364px, 26vw, 480px);
		width: 100%;
		max-width: 1600px;
		margin-inline: auto;
	}
	@media (min-width: 1601px) {
		.layout-wide .np-bar {
			padding-inline-start: calc((100% - 1600px) / 2 + var(--np-space-5));
			padding-inline-end: calc((100% - 1600px) / 2 + var(--np-space-3));
		}
		.layout-wide .np-main {
			border-inline: 1px solid var(--np-line);
		}
	}
	.np-main.setup {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		place-items: start center;
		overflow: auto;
	}
	.col {
		position: relative;
		min-width: 0;
		min-height: 0;
		overflow: hidden;
	}
	.col + .col {
		border-inline-start: 1px solid var(--np-line);
	}
	.col-wide {
		grid-column: 2 / 4;
		overflow: auto;
	}
	.col-list,
	.col-screen {
		display: grid;
		grid-template-rows: auto minmax(0, 1fr);
	}
	.col-scroll,
	.screen {
		height: 100%;
		overflow: auto;
		scrollbar-width: thin;
	}
	.screen {
		display: flex;
		flex-direction: column;
	}
	.screen > :global(*:not(.np-return)) {
		flex: 1 0 auto;
	}
	.col-screen > .screen:only-child {
		grid-row: 1 / 3;
	}
	.np-dial-col {
		overflow: auto;
	}
	.list-tabs {
		display: flex;
		gap: var(--np-space-1);
		min-height: 48px;
		padding: 0 var(--np-space-3);
		border-bottom: 1px solid var(--np-line);
		overflow-x: auto;
		overflow-y: hidden;
		scrollbar-width: none;
	}
	.list-tab {
		position: relative;
		display: inline-flex;
		align-items: center;
		padding: 0 var(--np-space-3);
		color: var(--np-ink-2);
		font-weight: 500;
		text-decoration: none;
		white-space: nowrap;
	}
	.list-tab[aria-current='page'] {
		color: var(--np-ink);
	}
	.list-tab[aria-current='page']::after {
		position: absolute;
		inset-inline: var(--np-space-3);
		bottom: 0;
		height: 2px;
		background: var(--np-ink);
		content: '';
	}
	.list-tab:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.np-tabbar {
		grid-area: tabs;
		display: grid;
		grid-auto-columns: minmax(0, 1fr);
		grid-auto-flow: column;
		padding: 0 var(--np-space-2) calc(var(--np-space-1) + env(safe-area-inset-bottom));
		border-top: 1px solid var(--np-line);
	}
	.tab {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		min-height: 60px;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		line-height: var(--np-line-1);
		text-decoration: none;
		white-space: nowrap;
	}
	.tab-icon {
		position: relative;
		display: inline-grid;
	}
	/* The count of unread faxes at the icon's top end */
	.tab-count {
		position: absolute;
		inset-block-start: -6px;
		inset-inline-start: calc(100% - 6px);
		min-width: 18px;
		padding: 0 5px;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
		color: var(--np-inverse);
		font-size: 11px;
		font-weight: 600;
		line-height: 18px;
		text-align: center;
	}
	.list-count {
		margin-inline-start: var(--np-space-2);
		color: var(--np-ink);
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.tab[aria-current='page'] {
		color: var(--np-ink);
		font-weight: 600;
	}
	.tab[aria-current='page']::before {
		position: absolute;
		top: -1px;
		width: 24px;
		height: 2px;
		background: var(--np-ink);
		content: '';
	}
	.tab:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.np-notice-stays {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		pointer-events: auto;
	}
	.np-notice-close {
		display: inline-grid;
		place-items: center;
		min-width: 32px;
		min-height: 32px;
		margin-inline-end: calc(-1 * var(--np-space-2));
		border: 0;
		border-radius: var(--np-radius-s);
		background: transparent;
		color: inherit;
		cursor: pointer;
	}
	.np-notice-close:focus-visible {
		outline: 2px solid currentColor;
		outline-offset: 2px;
	}
	.np-notice {
		position: fixed;
		inset-inline-start: 50%;
		bottom: 88px;
		z-index: var(--layer-toast, 70);
		width: max-content;
		max-width: calc(100% - 48px);
		padding: var(--np-space-2) var(--np-space-4);
		border-radius: var(--np-radius-m);
		background: var(--np-ink);
		box-shadow: var(--np-shadow);
		color: var(--np-inverse);
		font-family: var(--np-font-text);
		font-size: var(--np-size-2);
		pointer-events: none;
		transform: translateX(-50%);
		animation: pop-in var(--np-motion-sheet) var(--np-ease-out);
	}
	:global([dir='rtl']) .np-notice {
		transform: translateX(50%);
	}
	@media (min-width: 720px) {
		.np-notice {
			bottom: var(--np-space-5);
		}
	}
	@keyframes pop-in {
		from {
			opacity: 0;
		}
	}
	@media (hover: hover) {
		.icon-link:hover,
		.list-tab:hover,
		.tab:hover,
		.np-strip button:hover,
		.start-error button:hover {
			background: color-mix(in srgb, var(--np-ink) 14%, var(--np-bg));
		}
	}
	@media (max-width: 359px) {
		.np-bar {
			padding-inline-start: var(--np-space-3);
		}
		.logo {
			width: 80px;
		}
	}
	.start-frame {
		min-height: 100vh;
	}
	.start-error {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--np-space-3);
		max-width: var(--measure);
		padding: var(--np-space-7) var(--np-space-5);
	}
</style>
