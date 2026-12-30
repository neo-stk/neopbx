/**
 * The web caller app's state: one softphone for the tab (lib/softphone),
 * the person's profile (extension, what this server offers, push), the
 * names of the numbers calls show, the colleagues with their presence and
 * the favourites. The caller layout starts it once; its pages read it.
 *
 *   caller.start();                    // the layout, once
 *   caller.phone?.snapshot.calls       // what the pages show
 *   await caller.dial('202');
 */

import { followEmergencyList } from '#lib/softphone/emergency.ts';
import { ApiError } from '#lib/api/client.ts';
import type { LookupContact } from '#lib/api/lookup.ts';
import { lookupNumber, type PhonebookEntry, type PhonebookLookup } from '#lib/api/phonebook.ts';
import {
	getMyFavourites,
	listPresence,
	setMyFavourites,
	type Favourite,
	type PresenceEntry
} from '#lib/api/presence.ts';
import { getWebCallerProfile, type WebCallerProfile } from '#lib/api/webcaller.ts';
import { liveCalls, mergeCalls, type LiveCall } from '#lib/api/calls.ts';
import { addToCall } from '#lib/api/supervisor.ts';
import { getForwarding } from '#lib/api/forwarding.ts';
import { parkCall, type ParkedCall } from '#lib/api/parking.ts';
import { listSMSNumbers } from '#lib/api/chat.ts';
import { samePhoneNumber } from '#lib/caller/chat-peer.ts';
import { session } from '#lib/state/session.svelte.ts';
import {
	answerMyCall,
	callFromDevice,
	getMyCallerIDs,
	listMyCalls,
	listMyDevices,
	moveMyCall,
	replyMyCall,
	sendMyCallToVoicemail,
	takeCallAsFax,
	takeMyCall,
	type CallMove,
	type CallReply,
	type MoveTarget,
	type MyCallerIDs,
	type OwnDevice
} from '#lib/api/owndevices.ts';
import { OwnCalls, type OwnCallsSnapshot } from '#lib/softphone/owncalls.ts';
import type { OwnCall } from '#lib/api/owndevices.ts';
import { controlCallRecording } from '#lib/api/recordings.ts';
import { onConsoleEvents, startLiveEvents } from '#lib/shell/live-events.svelte.ts';
import { onSignOut } from '#lib/shell/sign-out.ts';
import { poll } from '#lib/state/live.ts';
import { browserSoftphoneDeps } from '#lib/softphone/browser.ts';
import { devicesPref, readChoice, type ChosenDevices } from '#lib/softphone/devices.ts';
import { setRingTone } from '#lib/softphone/media.ts';
import { SoftphoneState } from '#lib/softphone/softphone.svelte.ts';
import type { SoftphoneDeps } from '#lib/softphone/softphone.ts';
import { forwardingChanged, myForwards } from './forwards.svelte.ts';
import type { CallSnapshot, Snapshot } from '#lib/softphone/types.ts';
import { readPref, writePref } from '#lib/util/storage.ts';
import { choicePref, effectiveChoice, NO_CHOICE, parseChoice, type CallChoice } from './callfrom.ts';
import { callDeviceId, conferenceParties, engineCallFor } from './callmatch.ts';
import { favouriteIds, toggleFavourite } from './favourites.ts';
import { afterProfile } from './profile-gate.ts';

/** Per-browser preferences of the web caller. */
export const CALLER_PREF = {
	ringTone: 'neopbx_ring_tone',
	/** 'off' once the person turned the browser's noise suppression off (#671) */
	noise: 'neopbx_noise_suppression',
	/** How loud it rings, 0 to 1 */
	ringVolume: 'neopbx_ring_volume'
} as const;

/** Why nobody joined a call somebody was added to */
export type AddFailure = NonNullable<LiveCall['adding']>['reason'];

