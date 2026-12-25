<!--
  Supervisor > Live (/supervisor/live): one live board uniting active calls,
  waiting callers, parked calls, queues, ring groups, agents and listen-in
  controls. Loads once from GET /api/supervisor/live and updates exclusively
  from /ws/console-events (no polling loop). The people (every extension
  presence.view shows: the transfer targets) load once from
  GET /api/supervisor/live/people and follow the events; each reload of the
  board brings only their calls (people_calls), so it stays small on a big
  system. A reload loads the people again once they are a minute old: no
  event says that someone was added, renamed, moved or removed.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { hangUpCall } from '#lib/api/calls.ts';
	import { parkCall, retrieveCall } from '#lib/api/parking.ts';
	import {
		addToCall,
		cancelAdd,
		connectCalls,
		divertCall,
		endMonitorSession,
		getSupervisorLiveBoard,
		holdCall,
		listMonitorQueues,
		listSupervisorLivePeople,
		mergeInto,
		resumeCall,
		setMonitorAgent,
		setMonitorMode,
		setOwnBreak,
		setOwnQueueLogin,
		transferCall,
		type Mode,
		type MonitorSession,
		type SupervisorLiveAgent,
		type SupervisorLiveBoard,
		type SupervisorLiveCall,
		type SupervisorLiveParkSlot,
		type SupervisorLivePerson,
		type SupervisorLiveWaiting
	} from '#lib/api/supervisor.ts';
	import { formatDuration, formatNumber, formatRelative, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { i18n, pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { navHasHref } from '#lib/shell/nav-model.ts';
	import { HeldPushes } from '#lib/state/held-pushes.svelte.ts';
	import { liveUpdates, markUpdated, registerPoller } from '#lib/state/live-updates.svelte.ts';
	import { can, canAny, session } from '#lib/state/session.svelte.ts';
	import CallKey from '#lib/supervisor/CallKey.svelte';
	import { queueMissed } from '#lib/caller/queuemissed.svelte.ts';
	import type { QueueMissedCall } from '#lib/api/queues.ts';
	import { goto } from '$app/navigation';
	import TransferSheet from '#lib/supervisor/TransferSheet.svelte';
	import { MODE_KEY } from '#lib/supervisor/forms.ts';
	import { listenIn } from '#lib/supervisor/listen.ts';
	import PeopleSheet from '#lib/supervisor/PeopleSheet.svelte';
	import StatusSheet from '#lib/supervisor/StatusSheet.svelte';
	import { AGENT_STATE_KEY, hasChats, ownQueueStateKey } from '#lib/queues/queues.ts';
	import type { AgentState } from '#lib/api/queues.ts';
	import {
		activeCallsForBoard,
		agentAvailability,
		agentMembership,
		agentPresenceKind,
		agentRowAction,
		applyBoardEvent,
		applyPeopleEvent,
		boardSync,
		peopleDue,
		everyPage,
		boardWaitingCount,
		callActor,
		callCounterparty,
		callTargetExtension,
		filterActiveCalls,
		filterBoardAgents,
		filterBoardPeople,
		filterWaitingCalls,
		formatTimer,
		isLiveBoardEvent,
		joinableCalls,
		longestWaitSeconds,
		otherParty,
		partyLabel,
		partyNumber,
		lineInUse,
		personPresenceKind,
		secondsLeft,
		secondsSince,
		sessionsForCall,
		shouldRefreshBoard,
		withPeopleCalls,
		waitingKey,
		waitingMarks,
		wrapUpSecondsLeft,
		type WaitingMark
	} from '#lib/supervisor/live-board.ts';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import LiveStatus from '#lib/ui/LiveStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import NewEntries from '#lib/ui/NewEntries.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { initials } from '#lib/util/display.ts';
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import SupervisorsDialog from './queues/SupervisorsDialog.svelte';
	import { allBoxes } from '#lib/api/fax.ts';
	import { faxCallAllows, faxCallLine, isFaxCall } from '#lib/fax/calls.ts';
	import FaxCallPace from '#lib/fax/FaxCallPace.svelte';

	const baseAllowed = $derived(
		session.isOwner ||
			navHasHref(session.nav, '/supervisor/live') ||
			canAny('call.view', 'queue.view', 'parking.view', 'status.edit', 'forwarding.edit')
	);
	let queueSupervisorAllowed = $state(false);
	let checkingQueueSupervisor = $state(false);
	let checkedQueueSupervisor = $state(false);
	const allowed = $derived(baseAllowed || queueSupervisorAllowed);

	$effect(() => {
		if (baseAllowed || checkedQueueSupervisor) return;
		checkingQueueSupervisor = true;
		untrack(() => {
			listMonitorQueues()
				.then((items) => {
					if (items.length > 0) queueSupervisorAllowed = true;
				})
				.catch(() => undefined)
				.finally(() => {
					checkedQueueSupervisor = true;
					checkingQueueSupervisor = false;
				});
		});
	});

	let board = $state.raw<SupervisorLiveBoard | null>(null);
	let loading = $state(true);
	let forbidden = $state(false);
	let loadError = $state<string | null>(null);
	let now = $state(Date.now());

	let callQuery = $state('');
	let agentQuery = $state('');
	let queueFilter = $state<string>('all');
	let busyKey = $state<string | null>(null);

	let activeCallsEl = $state<HTMLElement | null>(null);
	let supervisorsFor = $state<{ id: string; name: string } | null>(null);
	let peopleOpen = $state(false);
	/** The extension whose status is being set */
	let statusFor = $state('');
	const COMPACT_KEY = 'neopbx.live-compact';
	/** One line per person in the lists, remembered in this browser */
	let compact = $state(readCompact());

	function readCompact(): boolean {
		try {
			return localStorage.getItem(COMPACT_KEY) === '1';
		} catch {
			return false;
		}
	}

	function toggleCompact() {
		compact = !compact;
		try {
			localStorage.setItem(COMPACT_KEY, compact ? '1' : '0');
		} catch {
			// Only this visit then
		}
	}
	let transferState = $state<
		| { kind: 'waiting'; call: SupervisorLiveWaiting }
		| { kind: 'active' | 'add'; call: SupervisorLiveCall; actingExtensionId: string }
		| null
	>(null);

	let inFlight: AbortController | null = null;

	async function loadBoard(silent = false): Promise<void> {
		inFlight?.abort();
		const ctrl = new AbortController();
		inFlight = ctrl;
		if (!silent && !board) {
			loading = true;
			loadError = null;
		}
		try {
			const next = await getSupervisorLiveBoard(ctrl.signal);
			if (ctrl.signal.aborted) return;
			board = next;
			forbidden = false;
			loadError = null;
			markUpdated();
			// Keep queue filter valid if a queue was removed
			if (queueFilter !== 'all' && !next.queues.some((q) => q.id === queueFilter)) {
				queueFilter = 'all';
			}
		} catch (err) {
			if (ctrl.signal.aborted) return;
			if (err instanceof ApiError && err.status === 403) {
				forbidden = true;
				loadError = null;
			} else if (!silent || !board) {
				loadError = err instanceof Error && err.message ? err.message : t('supervisor.live_load_failed');
			}
		} finally {
			if (!ctrl.signal.aborted) loading = false;
		}
	}

	// At most one reload per 400 ms while changes come in, none while idle.
	// No event says that someone was added, renamed, moved or removed, so a
	// reload also loads the people again once they are a minute old.
	const sync = boardSync(() => {
		if (peopleAllowed && peopleDue(peopleLoadedAt, Date.now())) void loadPeople();
		return loadBoard(true);
	});
	function scheduleSync() {
		sync.schedule();
	}

	/* ── The people: every page once, then the events ── */

	let people = $state.raw<readonly SupervisorLivePerson[]>([]);
	// How many there are: more than loaded when the list was cut at everyPage's limit (#889)
	let peopleTotal = $state(0);
	let peopleGeneration = 0;
	let peopleLoadedAt: number | null = null;
	const peopleAllowed = $derived(!!board?.sections.people);

	async function loadPeople(): Promise<void> {
		const gen = ++peopleGeneration;
		peopleLoadedAt = Date.now();
		try {
			const page = await everyPage((offset) => listSupervisorLivePeople({ limit: 500, offset }));
			if (gen === peopleGeneration) {
				people = page.items;
				peopleTotal = page.total;
			}
		} catch {
			// The board works without them: the transfer sheet offers the agents
			if (gen === peopleGeneration) {
				people = [];
				peopleTotal = 0;
			}
		}
	}

	$effect(() => {
		if (peopleAllowed) untrack(() => void loadPeople());
		else {
			peopleGeneration++;
			peopleLoadedAt = null;
			people = [];
		}
	});

	// Everyone with the calls of the latest snapshot
	const boardPeople = $derived(board ? withPeopleCalls(people, board.people_calls) : []);
	const settable = $derived(new Set(people.filter((p) => p.may_set_status).map((p) => p.extension_id)));

	async function loadAll(): Promise<void> {
		await Promise.all([
			loadBoard(true),
			peopleAllowed ? loadPeople() : Promise.resolve(),
			queueMissed.load()
		]);
	}

	const held = new HeldPushes(() => loadAll());

	// Initial load + console event subscription (zero polling loop)
	$effect(() => {
		if (!allowed) {
			loading = false;
			return;
		}
		return untrack(() => {
			void loadBoard(false);
			void queueMissed.load();
			let followUpSoon: ReturnType<typeof setTimeout> | null = null;
			const unsubFollowUp = onConsoleEvents((event) => {
				if (!queueMissed.changes(event)) return;
				if (followUpSoon) clearTimeout(followUpSoon);
				followUpSoon = setTimeout(() => void queueMissed.load(), 500);
			});
			const unreg = registerPoller({
				refresh: () => loadAll(),
				resume: () => {
					void held.show();
				}
			});
			const unsub = onConsoleEvents((event) => {
				if (!isLiveBoardEvent(event)) return;
				if (liveUpdates.paused) {
					held.push();
					return;
				}
				if (board) {
					board = applyBoardEvent(board, event, {
						canControl: can('call.control'),
						canListen: can('call.listen')
					});
				}
				people = applyPeopleEvent(people, event);
				// Events were left out: the people may have changed too
				if (event.type === 'resync' && peopleAllowed) void loadPeople();
				if (shouldRefreshBoard(event, board)) scheduleSync();
			});
			return () => {
				sync.cancel();
				inFlight?.abort();
				unreg();
				unsub();
				unsubFollowUp();
				if (followUpSoon) clearTimeout(followUpSoon);
			};
		});
	});

	// Local 1-second clock tick for call/wait/park durations (no network requests)
	$effect(() => {
		const hasTimers =
			!!board &&
			(board.calls.length > 0 ||
				board.waiting.length > 0 ||
				board.parked.length > 0 ||
				board.queues.some((q) => q.waiting > 0) ||
				board.agents.some((a) => a.queues.some((m) => m.wrap_up_until !== null)) ||
				!!board.own_agent?.queues.some((q) => q.offered.length > 0));
		if (!hasTimers) return;
		now = Date.now();
		const id = setInterval(() => {
			now = Date.now();
		}, 1000);
		return () => clearInterval(id);
	});

	// Derived views
	const allActiveCalls = $derived(board ? activeCallsForBoard(board.calls, board.waiting) : []);
	const visibleWaiting = $derived(board ? filterWaitingCalls(board.waiting, callQuery) : []);
	const visibleActive = $derived(filterActiveCalls(allActiveCalls, callQuery));
	const visibleAgents = $derived(board ? filterBoardAgents(board.agents, queueFilter, agentQuery) : []);
	// Without a queue to watch there are no agents: the section lists people
	const peopleOnly = $derived(!!board && board.queues.length === 0 && boardPeople.length > 0);
	const visiblePeople = $derived(board && peopleOnly ? filterBoardPeople(boardPeople, agentQuery) : []);
	const selectedQueue = $derived(
		board && queueFilter !== 'all' ? (board.queues.find((q) => q.id === queueFilter) ?? null) : null
	);
	const availability = $derived(
		board ? agentAvailability(board.agents, board.queues, queueFilter) : { free: 0, total: 0 }
	);
	const longestWait = $derived(board ? longestWaitSeconds(board.waiting, board.queues, now) : 0);
	const totalWaitingCount = $derived(board ? boardWaitingCount(board.queues) : 0);

	// Standalone listen-in sessions whose target call is not in the visible active calls list
	const orphanSessions = $derived.by(() => {
		if (!board) return [] as MonitorSession[];
		const visibleIds = new Set(allActiveCalls.map((c) => c.id));
		return board.sessions.filter((s) => !visibleIds.has(s.target_call_id));
	});

	// Figure count for responsive grid
	const figureCount = $derived.by(() => {
		if (!board) return 4;
		let n = 0;
		if (board.sections.calls) n += 1;
		if (board.sections.queues) n += 1;
		if (board.sections.agents) n += 1;
		if (board.sections.parking) n += 1;
		return Math.max(1, n);
	});

	const hasLeftColumn = $derived(
		!!board &&
			(board.sections.calls ||
				board.sections.parking ||
				orphanSessions.length > 0 ||
				(board.sections.queues && visibleWaiting.length > 0))
	);
	const hasRightColumn = $derived(
		!!board && (board.sections.queues || board.sections.ring_groups || board.sections.agents)
	);

	/** The other side's name; a help line is shown as such, the server keeps no number of it */
	function counterpartyLabel(c: SupervisorLiveCall): string {
		if (c.help_line) return t('calls.help_line');
		return partyLabel(callCounterparty(c)) || t('switchboard.anonymous');
	}

	/** Who is on the call: the parties while it talks, also after a transfer, else who calls whom */
	function peopleOn(c: SupervisorLiveCall): readonly SupervisorLiveCall['from'][] {
		return c.state === 'talking' && c.parties.length > 1 ? c.parties : [c.from, callCounterparty(c)];
	}

	function callTitle(c: SupervisorLiveCall): string {
		const [first, ...others] = peopleOn(c);
		const label = (p: SupervisorLiveCall['from']) => partyLabel(p) || t('switchboard.anonymous');
		const from = first ? label(first) : t('switchboard.anonymous');
		const to = c.help_line ? t('calls.help_line') : formatWords(others.map(label));
		if (c.state === 'talking') return t('supervisor.live_call_with', { from, to });
		return t('supervisor.live_call_calling', { from, to });
	}

	// The names of the fax boxes in reach, for fax calls; read once a fax call shows
	let faxBoxNames = $state.raw(new Map<string, string>());
	let faxBoxesAsked = false;
	$effect(() => {
		if (faxBoxesAsked || !board?.calls.some((c) => isFaxCall(c))) return;
		faxBoxesAsked = true;
		allBoxes().then(
			(boxes) => (faxBoxNames = new Map(boxes.map((b) => [b.id, b.name]))),
			() => {}
		);
	});

	function callSubtitle(c: SupervisorLiveCall): string {
		// A fax call: its box and direction and how far the fax got
		if (isFaxCall(c)) return faxCallLine(c.fax, faxBoxNames.get(c.fax?.box_id ?? '') ?? '', t);
		const parts: string[] = [];
		const [first, other, third] = peopleOn(c);
		const fromNum = first ? partyNumber(first) : '';
		if (fromNum && fromNum !== first?.name) parts.push(fromNum);
		const extNum = third ? '' : other?.extension || (other?.extension_id ? other.number : '');
		if (extNum) parts.push(t('supervisor.live_ext_short', { number: extNum }));
		// The queue and the line a call came in on: a misbehaving line shows here
		if (c.queue?.name) parts.push(c.queue.name);
		if (c.trunk_name) parts.push(c.trunk_name);
		else if (!c.queue?.name && c.direction === 'internal') parts.push(t('live_calls.internal'));
		if (c.on_hold) parts.push(t('live_calls.state_on_hold'));
		else if (c.state === 'ringing') parts.push(t('live_calls.state_ringing'));
		else if (c.state === 'routing') parts.push(t('live_calls.state_routing'));
		else if (c.state === 'talking') parts.push(t('live_calls.state_talking'));
		if (c.adding) parts.push(addingLine(c.adding));
		return joinParts(parts);
	}

	const ADD_FAILED_KEY = {
		'': 'supervisor.live_add_unavailable',
		no_answer: 'supervisor.live_add_no_answer',
		busy: 'supervisor.live_add_busy',
		declined: 'supervisor.live_add_declined',
		unavailable: 'supervisor.live_add_unavailable',
		failed: 'supervisor.live_add_unavailable'
	} as const;

	/** Who rings to join the call, or why nobody joined */
	function addingLine(a: NonNullable<SupervisorLiveCall['adding']>): string {
		const name = partyLabel(a.party) || t('calls.help_line');
		return t(a.state === 'ringing' ? 'supervisor.live_ringing_at' : ADD_FAILED_KEY[a.reason], { name });
	}

	function queueNameById(id: string): string {
		return board?.queues.find((q) => q.id === id)?.name ?? '';
	}

	function agentStatusWord(a: SupervisorLivePerson): string {
		if (lineInUse(a)) {
			return t('supervisor.live_agent_on_call');
		}
		if (a.line === 'offline') return t('supervisor.live_agent_offline');
		if (a.status === 'dnd') return t('supervisor.live_agent_dnd');
		if (a.status !== 'available') return t('supervisor.live_agent_away');
		return t('supervisor.live_agent_free');
	}

	function personSubline(a: SupervisorLivePerson): string {
		const activeCall = a.calls[0];
		if (activeCall) return callLineOf(activeCall);
		const base = agentStatusWord(a);
		if (a.status_message) return `${base}, ${a.status_message}`;
		if (a.department_name) return `${base}, ${a.department_name}`;
		return base;
	}

	function callLineOf(activeCall: SupervisorLivePerson['calls'][number]): string {
		const peer = activeCall.help_line
			? t('calls.help_line')
			: activeCall.peer.name || phoneText(activeCall.peer.number) || t('switchboard.anonymous');
		const dur = formatTimer(secondsSince(activeCall.since, now));
		const key = activeCall.on_hold
			? 'switchboard.call_held'
			: activeCall.state === 'ringing' || activeCall.state === 'routing'
				? 'switchboard.call_ringing'
				: 'switchboard.call_talking';
		return t(key, { name: peer, duration: dur });
	}

	function agentSubline(a: SupervisorLiveAgent): string {
		const line = agentStateLine(a);
		const qm = queueFilter !== 'all' ? agentMembership(a, queueFilter) : null;
		// With a queue chosen, the row also says how many calls of it the agent took
		return qm && qm.answered > 0
			? `${line}, ${t(pluralKey('supervisor.live_answered_one', 'supervisor.live_answered_other', qm.answered), { count: formatNumber(qm.answered) })}`
			: line;
	}

	function agentStateLine(a: SupervisorLiveAgent): string {
		const activeCall = a.calls[0];
		if (activeCall) return callLineOf(activeCall);
		const qm = agentMembership(a, queueFilter);
		const wrapLeft = wrapUpSecondsLeft(qm, now);
		if (wrapLeft !== null && wrapLeft > 0) {
			return t('supervisor.live_wrap_up_left', { duration: formatTimer(wrapLeft) });
		}
		if (qm?.state === 'wrap_up' || qm?.state === 'ringing') {
			return t(AGENT_STATE_KEY[qm.state as AgentState]);
		}
		if (qm?.on_break) {
			const qn = queueNameById(qm.queue_id);
			return qn ? t('supervisor.live_paused_in', { name: qn }) : t('supervisor.live_agent_away');
		}
		if (qm && !qm.logged_in && (queueFilter !== 'all' || !a.queues.some((m) => m.logged_in))) {
			// Logged out by their status says why, so nobody takes them for gone
			return qm.by_status ? t('supervisor.live_logged_out_by_status') : t('switchboard.agent_off');
		}
		const base = agentStatusWord(a);
		if (a.status_message) return `${base}, ${a.status_message}`;
		if (queueFilter === 'all' && a.department_name) return `${base}, ${a.department_name}`;
		return base;
	}

	function sessionNote(s: MonitorSession): string {
		const target = s.party.name || phoneText(s.party.number);
		if (!s.own) {
			const supName = s.supervisor.name || phoneText(s.supervisor.number);
			return t('supervisor.live_other_listening', { supervisor: supName, name: target });
		}
		if (s.mode === 'whisper') return t('supervisor.live_whispering_note', { name: target });
		if (s.mode === 'barge') return t('supervisor.live_joined_note', { name: target });
		return t('supervisor.live_listening_note', { name: target });
	}

	/** Supervised-queue active call id for an agent when Active calls is hidden */
	function agentSupervisedCallId(a: SupervisorLiveAgent): string | null {
		if (!board || board.sections.calls) return null;
		const ownId = board.own_extension?.extension_id ?? '';
		if (!ownId || a.extension_id === ownId || !a.call_id) return null;
		const listens = board.queues.some(
			(q) =>
				q.may_listen &&
				(queueFilter === 'all' || q.id === queueFilter) &&
				a.queues.some((m) => m.queue_id === q.id)
		);
		return listens ? a.call_id : null;
	}

	/* ── Actions ── */

	async function onStartListenAgent(a: SupervisorLiveAgent, callId: string, mode: Mode) {
		busyKey = `listen:${callId}`;
		try {
			const started = await listenIn(callId, mode, a.name, a.extension_id);
			if (started) scheduleSync();
		} finally {
			busyKey = null;
		}
	}

	async function onStartListen(c: SupervisorLiveCall, mode: Mode) {
		const targetExt = callTargetExtension(c, board?.own_extension?.extension_id ?? '');
		const targetName = partyLabel(callCounterparty(c));
		busyKey = `listen:${c.id}`;
		try {
			const started = await listenIn(c.id, mode, targetName, targetExt);
			if (started) scheduleSync();
		} finally {
			busyKey = null;
		}
	}

	async function onSwitchMode(s: MonitorSession, mode: Mode) {
		if (s.mode === mode) return;
		busyKey = `session:${s.call_id}`;
		try {
			const updated = await setMonitorMode(s.call_id, mode);
			if (board) {
				board = { ...board, sessions: board.sessions.map((x) => (x.call_id === s.call_id ? updated : x)) };
			}
			toast.success(
				t('queue_monitor.mode_done', {
					mode: t(MODE_KEY[mode]),
					name: s.party.name || phoneText(s.party.number)
				})
			);
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('queue_monitor.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onStopSession(s: MonitorSession) {
		const partyName = s.party.name || phoneText(s.party.number);
		const supName = s.supervisor.name || phoneText(s.supervisor.number);
		const ok = await confirm({
			title: t('queue_monitor.stop_title'),
			message: t('queue_monitor.stop_confirm', { supervisor: supName, name: partyName }),
			confirmLabel: t('queue_monitor.stop'),
			danger: true
		});
		if (!ok) return;
		busyKey = `session:${s.call_id}`;
		try {
			await endMonitorSession(s.call_id);
			if (board) {
				board = { ...board, sessions: board.sessions.filter((x) => x.call_id !== s.call_id) };
			}
			toast.success(t('queue_monitor.stopped', { name: partyName }));
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('queue_monitor.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onEndCall(c: SupervisorLiveCall) {
		const from = partyLabel(c.from) || t('switchboard.anonymous');
		const to = counterpartyLabel(c);
		const ok = await confirm({
			title: t('live_calls.end_title'),
			message: t('live_calls.end_message', { from, to }),
			confirmLabel: t('live_calls.end_confirm'),
			danger: true
		});
		if (!ok) return;
		busyKey = `end:${c.id}`;
		try {
			await hangUpCall(c.id);
			toast.success(t('live_calls.ended', { from, to }));
			scheduleSync();
		} catch (err) {
			toast.error(err instanceof ApiError && err.status !== 500 ? err.message : t('live_calls.end_failed'));
		} finally {
			busyKey = null;
		}
	}

	async function onPickUpWaiting(w: SupervisorLiveWaiting) {
		const own = board?.own_extension;
		if (!own) return;
		const caller = w.from.name || phoneText(w.from.number) || t('switchboard.anonymous');
		busyKey = `pickup:${w.call_id}`;
		try {
			await divertCall(w.call_id, own.number);
			toast.success(t('switchboard.picked_up', { call: caller }));
			scheduleSync();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('switchboard.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onPickUpActiveCall(c: SupervisorLiveCall) {
		const own = board?.own_extension;
		if (!own) return;
		const caller = partyLabel(c.from) || t('switchboard.anonymous');
		busyKey = `pickup:${c.id}`;
		try {
			await divertCall(c.id, own.number);
			toast.success(t('switchboard.picked_up', { call: caller }));
			scheduleSync();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('switchboard.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	/** Runs a control of a live call and says what the server refused */
	async function control(c: SupervisorLiveCall, run: () => Promise<void>, done = ''): Promise<boolean> {
		busyKey = `control:${c.id}`;
		try {
			await run();
			if (done) toast.success(done);
			scheduleSync();
			return true;
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('switchboard.action_failed')
			);
			return false;
		} finally {
			busyKey = null;
		}
	}

	/** Who a call is with, beside the extension the person acts for */
	function withName(c: SupervisorLiveCall, actor: string): string {
		return partyLabel(otherParty(c, actor)) || t('switchboard.anonymous');
	}

	async function onParkCall(c: SupervisorLiveCall) {
		const targetExt = callActor(c) || callTargetExtension(c, board?.own_extension?.extension_id ?? '');
		const caller = partyLabel(c.from) || t('switchboard.anonymous');
		busyKey = `park:${c.id}`;
		try {
			const parked = await parkCall(c.id, targetExt);
			const slot = board?.park_slots.find((s) => s.id === parked.slot_id);
			toast.success(t('supervisor.live_parked_done', { caller, slot: slot?.number ?? parked.slot_id }));
			scheduleSync();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('supervisor.live_park_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	/** The follow-up list shows its newest few until the person asks for all */
	const FOLLOW_UP_SHOWN = 5;
	let followUpAll = $state(false);
	const followUpShown = $derived(
		followUpAll ? queueMissed.items : queueMissed.items.slice(0, FOLLOW_UP_SHOWN)
	);

	/** Takes an abandoned queue call off the team's follow-up list; Call back opens the caller with its number */
	async function onFollowUp(m: QueueMissedCall, callBack: boolean) {
		busyKey = `followup:${m.call_id}`;
		try {
			await queueMissed.handle(m, callBack);
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			if (callBack) await goto(link(`/phone?dial=${encodeURIComponent(m.number)}`));
		} catch (err) {
			toast.error(err instanceof ApiError && err.status !== 500 ? err.message : t('errors.try_again'));
		} finally {
			busyKey = null;
		}
	}

	async function onRetrieveParked(slotId: string, callId: string, callerName: string) {
		busyKey = `retrieve:${callId}`;
		try {
			await retrieveCall(slotId, callId);
			toast.success(t('parking.take_done', { name: callerName }));
			scheduleSync();
		} catch (err) {
			toast.error(err instanceof ApiError && err.status !== 500 ? err.message : t('parking.take_failed'));
		} finally {
			busyKey = null;
		}
	}

	function openTransferForCall(c: SupervisorLiveCall) {
		const actingExtensionId =
			callActor(c) || callTargetExtension(c, board?.own_extension?.extension_id ?? '');
		transferState = { kind: 'active', call: c, actingExtensionId };
	}

	/** The calls the transfer sheet offers to connect with: those of someone on this one */
	const transferOthers = $derived.by(() => {
		const s = transferState;
		if (!board || s?.kind !== 'active') return [];
		return joinableCalls(board.calls, s.call).map((x) => ({
			id: x.call.id,
			// Who is connected with whom: the person on both calls leaves them
			from: withName(s.call, x.actor),
			label: withName(x.call, x.actor),
			actor: x.actor
		}));
	});

	async function onConnect(otherId: string, label: string) {
		const s = transferState;
		const other = transferOthers.find((o) => o.id === otherId);
		if (s?.kind !== 'active' || !other) return;
		const ok = await control(
			s.call,
			() => connectCalls(s.call.id, other.actor, otherId),
			t('supervisor.transfer_done', { call: other.from, target: label })
		);
		if (ok) transferState = null;
	}

	async function onTransferSelect(number: string, targetLabel: string) {
		const current = transferState;
		if (!current) return;
		busyKey = 'transfer';
		try {
			if (current.kind === 'add') {
				await addToCall(current.call.id, current.actingExtensionId, number);
			} else if (current.kind === 'waiting') {
				const caller =
					current.call.from.name || phoneText(current.call.from.number) || t('switchboard.anonymous');
				await divertCall(current.call.call_id, number);
				toast.success(t('switchboard.sent_done', { call: caller, name: targetLabel }));
			} else if (current.call.state !== 'talking') {
				const caller = partyLabel(current.call.from) || t('switchboard.anonymous');
				await divertCall(current.call.id, number);
				toast.success(t('switchboard.sent_done', { call: caller, name: targetLabel }));
			} else {
				const caller = withName(current.call, current.actingExtensionId);
				await transferCall(current.call.id, current.actingExtensionId, number);
				toast.success(t('supervisor.transfer_done', { call: caller, target: targetLabel }));
			}
			transferState = null;
			scheduleSync();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('supervisor.transfer_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onToggleAgentBreak(queueId: string, a: SupervisorLiveAgent, onBreak: boolean) {
		busyKey = `agent:${a.extension_id}`;
		try {
			await setMonitorAgent(queueId, a.extension_id, { on_break: onBreak });
			toast.success(
				t(onBreak ? 'queue_monitor.break_started' : 'queue_monitor.break_ended', { name: a.name })
			);
			await loadBoard(true);
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('queue_monitor.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	/** A slot with what decides where to park: "770 Front desk, 2 calls, back after 2 min" */
	function slotLine(s: SupervisorLiveParkSlot): string {
		return t(pluralKey('supervisor.live_slot_line_one', 'supervisor.live_slot_line_other', s.capacity), {
			slot: `${s.number} ${s.name}`,
			count: formatNumber(s.capacity),
			duration: formatDuration(s.timeout_seconds)
		});
	}

	function waitingPlace(w: SupervisorLiveWaiting): string {
		const name = w.queue?.name ?? '';
		return w.position !== null
			? t('supervisor.live_waiting_on_place', { name, position: formatNumber(w.position) })
			: t('supervisor.live_waiting_on', { name });
	}

	const MARK_KEY: Record<WaitingMark, string> = {
		sla: 'queues.caller_sla',
		priority: 'queues.caller_priority',
		callback: 'queues.caller_callback'
	};

	/** A queue's chats beside its calls, '' while it has none (#523) */
	function queueChats(q: SupervisorLiveBoard['queues'][number]): string {
		const c = q.chats;
		if (!hasChats(c)) return '';
		const values = { waiting: formatNumber(c.waiting), taken: formatNumber(c.taken) };
		return c.service_level_percent !== null
			? t('supervisor.live_queue_chats_sla', { ...values, percent: formatNumber(c.service_level_percent) })
			: t('supervisor.live_queue_chats', values);
	}

	function queueCounts(q: SupervisorLiveBoard['queues'][number]): string {
		const values = { answered: formatNumber(q.answered), abandoned: formatNumber(q.abandoned) };
		return q.service_level_percent !== null
			? t('queue_monitor.day_sla', { ...values, percent: formatNumber(q.service_level_percent) })
			: t('queue_monitor.day', values);
	}

	async function onToggleAgentLogin(queueId: string, a: SupervisorLiveAgent, loggedIn: boolean) {
		busyKey = `agent:${a.extension_id}`;
		try {
			await setMonitorAgent(queueId, a.extension_id, { logged_in: loggedIn });
			toast.success(
				t(loggedIn ? 'queues.agent_logged_in_done' : 'queues.agent_logged_out_done', { name: a.name })
			);
			await loadBoard(true);
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('queue_monitor.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onOwnQueueLogin(queueId: string, queueName: string, loggedIn: boolean) {
		busyKey = `own-q:${queueId}`;
		try {
			await setOwnQueueLogin(queueId, loggedIn);
			toast.success(
				t(loggedIn ? 'switchboard.logged_in_done' : 'switchboard.logged_out_done', { name: queueName })
			);
			await loadBoard(true);
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('switchboard.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}

	async function onOwnBreak(onBreak: boolean) {
		busyKey = 'own-break';
		try {
			await setOwnBreak(onBreak);
			toast.success(t(onBreak ? 'switchboard.break_started' : 'switchboard.break_ended'));
			await loadBoard(true);
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.status !== 500 ? err.message : t('switchboard.action_failed')
			);
		} finally {
			busyKey = null;
		}
	}
</script>

<!-- Listen, whisper or join on a call one listens to already, and Stop -->
{#snippet modeKeys(sess: MonitorSession)}
	{@const busy = busyKey === `session:${sess.call_id}`}
	<div
		class="mode-group"
		role="group"
		aria-label={t('queue_monitor.mode_for', { name: sess.party.name || phoneText(sess.party.number) })}
	>
		<CallKey
			icon="volume_up"
			label={t('supervisor.mode_listen')}
			pressed={sess.mode === 'listen'}
			disabled={busy}
			onclick={() => void onSwitchMode(sess, 'listen')}
		/>
		<CallKey
			icon="mic"
			label={t('supervisor.live_whisper_short')}
			pressed={sess.mode === 'whisper'}
			disabled={busy}
			onclick={() => void onSwitchMode(sess, 'whisper')}
		/>
		<CallKey
			icon="call_merge"
			label={t('supervisor.live_join')}
			pressed={sess.mode === 'barge'}
			disabled={busy}
			onclick={() => void onSwitchMode(sess, 'barge')}
		/>
	</div>
	<CallKey
		icon="close"
		label={t('supervisor.live_stop')}
		disabled={busy}
		onclick={() => void onStopSession(sess)}
	/>
{/snippet}

{#if (!allowed && !checkingQueueSupervisor) || forbidden}
	<NoAccess />
{:else}
	<div class="page page-wide live-page">
		<div class="page-head">
			<h1>{t('supervisor.live_title')}</h1>
			<div class="page-actions">
				{#if board}
					{#if liveUpdates.paused}
						<span class="status-label warn">
							<span class="pm pm-offline" aria-hidden="true"></span>
							{t('live.paused')}
						</span>
					{:else if !board.live}
						<span class="status-label warn">
							<span class="pm pm-offline" aria-hidden="true"></span>
							{t('supervisor.live_status_offline')}
						</span>
					{/if}
					{#if board.sections.wallboards}
						<a class="head-link" href={link('/supervisor/wallboard')}>{t('supervisor.live_wallboard')}</a>
					{/if}
				{/if}
			</div>
			{#if liveUpdates.paused}
				<LiveStatus />
			{/if}
		</div>

		<NewEntries {held} focus={() => activeCallsEl} />

		{#if loading && !board}
			<div class="figures" style="--fig-cols: 4" aria-busy="true">
				{#each [0, 1, 2, 3] as idx (idx)}
					<div class="figure">
						<span class="skel-bar skel-val"></span>
						<span class="skel-bar skel-lbl"></span>
					</div>
				{/each}
			</div>
			<div class="live-board">
				<div class="live-col">
					<div class="skel-card"></div>
					<div class="skel-card"></div>
				</div>
				<div class="live-col">
					<div class="skel-row"></div>
					<div class="skel-row"></div>
					<div class="skel-row"></div>
				</div>
			</div>
		{:else if loadError && !board}
			<div role="alert">
				<AttentionRow
					tone="critical"
					title={t('supervisor.live_load_failed')}
					detail={loadError !== t('supervisor.live_load_failed') ? loadError : undefined}
					action={t('errors.try_again')}
					onclick={() => void loadBoard(false)}
				/>
			</div>
		{:else if board}
			<div class="figures" style={`--fig-cols: ${figureCount}`} aria-label={t('supervisor.live_title')}>
				{#if board.sections.calls}
					<div class="figure">
						<span class="figure-val num">
							{#if allActiveCalls.length > 0}<span class="pm pm-available" aria-hidden="true"></span>{/if}
							{allActiveCalls.length}
						</span>
						<span class="figure-label">{t('supervisor.live_active_calls')}</span>
					</div>
				{/if}
				{#if board.sections.queues}
					<div class="figure">
						<span class={['figure-val', 'num', totalWaitingCount > 0 && 'warn']}>{totalWaitingCount}</span>
						<span class="figure-label">
							{#if totalWaitingCount > 0}
								{t('supervisor.live_waiting_longest', { duration: formatTimer(longestWait) })}
							{:else}
								{t('supervisor.live_waiting_badge')}
							{/if}
						</span>
					</div>
				{/if}
				{#if board.sections.agents}
					<div class="figure">
						<span class="figure-val num">
							{t('supervisor.live_agents_ratio', { free: availability.free, total: availability.total })}
						</span>
						<span class="figure-label">
							{selectedQueue
								? t('supervisor.live_queue_agents_free', { name: selectedQueue.name })
								: t('supervisor.live_agents_free')}
						</span>
					</div>
				{/if}
				{#if board.sections.parking}
					<div class="figure">
						<span class="figure-val num">{board.parked.length}</span>
						<span class="figure-label">{t('supervisor.live_parked_calls')}</span>
					</div>
				{/if}
			</div>

			<div class={['live-board', (!hasLeftColumn || !hasRightColumn) && 'single-col']}>
				{#if hasLeftColumn}
					<div class="live-col">
						{#if orphanSessions.length > 0}
							<section class="board-section" aria-labelledby="sec-sessions">
								<div class="board-section-head">
									<h2 id="sec-sessions" class="board-section-title">{t('queue_monitor.sessions_title')}</h2>
								</div>
								<div class="call-stack">
									{#each orphanSessions as s (s.call_id)}
										<div class="call-card">
											<div class="call-card-top">
												<div class="call-parties">
													<strong>{s.party.name || phoneText(s.party.number)}</strong>
													<span class="num">{sessionNote(s)}</span>
												</div>
												<div class="call-timer-col">
													<span class="call-timer num">{formatTimer(secondsSince(s.started_at, now))}</span>
												</div>
											</div>
											{#if s.own}
												<div class="call-actions-row">
													{@render modeKeys(s)}
												</div>
											{/if}
										</div>
									{/each}
								</div>
							</section>
						{/if}

						{#if board.sections.queues && visibleWaiting.length > 0}
							<section class="board-section" aria-labelledby="sec-waiting">
								<div class="board-section-head">
									<h2 id="sec-waiting" class="board-section-title">{t('supervisor.live_waiting_title')}</h2>
								</div>
								<div class="call-stack">
									{#each visibleWaiting as w (waitingKey(w))}
										{@const formattedFromNum = phoneText(w.from.number)}
										{@const caller = w.from.name || formattedFromNum || t('switchboard.anonymous')}
										{@const targetText = w.queue
											? waitingPlace(w)
											: t('supervisor.live_ringing_at', {
													name: w.to.name || phoneText(w.to.number)
												})}
										{@const marks = waitingMarks(w)}
										<div class="call-card waiting-card" data-call-id={w.call_id}>
											<div class="call-card-top">
												<div class="call-parties">
													<strong>{caller}</strong>
													<span class="num">
														{formattedFromNum && formattedFromNum !== caller
															? `${formattedFromNum}, `
															: ''}{targetText}
													</span>
													{#if marks.length > 0}
														<span class="wait-marks">
															{#each marks as m (m)}
																<span class={['wait-mark', m === 'sla' && 'warn']}
																	>{#if m === 'sla'}<Icon name="warning" />{/if}{t(MARK_KEY[m])}</span
																>
															{/each}
														</span>
													{/if}
												</div>
												<div class="call-timer-col">
													<span class="call-timer warn num">{formatTimer(secondsSince(w.since, now))}</span>
												</div>
											</div>
											{#if w.may_divert && w.call_id}
												<div class="call-actions-row">
													{#if board.own_extension}
														<CallKey
															icon="call"
															tone="lime"
															label={t('switchboard.pick_up')}
															disabled={busyKey === `pickup:${w.call_id}`}
															onclick={() => void onPickUpWaiting(w)}
														/>
													{/if}
													<CallKey
														icon="phone_forwarded"
														label={t('supervisor.live_transfer')}
														onclick={() => (transferState = { kind: 'waiting', call: w })}
													/>
												</div>
											{/if}
										</div>
									{/each}
								</div>
							</section>
						{/if}

						{#if board.sections.calls}
							<section class="board-section" aria-labelledby="sec-active" bind:this={activeCallsEl}>
								<div class="board-section-head">
									<h2 id="sec-active" class="board-section-title">{t('supervisor.live_active_calls')}</h2>
									{#if board.calls.length > 0 || callQuery}
										<div class="head-search">
											<label class="sr-only" for="live-calls-search">{t('live_calls.search')}</label>
											<input
												id="live-calls-search"
												type="search"
												bind:value={callQuery}
												placeholder={t('live_calls.search')}
												autocomplete="off"
											/>
										</div>
									{/if}
								</div>

								{#if visibleActive.length > 0}
									<div class="call-stack">
										{#each visibleActive as c (c.id)}
											{@const fax = isFaxCall(c)}
											<!-- A fax call has no listening in: the server ends it when a call turns into a fax -->
											{@const callSessions = fax ? [] : sessionsForCall(board.sessions, c.id)}
											{@const ownSess = callSessions.find((s) => s.own) ?? null}
											{@const otherSess = callSessions.filter((s) => !s.own)}
											{@const actor = fax ? '' : callActor(c)}
											{@const two = c.parties.length === 2}
											{@const joinable = joinableCalls(board.calls, c)}
											{@const held = !!c.held_by && c.control_extension_ids.includes(c.held_by.extension_id)}
											{@const busy = busyKey === `control:${c.id}`}
											{@const hasActions =
												!!ownSess || (c.may_listen && !fax) || c.may_control || (c.may_park && !fax)}
											<article
												class={['call-card', c.emergency && 'emergency-card', fax && 'fax-card']}
												data-call-id={c.id}
											>
												<div class="call-card-top">
													<div class="call-parties">
														{#if c.emergency}<Status
																tone="danger"
																label={t('calls.direction_emergency')}
															/>{/if}
														{#if fax}<span class="fax-kind"><Icon name="fax" />{t('fax.call_fax')}</span>{/if}
														<strong>{callTitle(c)}</strong>
														<span class="num">{callSubtitle(c)}</span>
														{#if fax}<FaxCallPace fax={c.fax} />{/if}
													</div>
													<div class="call-timer-col">
														<span class="call-timer num">
															{formatTimer(secondsSince(c.answered_at ?? c.started_at, now))}
														</span>
														{#if c.recording && !fax}
															<span class="rec-pill">
																<span class="rec-dot" aria-hidden="true"></span>
																{t('supervisor.live_recording')}
															</span>
														{/if}
													</div>
												</div>

												{#if ownSess}
													<p class="supervising-note">{sessionNote(ownSess)}</p>
												{:else if otherSess[0]}
													<p class="supervising-note other">{sessionNote(otherSess[0])}</p>
												{/if}
												{#if hasActions}
													<div class="call-actions-row">
														{#if ownSess}
															{@render modeKeys(ownSess)}
														{:else if c.may_listen && faxCallAllows(c, 'listen')}
															<CallKey
																icon="volume_up"
																label={t('supervisor.mode_listen')}
																disabled={busyKey === `listen:${c.id}`}
																onclick={() => void onStartListen(c, 'listen')}
															/>
															<CallKey
																icon="mic"
																label={t('supervisor.live_whisper_short')}
																disabled={busyKey === `listen:${c.id}`}
																onclick={() => void onStartListen(c, 'whisper')}
															/>
															<CallKey
																icon="call_merge"
																label={t('supervisor.live_join')}
																disabled={busyKey === `listen:${c.id}`}
																onclick={() => void onStartListen(c, 'barge')}
															/>
														{/if}
														{#if !faxCallAllows(c, 'transfer')}
															<!-- A fax call: holding, moving or listening in would break it -->
														{:else if c.may_control && (c.state === 'ringing' || c.state === 'routing') && !c.emergency && c.direction !== 'outbound'}
															{#if board.own_extension}
																<CallKey
																	icon="call"
																	tone="lime"
																	label={t('switchboard.pick_up')}
																	disabled={busyKey === `pickup:${c.id}`}
																	onclick={() => void onPickUpActiveCall(c)}
																/>
															{/if}
															<CallKey
																icon="phone_forwarded"
																label={t('supervisor.live_transfer')}
																onclick={() => openTransferForCall(c)}
															/>
														{:else if actor}
															{#if held}
																<CallKey
																	icon="play_arrow"
																	label={t('caller.call.resume')}
																	disabled={busy}
																	onclick={() => void control(c, () => resumeCall(c.id, actor))}
																/>
															{:else if !c.on_hold}
																<CallKey
																	icon="pause"
																	label={t('caller.call.hold')}
																	disabled={busy}
																	onclick={() => void control(c, () => holdCall(c.id, actor))}
																/>
															{/if}
															{#if two}
																<CallKey
																	icon="phone_forwarded"
																	label={t('supervisor.live_transfer')}
																	disabled={busy}
																	onclick={() => openTransferForCall(c)}
																/>
															{/if}
														{/if}
														{#if c.may_park && two && c.state === 'talking' && faxCallAllows(c, 'park')}
															<CallKey
																park
																label={t('supervisor.live_park')}
																disabled={busyKey === `park:${c.id}`}
																onclick={() => void onParkCall(c)}
															/>
														{/if}
														{#if actor && c.adding?.state === 'ringing'}
															<CallKey
																icon="close"
																label={t('supervisor.live_add_stop')}
																disabled={busy}
																onclick={() => void control(c, () => cancelAdd(c.id, actor))}
															/>
														{:else if actor && two && !c.emergency}
															<CallKey icon="more_vert" label={t('phone.more')} disabled={busy}>
																{#snippet menu()}
																	<MenuItem
																		onselect={() =>
																			(transferState = { kind: 'add', call: c, actingExtensionId: actor })}
																	>
																		{t('caller.call.add')}
																	</MenuItem>
																	{#each joinable as other (other.call.id)}
																		<MenuItem
																			onselect={() =>
																				void control(c, () => mergeInto(c.id, other.actor, other.call.id))}
																		>
																			{t('supervisor.live_merge_with', {
																				name: withName(other.call, other.actor)
																			})}
																		</MenuItem>
																	{/each}
																{/snippet}
															</CallKey>
														{/if}
														{#if c.may_control}
															<CallKey
																icon="call_end"
																tone="red"
																label={t('supervisor.live_end')}
																disabled={busyKey === `end:${c.id}`}
																onclick={() => void onEndCall(c)}
															/>
														{/if}
													</div>
												{/if}
											</article>
										{/each}
									</div>
								{:else if callQuery}
									<p class="empty-line">{t('live_calls.none_match')}</p>
								{:else if visibleWaiting.length === 0}
									<p class="empty-line">{t('live_calls.empty')}</p>
								{/if}
							</section>
						{/if}

						{#if board.sections.parking}
							<section class="board-section" aria-labelledby="sec-parked">
								<div class="board-section-head">
									<h2 id="sec-parked" class="board-section-title">{t('supervisor.live_parked_calls')}</h2>
									{#if board.may_edit_parking}
										<a class="head-link" href={link('/admin/devices/parking')}>
											{t('supervisor.live_manage_slots')}
										</a>
									{/if}
								</div>

								{#if board.parked.length > 0}
									<div class="call-stack">
										{#each board.parked as pk (pk.call_id)}
											{@const caller =
												pk.party.name || phoneText(pk.party.number) || t('switchboard.anonymous')}
											{@const parker = [pk.parker.name || phoneText(pk.parker.number), pk.parker.extension]
												.filter(Boolean)
												.join(' ')}
											<div class="call-card parked-card">
												<div class="call-card-top">
													<div class="call-parties">
														<strong class="num">
															{t('supervisor.live_slot_caller', { slot: pk.slot_number, caller })}
														</strong>
														<span>{t('supervisor.live_parked_by', { name: parker })}</span>
														<span class="num">
															{t('supervisor.live_comes_back', {
																duration: formatTimer(secondsLeft(pk.returns_at, now))
															})}
														</span>
													</div>
													<div class="call-timer-col">
														<span class="call-timer num">
															{formatTimer(secondsSince(pk.parked_at, now))}
														</span>
													</div>
												</div>
												{#if pk.may_retrieve}
													<div class="call-actions-row">
														<CallKey
															icon="call"
															tone="lime"
															label={t('switchboard.pick_up')}
															disabled={busyKey === `retrieve:${pk.call_id}`}
															onclick={() => void onRetrieveParked(pk.slot_id, pk.call_id, caller)}
														/>
													</div>
												{/if}
											</div>
										{/each}
									</div>
								{:else}
									<p class="empty-line">{t('parking.waiting_empty')}</p>
								{/if}
								{#if board.park_slots.length > 0}
									<ul class="slots-list">
										{#each board.park_slots as slot (slot.id)}
											<li class="num">{slotLine(slot)}</li>
										{/each}
									</ul>
								{/if}
								{#if board.park_codes?.park_code && board.park_codes.retrieve_code && board.park_slots.length > 0}
									<p class="slots-codes num">
										{t('supervisor.live_park_codes', {
											park: board.park_codes.park_code,
											retrieve: board.park_codes.retrieve_code
										})}
									</p>
								{/if}
							</section>
						{/if}
						{#if queueMissed.items.length > 0}
							<section class="board-section" aria-labelledby="sec-followup">
								<div class="board-section-head">
									<h2 id="sec-followup" class="board-section-title">
										{t('supervisor.live_followup_title')}
									</h2>
								</div>
								<div class="call-stack">
									{#each followUpShown as m (m.call_id)}
										{@const who = m.name || (m.number ? phoneText(m.number) : t('switchboard.anonymous'))}
										<div class="call-card">
											<div class="call-card-top">
												<div class="call-parties">
													<strong class="num">{who}</strong>
													<span class="num">
														{t('caller.recent.queue_waited', {
															queue: m.queue.name || m.queue.number,
															time: formatTimer(Math.round(m.waited_ms / 1000))
														})}
													</span>
												</div>
												<div class="call-timer-col">
													<span class="call-when">{formatRelative(m.started_at, { now })}</span>
												</div>
											</div>
											<div class="call-actions-row">
												{#if m.number}
													<CallKey
														icon="call"
														tone="lime"
														label={t('supervisor.call_detail_call_back')}
														disabled={busyKey === `followup:${m.call_id}`}
														onclick={() => void onFollowUp(m, true)}
													/>
												{/if}
												<CallKey
													icon="check"
													label={t('caller.recent.mark_handled')}
													disabled={busyKey === `followup:${m.call_id}`}
													onclick={() => void onFollowUp(m, false)}
												/>
											</div>
										</div>
									{/each}
								</div>
								{#if !followUpAll && queueMissed.items.length > FOLLOW_UP_SHOWN}
									<button type="button" class="head-link show-all" onclick={() => (followUpAll = true)}>
										{t('settings_ui.show_all_changes', { count: formatNumber(queueMissed.items.length) })}
									</button>
								{/if}
							</section>
						{/if}
					</div>
				{/if}

				{#if hasRightColumn}
					<div class="live-col">
						{#if board.sections.queues || board.sections.ring_groups}
							<section class="board-section" aria-labelledby="sec-queues">
								<div class="board-section-head">
									<h2 id="sec-queues" class="board-section-title">{t('supervisor.live_queues_title')}</h2>
								</div>
								{#if board.queues.length > 0 || board.ring_groups.length > 0}
									<div class="rail-list">
										{#each board.queues as q (q.id)}
											{@const selected = queueFilter === q.id}
											<div class={['rail-row', 'queue-row', selected && 'is-selected']}>
												<button
													type="button"
													class="row-main row-pick"
													aria-expanded={selected}
													aria-controls={`queue-detail-${q.id}`}
													onclick={() => (queueFilter = selected ? 'all' : q.id)}
												>
													<span class="row-title-line">
														<span class="row-title">{q.name}</span>
														<span class="row-ext num">{q.number}</span>
													</span>
													<span class="row-sub num">
														{#if q.service_level_percent !== null}
															{t('supervisor.live_queue_summary_sla', {
																waiting: q.waiting,
																free: q.free_agents,
																percent: q.service_level_percent
															})}
														{:else}
															{t('supervisor.live_queue_summary', {
																waiting: q.waiting,
																free: q.free_agents
															})}
														{/if}
													</span>
													{#if hasChats(q.chats)}
														<span class="row-sub num">{queueChats(q)}</span>
													{/if}
												</button>
												<div class="row-end-group">
													{#if q.waiting > 0}
														<span class="status-label warn">{t('supervisor.live_waiting_badge')}</span>
													{:else if q.free_agents > 0}
														<span class="status-label ok">{t('supervisor.live_clear')}</span>
													{:else}
														<span class="status-label">{t('supervisor.live_no_agents_free')}</span>
													{/if}
													{#if q.may_edit_supervisors}
														<Button size="sm" onclick={() => (supervisorsFor = { id: q.id, name: q.name })}>
															{t('queue_monitor.supervisors')}
														</Button>
													{/if}
												</div>
												{#if selected}
													<p class="queue-detail num" id={`queue-detail-${q.id}`}>{queueCounts(q)}</p>
												{/if}
											</div>
										{/each}

										{#each board.ring_groups as rg (rg.id)}
											<div class="rail-row queue-row">
												<div class="row-main">
													<span class="row-title-line">
														<span class="row-title">{rg.name}</span>
														<span class="row-ext num">{rg.number}</span>
													</span>
													<span class="row-sub num">
														{t('supervisor.live_ring_group_summary', { free: rg.free_members })}
													</span>
												</div>
												<div class="row-end-group">
													<span class={['status-label', rg.free_members > 0 && 'ok']}>
														{rg.free_members > 0 ? t('supervisor.live_clear') : t('supervisor.live_busy')}
													</span>
												</div>
											</div>
										{/each}
									</div>
								{:else}
									<p class="empty-line">{t('supervisor.live_no_queues')}</p>
								{/if}
							</section>
						{/if}

						{#if board.sections.agents}
							<section class="board-section" aria-labelledby="sec-agents">
								<div class="board-section-head">
									<h2 id="sec-agents" class="board-section-title">
										{peopleOnly ? t('supervisor.live_people') : t('supervisor.live_agents_title')}
									</h2>
									{#if boardPeople.length > 0 && !peopleOnly}
										<button type="button" class="head-link head-btn" onclick={() => (peopleOpen = true)}>
											{t('supervisor.live_people')}
										</button>
									{/if}
									<button
										type="button"
										class="head-link head-btn"
										aria-pressed={compact}
										onclick={toggleCompact}
									>
										{t('supervisor.live_compact')}
									</button>
									{#if board.queues.length > 0}
										<div class="agent-chips" role="group" aria-label={t('supervisor.live_queues_title')}>
											{#each board.queues as q (q.id)}
												<button
													type="button"
													class="chip"
													aria-pressed={queueFilter === q.id}
													onclick={() => (queueFilter = q.id)}
												>
													{q.name}
												</button>
											{/each}
											<button
												type="button"
												class="chip"
												aria-pressed={queueFilter === 'all'}
												onclick={() => (queueFilter = 'all')}
											>
												{t('supervisor.live_everyone')}
											</button>
										</div>
									{/if}
								</div>

								{#if board.own_agent && board.own_agent.queues.length > 0}
									<div class="own-agent-bar" aria-label={t('switchboard.agent_title')}>
										<div class="own-agent-head">
											<span class="own-agent-title">{t('switchboard.agent_title')}</span>
											<Button
												size="sm"
												disabled={busyKey === 'own-break'}
												onclick={() => void onOwnBreak(!board?.own_agent?.on_break)}
											>
												{board.own_agent.on_break ? t('switchboard.end_break') : t('switchboard.start_break')}
											</Button>
										</div>
										<ul class="own-queue-list">
											{#each board.own_agent.queues as aq (aq.queue_id)}
												<li class="own-queue-item">
													<span class="own-queue-main">
														<span class="own-queue-name">
															{aq.name}
															<span class="row-ext num">{aq.number}</span>
														</span>
														<span class="own-queue-sub num">
															{joinParts([
																t(ownQueueStateKey(aq)),
																aq.waiting !== null
																	? t(
																			pluralKey(
																				'switchboard.queue_waiting_one',
																				'switchboard.queue_waiting_other',
																				aq.waiting
																			),
																			{ count: formatNumber(aq.waiting) }
																		)
																	: ''
															])}
														</span>
														{#each aq.offered as o (o.since + o.number)}
															<span class="own-queue-offered num">
																{t('switchboard.offered', {
																	name: o.name || phoneText(o.number) || t('switchboard.anonymous'),
																	duration: formatTimer(secondsSince(o.since, now))
																})}
															</span>
														{/each}
													</span>
													<Button
														size="sm"
														disabled={busyKey === `own-q:${aq.queue_id}`}
														onclick={() => void onOwnQueueLogin(aq.queue_id, aq.name, !aq.logged_in)}
													>
														{aq.logged_in ? t('switchboard.log_out') : t('switchboard.log_in')}
													</Button>
												</li>
											{/each}
										</ul>
									</div>
								{/if}

								{#if board.agents.length > 5 || visiblePeople.length > 5 || agentQuery}
									<div class="agent-search">
										<label class="sr-only" for="live-agents-search">{t('switchboard.search')}</label>
										<input
											id="live-agents-search"
											type="search"
											bind:value={agentQuery}
											placeholder={t('switchboard.search')}
											autocomplete="off"
										/>
									</div>
								{/if}

								{#if peopleOnly}
									{#if peopleTotal > people.length}
										<p class="slots-codes num">
											{t('supervisor.people_cut', {
												shown: formatNumber(people.length),
												total: formatNumber(peopleTotal)
											})}
										</p>
									{/if}
									{#if visiblePeople.length > 0}
										<div
											class={['rail-list agents-list', compact && 'compact']}
											role="region"
											aria-label={t('supervisor.live_people')}
										>
											{#each visiblePeople as p (p.extension_id)}
												<div class="rail-row agent-row" data-extension={p.number}>
													<span class="rail-avatar" aria-hidden="true">
														{initials(p.name, i18n.lang)}<AvatarPicture number={p.number} />
														<span class={`pm pm-${personPresenceKind(p)}`}></span>
													</span>
													<div class="row-main">
														<span class="row-title-line">
															{#if p.may_open_status}
																<a
																	class="agent-link"
																	href={link(`/supervisor/live/statuses/${p.extension_id}`)}
																>
																	{p.name}
																</a>
															{:else}
																<span class="row-title">{p.name}</span>
															{/if}
															<span class="row-ext num">{p.number}</span>
														</span>
														<span class="row-sub">{personSubline(p)}</span>
													</div>
													{#if p.may_set_status}
														<Button size="sm" onclick={() => (statusFor = p.extension_id)}>
															{t('forwarding.set_status')}
														</Button>
													{/if}
												</div>
											{/each}
										</div>
									{:else}
										<p class="empty-line">{t('switchboard.none_match')}</p>
									{/if}
								{:else if visibleAgents.length > 0}
									<div
										class={['rail-list agents-list', compact && 'compact']}
										role="region"
										aria-label={t('supervisor.live_agents_title')}
									>
										{#each visibleAgents as a (a.extension_id)}
											{@const kind = agentPresenceKind(a, queueFilter)}
											{@const action = agentRowAction(a, queueFilter)}
											{@const managed = a.queues.filter(
												(m) => m.may_change && (queueFilter === 'all' || m.queue_id === queueFilter)
											)}
											{@const onBreak = a.queues.some((m) => m.on_break)}
											{@const supCallId = agentSupervisedCallId(a)}
											<div class="rail-row agent-row" data-extension={a.number}>
												<span class="rail-avatar" aria-hidden="true">
													{initials(a.name, i18n.lang)}<AvatarPicture number={a.number} />
													<span class={`pm pm-${kind}`}></span>
												</span>
												<div class="row-main">
													<span class="row-title-line">
														{#if a.may_open_status}
															<a
																class="agent-link"
																href={link(`/supervisor/live/statuses/${a.extension_id}`)}
															>
																{a.name}
															</a>
														{:else}
															<span class="row-title">{a.name}</span>
														{/if}
														<span class="row-ext num">{a.number}</span>
													</span>
													<span class="row-sub">{agentSubline(a)}</span>
												</div>
												<div class="agent-actions">
													{#if managed.length > 0 || supCallId || a.may_set_status}
														{#if action}
															<Button
																size="sm"
																disabled={busyKey === `agent:${a.extension_id}`}
																onclick={() =>
																	void (action.kind === 'log_in'
																		? onToggleAgentLogin(action.queueId, a, true)
																		: onToggleAgentBreak(action.queueId, a, action.kind === 'pause'))}
															>
																{action.kind === 'log_in'
																	? t('switchboard.log_in')
																	: action.kind === 'resume'
																		? t('supervisor.live_resume')
																		: t('supervisor.live_pause')}
															</Button>
														{/if}
														<MenuButton kebab label={t('queue_monitor.actions_for', { name: a.name })}>
															{#if supCallId}
																<MenuItem onselect={() => void onStartListenAgent(a, supCallId, 'listen')}>
																	{t('supervisor.mode_listen')}
																</MenuItem>
																<MenuItem onselect={() => void onStartListenAgent(a, supCallId, 'whisper')}>
																	{t('supervisor.live_whisper_short')}
																</MenuItem>
																<MenuItem onselect={() => void onStartListenAgent(a, supCallId, 'barge')}>
																	{t('supervisor.live_join')}
																</MenuItem>
															{/if}
															{#if action && action.kind !== 'log_in'}
																<MenuItem
																	onselect={() => void onToggleAgentBreak(action.queueId, a, !onBreak)}
																>
																	{onBreak ? t('queue_monitor.end_break') : t('queue_monitor.start_break')}
																</MenuItem>
															{/if}
															{#each managed as m (m.queue_id)}
																{@const qn = queueNameById(m.queue_id)}
																<MenuItem
																	onselect={() => void onToggleAgentLogin(m.queue_id, a, !m.logged_in)}
																>
																	{queueFilter !== 'all'
																		? m.logged_in
																			? t('switchboard.log_out')
																			: t('switchboard.log_in')
																		: m.logged_in
																			? t('supervisor.live_log_out_of', { name: qn })
																			: t('supervisor.live_log_in_to', { name: qn })}
																</MenuItem>
															{/each}
															{#if a.may_set_status}
																<MenuItem onselect={() => (statusFor = a.extension_id)}>
																	{t('forwarding.set_status')}
																</MenuItem>
															{/if}
															{#if a.may_open_status}
																<MenuItem href={link(`/supervisor/live/statuses/${a.extension_id}`)}>
																	{t('supervisor.live_edit_status')}
																</MenuItem>
															{/if}
														</MenuButton>
													{:else}
														<span class="status-label">{agentStatusWord(a)}</span>
													{/if}
												</div>
											</div>
										{/each}
									</div>
								{:else if agentQuery}
									<p class="empty-line">{t('switchboard.none_match')}</p>
								{:else}
									<p class="empty-line">{t('switchboard.no_extensions')}</p>
								{/if}
							</section>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
	</div>

	{#if supervisorsFor}
		<SupervisorsDialog
			queueId={supervisorsFor.id}
			queueName={supervisorsFor.name}
			onclose={() => {
				supervisorsFor = null;
				void loadBoard(true);
			}}
		/>
	{/if}

	{#if peopleOpen}
		<PeopleSheet {settable} {compact} onset={(id) => (statusFor = id)} onclose={() => (peopleOpen = false)} />
	{/if}

	{#if statusFor}
		<StatusSheet extensionId={statusFor} onclose={() => (statusFor = '')} />
	{/if}

	{#if transferState && board}
		{@const formattedWaitingFrom =
			transferState.kind === 'waiting' ? phoneText(transferState.call.from.number) : ''}
		{@const callerLabel =
			transferState.kind === 'waiting'
				? transferState.call.from.name || formattedWaitingFrom || t('switchboard.anonymous')
				: partyLabel(transferState.call.from) || t('switchboard.anonymous')}
		{@const callerSub =
			transferState.kind === 'waiting'
				? formattedWaitingFrom !== callerLabel
					? formattedWaitingFrom
					: ''
				: partyNumber(transferState.call.from) !== callerLabel
					? partyNumber(transferState.call.from)
					: ''}
		{@const excludeIds =
			transferState.kind === 'waiting'
				? []
				: [
						transferState.call.from.extension_id,
						transferState.call.to.extension_id,
						transferState.call.answered_by?.extension_id ?? '',
						...transferState.call.parties.map((p) => p.extension_id)
					]}
		<TransferSheet
			{callerLabel}
			{callerSub}
			people={boardPeople.length > 0 ? boardPeople : board.agents}
			excludeExtensionIds={excludeIds}
			listedOf={boardPeople.length > 0 ? peopleTotal : 0}
			busy={busyKey === 'transfer' || !!busyKey?.startsWith('control:')}
			add={transferState.kind === 'add'}
			others={transferOthers}
			onconnect={onConnect}
			onselect={onTransferSelect}
			onclose={() => (transferState = null)}
		/>
	{/if}
{/if}

<style>
	.live-page {
		gap: 20px;
	}

	.num {
		font-variant-numeric: var(--np-numbers);
	}

	/* Typographic metric ribbon (no boxy KPI cards) */
	.figures {
		display: grid;
		grid-template-columns: repeat(var(--fig-cols, 4), minmax(0, 1fr));
		border-top: 1px solid var(--np-line);
		border-bottom: 1px solid var(--np-line);
	}
	.figure {
		display: flex;
		flex-direction: column;
		gap: 3px;
		padding: 14px 18px 14px 0;
		text-align: start;
		min-width: 0;
	}
	.figure + .figure {
		padding-inline-start: 18px;
		border-inline-start: 1px solid var(--np-line);
	}
	.figure-val {
		font: 500 28px/32px var(--np-font-display);
		letter-spacing: -0.02em;
		color: var(--np-ink);
		display: inline-flex;
		align-items: center;
		gap: 10px;
	}
	.figure-val.warn {
		color: var(--np-amber);
	}
	.figure-label {
		font-size: 13px;
		color: var(--np-ink-2);
	}

	/* Two-column live board */
	.live-board {
		display: grid;
		grid-template-columns: minmax(0, 1.48fr) minmax(300px, 1fr);
		gap: 36px;
		align-items: start;
	}
	.live-board.single-col {
		grid-template-columns: minmax(0, 1fr);
	}
	.live-col {
		display: grid;
		gap: 24px;
		min-width: 0;
	}
	.board-section {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.board-section-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 12px;
		padding-bottom: 10px;
		border-bottom: 1px solid var(--np-line);
	}
	.board-section-title {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
		letter-spacing: 0.01em;
		margin-inline-end: auto;
	}
	.board-section-sub {
		font-size: 12px;
		color: var(--np-ink-2);
	}
	.head-link {
		font-size: 13px;
		font-weight: 500;
		color: var(--np-ink-2);
		text-decoration: none;
	}
	.head-link:hover {
		color: var(--np-ink);
		text-decoration: underline;
	}
	.head-btn {
		min-height: 32px;
		padding: 0 4px;
		border: 0;
		background: none;
		font: inherit;
		font-size: 13px;
		font-weight: 500;
		cursor: pointer;
	}
	.head-btn[aria-pressed='true'] {
		color: var(--np-ink);
		text-decoration: underline;
	}
	.head-search {
		width: 210px;
		max-width: 100%;
	}
	.head-search input,
	.agent-search input {
		width: 100%;
		height: var(--control-h-sm);
		padding: 0 var(--control-pad-x-sm);
		border: var(--field-bw) solid var(--field-line);
		border-radius: var(--field-radius);
		background: var(--field-bg);
		color: var(--np-ink);
		font: inherit;
		font-size: 13px;
	}
	.head-search input:focus-visible,
	.agent-search input:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}
	.agent-search {
		margin-top: 10px;
	}

	/* Call cards (Waiting, Active, Parked) */
	/* Calls are rows with a hairline between them */
	.call-stack {
		display: grid;
		margin-top: 12px;
	}
	.call-stack > :global(.call-card + .call-card) {
		border-top: 1px solid var(--np-line);
	}
	.call-card {
		display: grid;
		gap: 10px;
		padding-block: 13px 13px;
	}
	.call-card-top {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 16px;
	}
	.call-parties {
		display: grid;
		gap: 3px;
		min-width: 0;
	}
	.call-parties strong {
		font-size: 15px;
		font-weight: 600;
		color: var(--np-ink);
		overflow-wrap: anywhere;
	}
	.call-parties span {
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.call-timer-col {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 4px;
		flex: none;
	}
	.call-timer {
		font-size: 16px;
		font-weight: 600;
		color: var(--np-ink);
	}
	.call-timer.warn {
		color: var(--np-amber);
	}
	.fax-kind {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.fax-kind :global(.material-icons) {
		font-size: 18px;
	}
	.rec-pill {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		font-size: 12px;
		color: var(--np-ink-2);
	}
	.rec-dot {
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: var(--np-red);
	}
	/* Round keys for what one does on a call that is up */
	.call-actions-row {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: 8px 12px;
	}
	.mode-group {
		display: contents;
	}
	.supervising-note {
		margin: 0;
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink);
	}
	.supervising-note.other {
		color: var(--np-ink-2);
		font-weight: 500;
	}

	/* Presence & status marks */
	.pm {
		display: inline-block;
		width: 9px;
		height: 9px;
		border-radius: 50%;
		flex: none;
	}
	.pm-available {
		background: var(--np-lime-ink);
	}
	.pm-on-call {
		background: var(--np-ink);
	}
	.pm-away {
		background: var(--np-bg);
		box-shadow: inset 0 0 0 1.6px var(--np-ink-2);
	}
	.pm-offline {
		background: var(--np-amber);
	}
	.status-label {
		display: inline-flex;
		align-items: center;
		gap: 7px;
		font-size: 13px;
		white-space: nowrap;
		color: var(--np-ink-2);
	}
	.status-label.ok {
		color: var(--np-lime-ink);
		font-weight: 500;
	}
	.status-label.warn {
		color: var(--np-amber);
		font-weight: 500;
	}

	/* Queues & Agents lists */
	.rail-list {
		display: flex;
		flex-direction: column;
	}
	.rail-row {
		display: grid;
		align-items: center;
		gap: 12px;
		min-height: 58px;
		padding: 10px 0;
		border-bottom: 1px solid var(--np-line);
	}
	.queue-row {
		grid-template-columns: minmax(0, 1fr) auto;
	}
	.queue-detail {
		grid-column: 1 / -1;
		margin: 0;
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.wait-marks {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
	}
	.call-parties .wait-mark {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 13px;
		color: var(--np-ink);
		font-weight: 500;
	}
	.call-parties .wait-mark.warn {
		color: var(--np-amber);
	}
	.wait-mark :global(.material-icons) {
		font-size: 16px;
	}
	.queue-row.is-selected {
		background: var(--np-fill);
		margin-inline: -8px;
		padding-inline: 8px;
		border-radius: var(--radius);
	}
	.agent-row {
		grid-template-columns: 32px minmax(0, 1fr) auto;
		min-height: 56px;
	}
	.row-main {
		display: grid;
		gap: 2px;
		min-width: 0;
		text-align: start;
	}
	/* One line per person: the mark, the name, what they do now */
	.compact .agent-row {
		grid-template-columns: 14px minmax(0, 1fr) auto;
		min-height: 40px;
		padding: 4px 0;
	}
	.compact .rail-avatar {
		width: 14px;
		height: 14px;
		border: 0;
		font-size: 0;
	}
	.compact .rail-avatar :global(img) {
		display: none;
	}
	.compact .row-main {
		grid-template-columns: auto minmax(0, 1fr);
		align-items: baseline;
		gap: 12px;
	}
	.row-pick {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		color: inherit;
		cursor: pointer;
	}
	.row-title-line {
		display: flex;
		align-items: baseline;
		gap: 8px;
		min-width: 0;
	}
	.row-title,
	.agent-link {
		font-size: 14px;
		font-weight: 500;
		color: var(--np-ink);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.agent-link {
		text-decoration: none;
	}
	.agent-link:hover {
		color: var(--np-ink);
		text-decoration: underline;
	}
	.row-ext {
		font-size: 13px;
		color: var(--np-ink-2);
		flex: none;
	}
	.row-sub {
		font-size: 13px;
		color: var(--np-ink-2);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.row-end-group,
	.agent-actions {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		flex: none;
	}

	/* Circular avatar with presence mark */
	.rail-avatar {
		position: relative;
		display: grid;
		place-items: center;
		flex: none;
		width: 32px;
		height: 32px;
		border-radius: 50%;
		border: 1px solid var(--np-line-strong);
		color: var(--np-ink-2);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.02em;
	}
	.rail-avatar .pm {
		position: absolute;
		inset-inline-end: -1px;
		bottom: -1px;
		width: 10px;
		height: 10px;
		border: 2px solid var(--np-bg);
	}

	/* Agent filter chips */
	.agent-chips {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
	}
	/* Like the kit's segmented control: the chosen one underlined in ink */
	.chip {
		position: relative;
		min-height: var(--control-h-sm);
		padding: 0 var(--control-pad-x-sm);
		border: 0;
		border-radius: var(--seg-radius);
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		font-size: 12px;
		font-weight: var(--control-weight);
		cursor: pointer;
	}
	.chip:hover:not([aria-pressed='true']) {
		color: var(--text);
	}
	.chip[aria-pressed='true'] {
		background: var(--seg-on-bg);
		color: var(--seg-on-ink);
	}
	.chip[aria-pressed='true']::after {
		position: absolute;
		inset-inline: 0;
		bottom: 0;
		height: var(--tab-mark-h);
		background: var(--seg-on-mark);
		content: '';
	}
	@media (forced-colors: active) {
		.chip {
			border: 1px solid ButtonText;
		}
		.chip[aria-pressed='true'] {
			border-color: Highlight;
			background: Highlight;
			color: HighlightText;
			forced-color-adjust: none;
		}
		.chip[aria-pressed='true']::after {
			content: none;
		}
	}

	/* Signed-in agent's own queue membership bar */
	.own-agent-bar {
		margin-top: 12px;
		padding-top: 10px;
		border-top: 1px solid var(--np-line);
		display: grid;
		gap: 8px;
	}
	.own-agent-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
	}
	.own-agent-title {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink);
	}
	.own-queue-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
	}
	.own-queue-item {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		font-size: 13px;
	}
	.own-queue-main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.own-queue-name {
		display: inline-flex;
		align-items: baseline;
		gap: 6px;
		color: var(--np-ink);
		font-weight: 500;
	}
	.own-queue-sub {
		color: var(--np-ink-2);
	}
	.own-queue-offered {
		color: var(--np-lime-ink);
		font-weight: 500;
	}

	/* Empty, error and skeleton states */
	.empty-line {
		color: var(--np-ink-2);
		padding: 16px 0 4px;
		font-size: 14px;
	}
	.slots-codes {
		margin: 0;
		padding-top: 6px;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.slots-list {
		margin: 0;
		padding: 8px 0 0;
		list-style: none;
		display: grid;
		gap: 2px;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.skel-bar,
	.skel-card,
	.skel-row {
		border-radius: var(--radius);
		background: var(--np-fill);
	}
	.skel-val {
		display: block;
		width: 64px;
		height: 30px;
	}
	.skel-lbl {
		display: block;
		width: 110px;
		height: 14px;
		margin-top: 6px;
	}
	.skel-card {
		height: 96px;
	}
	.skel-row {
		height: 56px;
	}

	@media (max-width: 1024px) {
		.live-board {
			grid-template-columns: minmax(0, 1fr);
			gap: 24px;
		}
	}

	@media (max-width: 767px) {
		.figures {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.figure:nth-child(odd) {
			padding-inline-start: 0;
			border-inline-start: 0;
		}
		.figure:nth-child(n + 3) {
			border-top: 1px solid var(--np-line);
		}
		.head-search {
			width: 100%;
		}
	}
	@media (max-width: 479px) {
		.call-actions-row {
			column-gap: 4px;
		}
	}
	.call-when {
		color: var(--np-ink-2);
		white-space: nowrap;
	}
	.show-all {
		margin-top: 12px;
		padding: 0;
		border: 0;
		background: none;
		cursor: pointer;
	}
</style>
