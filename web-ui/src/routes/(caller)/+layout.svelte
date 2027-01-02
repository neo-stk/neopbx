<!--
  The web caller (/phone and below), in the caller's own design "Quiet"
  (docs/caller-design.md). It starts the session like the console does,
  then the softphone (lib/webcaller/caller.svelte.ts), and draws the frame
  of every page (lib/caller/viewport.svelte.ts has the widths):

    the menu at the left (SideMenu), on a phone the bar at the bottom
    the one field on top (TopField), on a phone above the calls and people
    the calls as rows under it, or one large over the page (CallHost)
    the page: a list and what is picked from it

  The keyboard map (lib/caller/keyboard.ts) and the sheets (SheetHost)
  live here, so every key and control acts on one state. An incoming call
  is announced to screen readers and, while the tab is hidden, shown as a
  notification when the person allowed them.
-->
<script lang="ts">
	import { promptAddressOnce } from '#lib/account/address-prompt.ts';
	import type { Snippet } from 'svelte';
	import { onMount, untrack } from 'svelte';
	import { afterNavigate, beforeNavigate, goto, onNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import { onImpersonationChange } from '#lib/api/impersonation.ts';
	import CallHost from '#lib/caller/CallHost.svelte';
	import { counts } from '#lib/caller/counts.svelte.ts';
	import { callerFax, callerPrintouts } from '#lib/caller/fax.svelte.ts';
	import type { FaxEvent } from '#lib/fax/store.svelte.ts';
	import EmergencyOnly from '#lib/caller/EmergencyOnly.svelte';
	import FirstRun from '#lib/caller/FirstRun.svelte';
	import { recentRows } from '#lib/caller/finder.svelte.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import { keyAction } from '#lib/caller/keyboard.ts';
	import { mini } from '#lib/caller/mini.svelte.ts';
	import { missed } from '#lib/caller/missed.svelte.ts';
	import NoMicrophone from '#lib/caller/NoMicrophone.svelte';
	import { PARKED_POLL_MS, changesParked, parked } from '#lib/caller/parked.svelte.ts';
	import { QUEUE_MISSED_POLL_MS, queueMissed } from '#lib/caller/queuemissed.svelte.ts';
	import PhoneBar from '#lib/caller/PhoneBar.svelte';
	import { placeOf } from '#lib/caller/places.ts';
	import { recent } from '#lib/caller/recent.svelte.ts';
	import SheetHost from '#lib/caller/SheetHost.svelte';
	import SideMenu from '#lib/caller/SideMenu.svelte';
	import { markHandled } from '#lib/caller/clipboard.ts';
	import { pastedNumber } from '#lib/caller/smartpaste.ts';
	import { myStatus } from '#lib/caller/status.svelte.ts';
	import TopField from '#lib/caller/TopField.svelte';
	import '#lib/caller/tokens.css';
	import { ringingCalls, ui, upCalls } from '#lib/caller/ui.svelte.ts';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import {
		connectDesktop,
		desktopBridge,
		isDialable,
		safeCallId,
		type DesktopStateExtras,
		type RecentNumber
	} from '#lib/desktop/bridge.ts';
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { savedLanguage, t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { rateLimitedText, unreachableText } from '#lib/i18n/loading.ts';
	import { link } from '#lib/nav.ts';
	import HelpPanel from '#lib/shell/HelpPanel.svelte';
	import IdleWarning from '#lib/shell/IdleWarning.svelte';
	import { onConsoleEvents, resetLiveEvents } from '#lib/shell/live-events.svelte.ts';
	import { resetNotifications } from '#lib/shell/notifications.svelte.ts';
	import { ringsFor } from '#lib/webcaller/callmatch.ts';
	import {
		dismissEnding,
		goLogin,
		guard,
		staySignedIn,
		startGuard,
		stopGuard
	} from '#lib/shell/session-guard.svelte.ts';
	import { sessionOver } from '#lib/shell/session-over.svelte.ts';
	import ViewingAs from '#lib/shell/ViewingAs.svelte';
	import { viewedName, viewingTitle } from '#lib/shell/viewing-as.ts';
	import { EMERGENCY_NOTICE_KEY, ERROR_KEY, NO_RETRY } from '#lib/softphone/labels.ts';
	import { StayedInCall, type CallSnapshot } from '#lib/softphone/types.ts';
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
	import { openLayers } from '#lib/ui/layers.ts';
	import SkipLink from '#lib/ui/SkipLink.svelte';
	import ToastHost from '#lib/ui/ToastHost.svelte';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { cleanNumber } from '#lib/webcaller/dial.ts';
	import { onAnswerRequest, sendTexts, startInstall } from '#lib/webcaller/install.svelte.ts';
	import { closeIncoming, notifyIncoming } from '#lib/webcaller/notify.ts';

	let { children }: { children: Snippet } = $props();

	let starting = $state(false);
	let main = $state<HTMLElement | null>(null);
	let search = $state<HTMLInputElement | null>(null);
	let top = $state<TopField | null>(null);
	let helpOpen = $state(false);
	const uid = $props.id();
	const helpId = `${uid}-help`;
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

	/** The person writes somewhere now: a call that rings must not cover or take over what they type */
	function typingNow(): boolean {
		return !!document.activeElement?.closest('input, textarea, select, [contenteditable="true"]');
	}

	function onIncoming(call: CallSnapshot) {
		ui.quietRing = typingNow();
		const name = caller.nameOf(call.remote.number, call.remote.name) || call.remote.number;
		announce(t('webcaller.incoming.announce', { name }), { assertive: true });
		void notifyIncoming(call, name, t('webcaller.incoming.title'));
	}

	/** Builds the non-softphone fields reported to the desktop app's tray and badges. */
	function desktopExtras(): DesktopStateExtras {
		if (sessionOver.shown)
			return { missed_calls: 0, unread_voicemails: 0, unread_chats: 0, recent_numbers: [] };
		const rows = recentRows();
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
			unread_voicemails: counts.voicemails,
			unread_chats: counts.chats,
			recent_numbers
		};
	}

	/** Connects the desktop app's bridge, when the page runs in the app (docs/apps.md) */
	function startDesktop(): () => void {
		desktopSystems.syncCapabilities();
		const bridge = desktopBridge();
		const phone = caller.phone;
		if (!bridge || !phone) return () => undefined;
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
					void counts.load();
				}
			},
			failed: (err) => ui.say(err instanceof StayedInCall ? '' : t('webcaller.call_failed')),
			askBeside: (emergency, shown) => ui.askBesideElsewhere(emergency, shown)
		});
		// An emergency call on another phone system, which only the app knows of
		const mayTake = bridge.mayTakeCall;
		phone.phone.elsewhere = mayTake
			? {
					ask: async (other) => {
						const id = other === null ? '' : safeCallId(other);
						const said = await mayTake(id).catch(() => 'unasked');
						if (said === 'unasked') ui.say(t('caller.emergency_other.elsewhere'));
						return said === 'go';
					},
					emergencyDialled: () => bridge.emergencyDialled?.()
				}
			: null;
		// Printouts of the app's fax printer open the fax sender (lib/fax/printouts.svelte.ts)
		const stopPrintouts = callerPrintouts.start(bridge);
		stopDesktopLists = () => {
			stopPrintouts();
			desktopExtrasNotify?.();
			stopDesktopLists = () => undefined;
		};
		return () => {
			stopDesktopLists();
			stopBridge();
			phone.phone.elsewhere = null;
			desktopSystems.clear();
		};
	}

	onMount(() => {
		// A narrow menu shows the mark only once the window narrows, maybe
		// while the server restarts (#2372): every file loads now, so the
		// browser has them then
		for (const file of ['logo', 'mark'])
			for (const background of ['light', 'dark'])
				new Image().src = link(`/img/brand/${file}-on-${background}.svg`);
		let offDesktop: () => void = () => undefined;
		let offFollow: () => void = () => undefined;
		let offCounts: () => void = () => undefined;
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
				offCounts = counts.follow();
				if (caller.phone) {
					caller.phone.phone.askBeside = (emergency, other, number) => ui.askBeside(emergency, other, number);
					offFollow = caller.phone.phone.subscribe((s) => ui.follow(s));
				}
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
			offCounts();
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

	// Faxes that arrive or change: the menu's count, the list, and a line about a fax that arrived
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

	// Opening a hit takes the focus out of the search field, so whoever is in it
	// as the page changes went back there meanwhile. SvelteKit takes the focus
	// away with every change of page; they go on typing (#3548).
	let typing = false;
	onNavigate(() => {
		typing = !!search && document.activeElement === search;
	});
	afterNavigate(({ from, to, type }) => {
		if (type === 'enter' || !from || !to || from.url.pathname === to.url.pathname) return;
		if (typing) {
			search?.focus({ preventScroll: true });
			return;
		}
		main?.querySelector<HTMLElement>('h1')?.focus({ preventScroll: true });
	});

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);
	const up = $derived(upCalls(snap));
	const ringing = $derived(ringingCalls(snap));
	const live = $derived(up.length > 0 || ringing.length > 0);
	const current = $derived(phone?.currentCall ?? up[0] ?? null);
	const here = $derived(page.url.pathname.replace(/\/$/, ''));
	const place = $derived(placeOf(here, viewport.layout));
	const onPhone = $derived(viewport.layout === 'phone');
	const reg = $derived(snap?.registration ?? 'off');
	/** The call covers the page: the running one large, or one that rings while the person does not type */
	const covered = $derived(current ? ui.large : ringing.length > 0 && !ui.quietRing);

	/** No call can go out without the microphone: what to do lies over the page, which keeps what was typed */
	const noMicrophone = $derived(ui.micPrompt && !live);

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

	// A number a link or the desktop app brought: into the field, ready to call
	$effect(() => {
		const n = caller.prefill;
		if (!n) return;
		caller.prefill = null;
		ui.number = n;
		ui.large = false;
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

	// Looking at the calls marks the missed calls seen, on every device of the account
	$effect(() => {
		if (place === 'calls' && missed.unseen > 0) void untrack(() => missed.seen());
	});

	// Re-report desktop tray status, unread counts and recent numbers when they change
	$effect(() => {
		void [myStatus.current, recent.calls, missed.unseen, counts.chats, counts.voicemails, caller.colleagues];
		desktopExtrasNotify?.();
	});

	function onkeydown(e: KeyboardEvent) {
		if (sessionOver.shown) return;
		const target = e.target as HTMLElement | null;
		const typing = !!target?.closest('input, textarea, select, [contenteditable="true"]');
		const onButton = !!target?.closest('button, a, [role="option"]') && !target?.closest('.np-key');
		const dialing = !ui.firstRun && !ui.micPrompt && (!onPhone || place === 'dial');
		const a = keyAction(
			{ key: e.key, ctrl: e.ctrlKey, meta: e.metaKey, alt: e.altKey, handled: e.defaultPrevented },
			{
				desktop: !onPhone,
				layer: openLayers() > 0,
				typing,
				onButton,
				ringing: ringing.length > 0,
				inCall: !!current && (!onPhone || ui.large),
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
				search?.focus();
				break;
			case 'digit':
				ui.type(a.key);
				search?.focus();
				break;
			case 'letter':
				ui.typeLetter(a.key);
				search?.focus();
				break;
			case 'tone':
				ui.tone(a.key);
				break;
			case 'erase':
				ui.erase();
				break;
			case 'enter':
				if (top) top.enter();
				// The keypad of a phone has no field: its Call button
				else document.querySelector<HTMLButtonElement>('.np-call-button')?.click();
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
		search?.focus();
	}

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

{#if sessionOver.shown}
	<EmergencyOnly />
{:else if session.ready}
	<SkipLink />
	{#if session.impersonation}<ViewingAs />{/if}
	<div class={['np-app', viewport.layout, covered && 'covered']}>
		{#if ui.firstRun}
			<main bind:this={main} id="main-content" class="setup" tabindex="-1"><FirstRun /></main>
		{:else}
			{#if !onPhone}<div class="menu">
					<SideMenu here={place} narrow={viewport.layout === 'narrow'} />
				</div>{/if}
			{#if !onPhone || (!covered && !ui.selected && (place === 'calls' || place === 'people'))}
				<header class="top"><TopField bind:this={top} bind:element={search} /></header>
			{/if}
			{#if reg === 'other_tab' || (reg === 'failed' && snap?.error)}
				<div class="np-strip" role="status">
					{#if reg === 'other_tab'}
						<span>{t('webcaller.other_tab')}</span>
						<button type="button" onclick={() => phone?.phone.takeOver()}>{t('webcaller.take_over')}</button>
					{:else if snap?.error}
						<span>{t(ERROR_KEY[snap.error])}</span>
						{#if !NO_RETRY.includes(snap.error)}
							<button type="button" onclick={() => phone?.start()}>{t('errors.try_again')}</button>
						{/if}
					{/if}
				</div>
			{/if}
			<CallHost />
			<!-- Behind a call shown large the page keeps everything, out of reach until the call makes room -->
			<main bind:this={main} id="main-content" class="np-view" tabindex="-1" inert={covered || noMicrophone}>
				{@render children()}
			</main>
			{#if noMicrophone}<div class="np-view over"><NoMicrophone /></div>{/if}
			{#if onPhone && !covered}<div class="bar"><PhoneBar here={place} /></div>{/if}
		{/if}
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
	<HelpPanel bind:open={helpOpen} docked={false} id={helpId} opener={null} />
	<SheetHost onhelp={() => (helpOpen = true)} />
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
	.np-app {
		/* The list beside its page; the field on top ends on the line between them */
		--np-list: 520px;
		--np-field: calc(var(--np-list) - 28px);
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		grid-template-rows: auto auto auto minmax(0, 1fr) auto;
		grid-template-areas:
			'menu top'
			'menu strip'
			'menu calls'
			'menu page'
			'menu bar';
		height: calc(100vh - var(--viewing-banner-h, 0px));
		height: calc(100dvh - var(--viewing-banner-h, 0px));
		overflow: hidden;
	}
	.menu {
		display: grid;
		grid-area: menu;
		min-height: 0;
	}
	.top {
		grid-area: top;
		min-width: 0;
	}
	.np-view {
		grid-area: page;
		min-width: 0;
		min-height: 0;
		overflow: auto;
		outline: none;
	}
	.over {
		z-index: 2;
		background: var(--np-bg);
	}
	.bar {
		grid-area: bar;
		min-width: 0;
	}
	.setup {
		display: grid;
		grid-area: 1 / 1 / -1 / -1;
		grid-template-columns: minmax(0, 1fr);
		place-items: start center;
		overflow: auto;
		outline: none;
	}
	@media (max-width: 1499px) {
		.np-app {
			--np-list: 440px;
		}
	}
	@media (max-width: 1099px) {
		.np-app {
			--np-list: 340px;
			--np-field: calc(var(--np-list) - var(--np-space-4));
		}
	}
	/* The sentence and its one action on one line: the button beside the words, not under them */
	.np-strip {
		display: flex;
		grid-area: strip;
		align-items: center;
		gap: var(--np-space-2) var(--np-space-4);
		min-width: 0;
		padding: var(--np-space-2) 28px;
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink-2);
	}
	.np-strip > span {
		flex: 0 1 auto;
		min-width: 0;
	}
	/* The one action of a strip: a filled pill a finger hits, no frame */
	.np-strip button,
	.start-error button {
		flex: none;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-face);
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	@media (max-width: 1099px) {
		.np-strip {
			padding-inline: var(--np-space-4);
		}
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
		.np-strip button:hover,
		.start-error button:hover {
			background: var(--np-face-hover);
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