export interface IncomingHooks {
	/** A call started ringing here: announce it, notify when hidden */
	onIncoming?(call: CallSnapshot): void;
	/** Stand-in calls (?demo=) do not exist on the server, so skip /api/phonebook/lookup */
	skipLookup?: boolean;
	/** Stand-in handler for Send to voicemail in ?demo= builds */
	onDemoVoicemail?(call: CallSnapshot): Promise<void>;
	/** Stand-in handler for Reply with a message in ?demo= builds */
	onDemoReply?(call: CallSnapshot, body: string): Promise<void>;
}

class Caller {
	phone = $state.raw<SoftphoneState | null>(null);
	profile = $state.raw<WebCallerProfile | null>(null);
	profileFailed = $state(false);
	/** Lookups by the number a call shows */
	names = $state.raw<Record<string, PhonebookLookup>>({});
	colleagues = $state.raw<PresenceEntry[]>([]);
	colleaguesState = $state<'loading' | 'ready' | 'error'>('loading');
	favs = $state.raw<Favourite[]>([]);
	favMax = $state(0);
	/** A call a push notification asked to take, by the engine's id */
	answerCall = $state<string | null>(null);
	/** A number to put into the dial field: /phone?dial= or the desktop app's phone link */
	prefill = $state<string | null>(null);
	/** The person's live calls on all their devices (docs/own-devices.md) */
	own = $state.raw<OwnCallsSnapshot>({ calls: [], elsewhere: [], moves: {}, failed: false });
	/**
	 * Calls of three or more that this browser joined, by the softphone's
	 * call id: the engine's call and the others in it, read again on the
	 * console's call events while one is up
	 */
	conferences = $state.raw<
		Record<
			string,
			{
				engineId: string;
				parties: { number: string; name: string }[];
				/** Told once when the person who rang to join did not */
				onfail?: ((reason: AddFailure) => void) | undefined;
			}
		>
	>({});
	/** The person's devices, for "Move this call" */
	myDevices = $state.raw<OwnDevice[]>([]);
	/** The numbers the person's outside calls may show (#402); null until read */
	callerIds = $state.raw<MyCallerIDs | null>(null);
	/** Call from and Show number as picked; see choice for what applies */
	private picked = $state.raw<CallChoice>(NO_CHOICE);
	/** The person has a mobile number a call can move to */
	hasMobile = $state(false);
	/** An enabled SMS number is available for replying to outside callers */
	hasSMS = $state(false);

	private ownCalls: OwnCalls | null = null;
	private ownTimer: ReturnType<typeof setTimeout> | null = null;

	private stops: (() => void)[] = [];
	private seenRinging = new Set<string>();
	private hooks: IncomingHooks = {};
	private pending = new Map<string, Promise<void>>();
	private lastRegistered: string | null = null;

	/** Whose choice of devices it is: the signed-in person */
	private devicesOf = '';
	private keptDevices: ChosenDevices | null = null;
	private keptVolume: number | null = null;

	/** Writes the devices and the volume down once the person changed them. */
	private keepChoices(s: Snapshot): void {
		const chosen = this.phone?.phone.chosenDevices ?? null;
		if (chosen !== this.keptDevices) {
			if (this.keptDevices && this.devicesOf) writePref(devicesPref(this.devicesOf), JSON.stringify(chosen));
			this.keptDevices = chosen;
		}
		if (s.ring_volume !== this.keptVolume) {
			if (this.keptVolume !== null) writePref(CALLER_PREF.ringVolume, String(s.ring_volume));
			this.keptVolume = s.ring_volume;
		}
	}

	/** Starts the softphone, the profile and the colleagues. */
	start(deps?: SoftphoneDeps, hooks: IncomingHooks = {}): void {
		if (this.phone) return;
		this.hooks = hooks;
		setRingTone(readPref(CALLER_PREF.ringTone) ?? 'chord');
		const profileRead = this.loadProfile();
		const phone = new SoftphoneState(
			afterProfile(deps ?? browserSoftphoneDeps(), () => profileRead.then(() => this.profile))
		);
		this.phone = phone;
		const own = new OwnCalls(
			{
				// Listed once the profile says there is an extension (or could not be read)
				list: async () =>
					(this.profile ? this.profile.extension : this.profileFailed) ? (await listMyCalls()).items : [],
				move: moveMyCall,
				take: takeMyCall
			},
			phone.phone
		);
		this.ownCalls = own;
		this.stops.push(
			own.subscribe((s) => {
				this.own = s;
				// The server says which call outlives the session: the emergency service calling back (#2598)
				for (const c of phone.snapshot.calls) {
					const engine = c.state === 'ended' ? null : own.engineCallOf(c);
					if (engine) phone.phone.setCallBack(c.id, engine.outlives_session === true);
					if (engine?.emergency) phone.phone.setEmergency(c.id);
				}
			})
		);
		this.stops.push(phone.phone.subscribe((s) => this.follow(s)));
		// The person's choices of this browser; no microphone is open yet
		this.devicesOf = session.raw?.user.id ?? '';
		phone.phone.setChosenDevices(readChoice(this.devicesOf ? readPref(devicesPref(this.devicesOf)) : null));
		const volume = Number.parseFloat(readPref(CALLER_PREF.ringVolume) ?? '');
		if (volume >= 0) phone.phone.setRingVolume(volume);
		this.stops.push(phone.phone.subscribe((s) => this.keepChoices(s)));
		if (readPref(CALLER_PREF.noise) === 'off') void phone.phone.setNoiseSuppression(false);
		// A sign-out ends the calls before the server closes the socket (#1834)
		this.stops.push(onSignOut(() => phone.phone.endCalls()));
		phone.start();
		void profileRead.then(() => this.ownCalls?.refresh());
		// The server's emergency numbers, so an emergency call goes out
		// without a microphone too (P84); without them every country's count
		this.stops.push(poll(() => followEmergencyList(phone.phone), { every: 3_600_000 }));
		startLiveEvents();
		this.stops.push(poll(() => this.loadColleagues(), { every: 15_000 }));
		this.stops.push(poll(() => this.ownCalls?.refresh() ?? Promise.resolve(), { every: 30_000 }));
		this.stops.push(
			onConsoleEvents((ev) => {
				if (ev.type === 'extension.presence' || ev.type === 'resync') {
					void this.loadColleagues();
				}
				if (ev.type === 'call.move') this.ownCalls?.event(ev);
				if (ev.type.startsWith('call.') || ev.type === 'resync' || ev.type === 'pbx.link')
					this.refreshOwnSoon();
				if (ev.type === 'device.registration' || ev.type === 'resync') void this.loadMyDevices();
				if (ev.type === 'resync' && this.profile?.extension) void this.loadCallerIds();
				if (this.profile?.extension && forwardingChanged(ev, this.profile.extension.id))
					void this.loadForwarding(this.profile.extension.id);
				// Everything else of the person hangs on the profile
				if (ev.type === 'resync' && this.profileFailed) void this.loadProfile();
			})
		);
		this.stops.push(() => {
			if (this.ownTimer) clearTimeout(this.ownTimer);
		});
	}

	stop(): void {
		for (const s of this.stops.splice(0)) s();
		this.phone?.destroy();
		this.phone = null;
		this.seenRinging.clear();
	}

	/**
	 * The session ended while an emergency call is up here (#2598): that
	 * call and its softphone stay, everything else of the person goes.
	 * signedIn: the server still takes the phone socket back (sign-out.ts).
	 */
	endSession(signedIn: boolean): void {
		for (const s of this.stops.splice(0)) s();
		this.phone?.phone.endSession(signedIn);
		this.ownCalls = null;
		this.own = { calls: [], elsewhere: [], moves: {}, failed: false };
		this.profile = null;
		this.names = {};
		this.colleagues = [];
		this.favs = [];
		this.conferences = {};
		this.myDevices = [];
		this.callerIds = null;
		this.answerCall = null;
		this.prefill = null;
	}

	async loadProfile(): Promise<void> {
		try {
			this.profile = await getWebCallerProfile();
			this.profileFailed = false;
			await this.loadFavourites();
			if (this.profile.extension) {
				this.picked = parseChoice(readPref(choicePref(this.profile.extension.id)));
				void this.loadCallerIds();
				void this.loadMyDevices();
				void this.loadForwarding(this.profile.extension.id);
				void this.loadSMS();
			}
		} catch {
			this.profileFailed = true;
		}
	}

	/** The person's devices; kept as they were when the list cannot be read. */
	async loadMyDevices(): Promise<void> {
		try {
			this.myDevices = (await listMyDevices()).items;
		} catch {
			/* the menu keeps the devices it had */
		}
	}

	/** The numbers outside calls may show; none when they cannot be read */
	async loadCallerIds(): Promise<void> {
		try {
			this.callerIds = await getMyCallerIDs();
		} catch {
			this.callerIds = null;
		}
	}

	/**
	 * Call from and Show number as they apply now (lib/webcaller/callfrom.ts):
	 * device '' is this browser, number '' the usual one.
	 */
	get choice(): CallChoice {
		return effectiveChoice(this.picked, this.myDevices, this.deviceId, this.callerIds);
	}

	/** Changes Call from or Show number; the choice stays for the next call */
	choose(change: Partial<CallChoice>): void {
		this.picked = { ...this.choice, ...change };
		const ext = this.profile?.extension;
		if (ext) writePref(choicePref(ext.id), JSON.stringify(this.picked));
	}

	/** Whether the person has a mobile to move calls to, and their call forwards */
	async loadForwarding(extensionId: string): Promise<void> {
		try {
			const f = await getForwarding(extensionId);
			this.hasMobile = f.mobile_number !== '';
			myForwards.current = f;
		} catch {
			/* what was read last stays */
		}
	}

	private async loadSMS(): Promise<void> {
		try {
			this.hasSMS = !session.impersonation && (await listSMSNumbers()).some((n) => n.enabled);
		} catch {
			this.hasSMS = false;
		}
	}

	/** Demo stand-in hooks for incoming voicemail and reply controls. */
	get demoIncoming(): boolean {
		return Boolean(this.hooks.onDemoVoicemail);
	}

	/** The server's own call for a call ringing here, once it knows it: what it was called on */
	ringingOwnCall(call: CallSnapshot): OwnCall | null {
		// Read the own calls' state, so a view of it follows each refresh
		void this.own;
		return this.ownCalls?.ringingEngineCallOf(call) ?? null;
	}

	private async resolveRingingCallId(call: CallSnapshot): Promise<string> {
		if (!this.ownCalls) throw new ApiError('', 404, { code: 'call_not_found' });
		let oc = this.ownCalls.ringingEngineCallOf(call);
		if (!oc) {
			await this.ownCalls.refresh();
			oc = this.ownCalls.ringingEngineCallOf(call);
		}
		if (!oc) throw new ApiError('', 404, { code: 'call_not_found' });
		return oc.id;
	}

	/** Sends a ringing call straight to the person's enabled voicemail box. */
	async sendToVoicemail(call: CallSnapshot): Promise<void> {
		if (this.hooks.onDemoVoicemail) {
			await this.hooks.onDemoVoicemail(call);
			return;
		}
		const id = await this.resolveRingingCallId(call);
		await sendMyCallToVoicemail(id);
	}

	/** Sends a short chat or SMS message to the caller and declines the ringing call. */
	async replyToCall(call: CallSnapshot, body: string): Promise<CallReply | null> {
		if (this.hooks.onDemoReply) {
			await this.hooks.onDemoReply(call, body);
			return null;
		}
		const id = await this.resolveRingingCallId(call);
		return replyMyCall(id, body);
	}

	/**
	 * Reads who is in each call of three or more again; a call that ended,
	 * or is back to two, leaves the list. Only runs while there is one.
	 */
	async readConferences(): Promise<void> {
		const device = this.deviceId;
		const ids = Object.keys(this.conferences);
		if (!device || !ids.length) return;
		let live: Awaited<ReturnType<typeof liveCalls>>['items'];
		try {
			live = (await liveCalls()).items;
		} catch {
			return;
		}
		const sip = new Set(
			(this.phone?.snapshot.calls ?? []).filter((c) => c.state !== 'ended').map((c) => c.id)
		);
		const next: typeof this.conferences = {};
		for (const id of ids) {
			const conf = this.conferences[id];
			const call = live.find((c) => c.id === conf?.engineId);
			const parties = call ? conferenceParties(call, device) : [];
			if (!conf || !sip.has(id)) continue;
			if (parties.length) next[id] = { engineId: conf.engineId, parties };
			else if (conf.onfail && call?.adding?.state === 'ringing') next[id] = conf;
			else if (conf.onfail && call?.adding) conf.onfail(call.adding.reason);
		}
		this.conferences = next;
	}

	/** Reads the live calls of every device again, once for a burst of events. */
	private refreshOwnSoon(): void {
		if (this.ownTimer) return;
		this.ownTimer = setTimeout(() => {
			this.ownTimer = null;
			void this.ownCalls?.refresh();
			if (Object.keys(this.conferences).length) void this.readConferences();
		}, 250);
	}

	/** The other devices of the person a call of this device can move to: connected ones. */
	get moveTargets(): OwnDevice[] {
		const mine = this.phone?.snapshot.device_id ?? null;
		return this.myDevices.filter((d) => d.id !== mine && d.enabled && d.registered !== false);
	}

	/** Takes a call of another device here; this device rings and answers by itself. */
	takeHere(callId: string): Promise<CallMove> {
		if (!this.ownCalls) throw new Error('webcaller: not started');
		return this.ownCalls.take(callId);
	}

	/** Moves a call of this device to another device of the person, or the mobile. */
	moveCall(call: CallSnapshot, target: MoveTarget): Promise<CallMove> {
		if (!this.ownCalls) throw new Error('webcaller: not started');
		return this.ownCalls.move(call, target);
	}

	/** The phone system's call for a call of this browser, as the live data has it (kind, fax), null before it knows */
	ownCallOf(call: CallSnapshot): OwnCall | null {
		// Read for reactivity: a new snapshot finds the call again
		void this.own.calls;
		return this.ownCalls?.engineCallOf(call) ?? null;
	}

	/** Takes an answered call of this device as a fax into the person's own fax box. */
	async takeAsFax(call: CallSnapshot): Promise<void> {
		if (!this.ownCalls) throw new ApiError('', 404, { code: 'call_not_found' });
		let oc = this.ownCalls.engineCallOf(call);
		if (!oc) {
			await this.ownCalls.refresh();
			oc = this.ownCalls.engineCallOf(call);
		}
		if (!oc) throw new ApiError('', 404, { code: 'call_not_found' });
		await takeCallAsFax(oc.id);
	}

	/** The newest move of a call of this device. */
	moveOf(call: CallSnapshot): CallMove | null {
		return this.ownCalls?.moveOf(call) ?? null;
	}

	/** A device's name by its id, '' when it is not known. */
	deviceName(id: string): string {
		return this.myDevices.find((d) => d.id === id)?.name ?? '';
	}

	/** The colleagues the person may see, with their presence. */
	async loadColleagues(): Promise<void> {
		try {
			const all: PresenceEntry[] = [];
			for (let offset = 0; ; offset += 500) {
				const page = await listPresence({ limit: 500, offset });
				all.push(...page.items);
				if (!page.items.length || all.length >= page.total) break;
			}
			this.colleagues = all;
			this.colleaguesState = 'ready';
		} catch {
			if (this.colleaguesState === 'loading') this.colleaguesState = 'error';
		}
	}

	/**
	 * The device this browser's calls run on: the one it registered as, which
	 * the engine names in its live calls. Join, transfer and record match
	 * calls by it.
	 */
	get deviceId(): string | null {
		return callDeviceId(this.phone?.snapshot.device_id, this.profile?.web_device_id);
	}

	/** Favourites can be read and changed once the profile is there; they need no web device */
	get favouritesReady(): boolean {
		return this.profile !== null;
	}

	async loadFavourites(): Promise<void> {
		try {
			const f = await getMyFavourites();
			this.favs = f.items;
			this.favMax = f.max;
		} catch {
			/* the favourites stay as they were */
		}
	}

	get favourites(): PresenceEntry[] {
		const by = new Map(this.colleagues.map((c) => [c.extension_id, c]));
		return favouriteIds(this.favs)
			.map((id) => by.get(id))
			.filter((c): c is PresenceEntry => !!c);
	}

	/** The colleagues without one's own extension */
	get others(): PresenceEntry[] {
		const own = this.profile?.extension?.id;
		return own ? this.colleagues.filter((c) => c.extension_id !== own) : this.colleagues;
	}

	isFavourite(extensionId: string): boolean {
		return favouriteIds(this.favs).includes(extensionId);
	}

	/** Adds or removes a favourite; throws the server's refusal. */
	async toggleFavourite(c: PresenceEntry): Promise<boolean> {
		const next = toggleFavourite(this.favs, c.extension_id, c.name, this.favMax || 36);
		const saved = await setMyFavourites(next);
		this.favs = saved.items;
		this.favMax = saved.max;
		return this.isFavourite(c.extension_id);
	}

	/** Looks a number up once; the answer lands in names. */
	lookup(number: string): Promise<void> {
		if (!number || this.names[number] || this.hooks.skipLookup) return Promise.resolve();
		const known = this.pending.get(number);
		if (known) return known;
		const p = lookupNumber(number)
			.catch(async (error: unknown) => {
				// The browser can see a call before the engine exposes it.
				if (!(error instanceof ApiError) || error.code !== 'call_not_found') throw error;
				await new Promise<void>((resolve) => setTimeout(resolve, 750));
				return lookupNumber(number);
			})
			.then((l) => {
				// A contact saved meanwhile named it already
				if (!this.names[number]) this.names = { ...this.names, [number]: l };
			})
			.catch(() => undefined)
			.finally(() => this.pending.delete(number));
		this.pending.set(number, p);
		return p;
	}

	/**
	 * A contact was saved: its numbers have its name at once, from the
	 * answer of the save. The lookup is not asked for it, because the server
	 * answers that only around a call (docs/phonebook.md).
	 */
	contactSaved(e: PhonebookEntry): void {
		this.contactGone(
			e.id,
			e.numbers.map((n) => n.number)
		);
		for (const n of e.numbers)
			this.name(n.number, (known) =>
				// A colleague's own name goes first, and the personal book before the company's
				known?.source === 'extension' ||
				(known?.source === 'personal' && e.scope === 'company' && known.entry_id !== e.id)
					? known
					: {
							number: n.number,
							source: e.scope,
							name: e.display_name,
							company: e.company,
							kind: n.kind,
							entry_id: e.id,
							extension_id: null,
							contact: null
						}
			);
	}

	/** A lookup provider took a contact for the number `met` */
	contactAdded(c: LookupContact, met: string): void {
		for (const number of c.numbers.length ? c.numbers : [met])
			this.name(number, (known) =>
				// The phonebooks go before the providers
				known?.entry_id || known?.extension_id
					? known
					: {
							number,
							source: 'provider',
							name: c.name || c.company,
							company: c.company,
							kind: '',
							entry_id: null,
							extension_id: null,
							contact: c
						}
			);
	}

	/** A contact was deleted, or kept only the numbers `kept`: the others are looked up again in a running call */
	contactGone(id: string, kept: readonly string[] = []): void {
		const gone = Object.keys(this.names).filter(
			(k) => this.names[k]?.entry_id === id && !kept.some((n) => samePhoneNumber(n, k))
		);
		if (!gone.length) return;
		this.names = Object.fromEntries(Object.entries(this.names).filter(([k]) => !gone.includes(k)));
		for (const c of this.phone?.snapshot.calls ?? [])
			if (gone.includes(c.remote.number)) void this.lookup(c.remote.number);
	}

	/** Names a number, in every way a call wrote it */
	private name(number: string, l: (known: PhonebookLookup | undefined) => PhonebookLookup): void {
		const names = { ...this.names };
		for (const k of new Set([number, ...Object.keys(names).filter((k) => samePhoneNumber(k, number))]))
			names[k] = l(names[k]);
		this.names = names;
	}

	/** The name to show for a number: the lookup's, a colleague's, else the call's own. */
	nameOf(number: string, fallback = ''): string {
		const l = this.names[number];
		if (l?.name) return l.name;
		const c = number ? this.colleagues.find((x) => x.number === number) : undefined;
		return c?.name || fallback;
	}

	/**
	 * Whether input is an emergency number. When the softphone cannot tell,
	 * it counts as one: no choice may stand between an emergency number, in
	 * any of its forms, and the call.
	 */
	private emergency(input: string): boolean {
		try {
			return this.phone?.phone.emergencyNumberOf(input) !== null;
		} catch {
			return true;
		}
	}

	/**
	 * Places a call in this browser, showing the chosen number on an
	 * outside call; the softphone's errors come through. An emergency call
	 * shows what the emergency rules say.
	 */
	async dial(input: string): Promise<string> {
		if (!this.phone) throw new Error('webcaller: not started');
		return this.phone.phone.call(input, this.emergency(input) ? '' : this.choice.number);
	}

	/**
	 * Places a call the person starts: from the device of Call from, which
	 * rings first and then dials (resolves with null), else in this browser
	 * (resolves with the softphone's call id). An emergency call goes out
	 * here at once: it is told apart before any choice is read and nothing
	 * is asked of the server first.
	 */
	async place(input: string): Promise<string | null> {
		if (!this.phone) throw new Error('webcaller: not started');
		if (this.emergency(input)) return this.dial(input);
		const { device, number } = this.choice;
		if (!device) return this.dial(input);
		await callFromDevice(input, device, number);
		this.refreshOwnSoon();
		return null;
	}

	/**
	 * Takes a call a push asked to take. One that rings at the person's
	 * extension is picked up. A queue's offer and a call the person is added
	 * to do not ring as a call of their own: the server rings this browser
	 * for exactly that call and it answers by itself.
	 */
	async takePushed(call: LiveCall): Promise<void> {
		const ext = this.profile?.extension;
		const device = this.deviceId;
		if (!this.phone || !ext || !device) throw new Error('webcaller: not started');
		if (call.state === 'ringing') {
			await this.pickup(ext.number);
			return;
		}
		this.phone.phone.expectTake(call.id);
		try {
			await answerMyCall(call.id, device);
		} catch (err) {
			this.phone.phone.cancelTake(call.id);
			throw err;
		}
	}

	/** Picks up the call ringing at an extension (directed pickup). */
	pickup(number: string): Promise<string> {
		const code = this.profile?.features.pickup_code ?? '*20*';
		return this.dial(code + number);
	}

	/**
	 * Joins two of the softphone's calls into a call of three through the
	 * engine. The first call goes on in the browser; the second ends when
	 * its party moves over.
	 */
	async merge(first: CallSnapshot, second: CallSnapshot): Promise<void> {
		const device = this.deviceId;
		if (!device) throw new ApiError('', 0, { code: 'no_device' });
		const live = (await liveCalls()).items;
		const a = engineCallFor(first, live, device);
		const b = engineCallFor(second, live, device);
		if (!a || !b) throw new ApiError('', 404, { code: 'call_not_found' });
		await mergeCalls(a, b);
		// Joined on the person's click, so nobody waits, an emergency service neither
		this.phone?.phone.resume(first.id, true);
		this.conferences = { ...this.conferences, [first.id]: { engineId: a, parties: [] } };
		await this.readConferences();
	}

	/**
	 * Rings somebody to join one of the softphone's calls (POST
	 * /api/calls/{id}/add); onfail hears why they did not.
	 */
	async addPerson(call: CallSnapshot, number: string, onfail: (reason: AddFailure) => void): Promise<void> {
		const id = this.ownCallOf(call)?.id;
		const ext = this.profile?.extension?.id;
		if (!id || !ext) throw new ApiError('', 404, { code: 'call_not_found' });
		await addToCall(id, ext, number);
		this.conferences = { ...this.conferences, [call.id]: { engineId: id, parties: [], onfail } };
		await this.readConferences();
	}

	/**
	 * Starts or stops recording one of the softphone's calls through the
	 * engine's recorder (POST /api/calls/{id}/recording) and answers
	 * whether the call records now.
	 */
	async record(call: CallSnapshot, on: boolean): Promise<boolean> {
		const device = this.deviceId;
		if (!device) throw new ApiError('', 0, { code: 'no_device' });
		const id = engineCallFor(call, (await liveCalls()).items, device);
		if (!id) throw new ApiError('', 404, { code: 'call_not_found' });
		return (await controlCallRecording(id, on ? 'start' : 'stop')).recording;
	}

	/** Parks the other party of one of the softphone's calls on the first free slot (POST /api/calls/{id}/park) */
	async park(call: CallSnapshot): Promise<ParkedCall> {
		const device = this.deviceId;
		if (!device) throw new ApiError('', 0, { code: 'no_device' });
		const id = engineCallFor(call, (await liveCalls()).items, device);
		if (!id) throw new ApiError('', 404, { code: 'call_not_found' });
		return parkCall(id);
	}

	/** Remembers the person's noise suppression choice and applies it now, also to the calls (#671). */
	async setNoiseSuppression(on: boolean): Promise<void> {
		writePref(CALLER_PREF.noise, on ? null : 'off');
		await this.phone?.phone.setNoiseSuppression(on);
	}

	/** Remembers the ring tone and plays it from the next call on. */
	chooseRingTone(id: string): void {
		writePref(CALLER_PREF.ringTone, id);
		setRingTone(id);
	}

	private follow(s: Snapshot): void {
		// The first sign-in makes the web device: read the profile again to
		// learn its id
		if (s.registration === 'registered' && this.profile && !this.profile.web_device_id)
			void this.loadProfile();
		if (s.registration === 'registered' && s.device_id && this.lastRegistered !== s.device_id) {
			// A new device appears in the list once it registered.
			this.lastRegistered = s.device_id;
			void this.loadMyDevices();
			void this.ownCalls?.refresh();
		}
		const ringing = s.calls.filter((c) => c.state === 'ringing_in');
		for (const c of ringing) {
			if (this.seenRinging.has(c.id)) continue;
			this.seenRinging.add(c.id);
			void this.lookup(c.remote.number);
			this.hooks.onIncoming?.(c);
		}
		for (const id of [...this.seenRinging]) {
			if (!s.calls.some((c) => c.id === id)) this.seenRinging.delete(id);
		}
		for (const c of s.calls) if (c.direction === 'outgoing') void this.lookup(c.remote.number);
	}
}

export const caller = new Caller();
