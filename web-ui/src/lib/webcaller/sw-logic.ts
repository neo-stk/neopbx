/**
 * What the service worker decides, as pure functions the unit tests run:
 * which requests it answers from its cache (the app's shell only, never
 * an API answer or anything with personal data), and the notification a
 * push message becomes.
 *
 * The service worker has no language files. The app gives it the few
 * sentences it shows (SwTexts) in the person's language when it starts;
 * until then it shows the English ones.
 */

export interface SwTexts {
	incoming: string;
	open_to_answer: string;
	missed: string;
	/** A missed call fax detection took: it sounded like a fax machine */
	missed_fax: string;
	/** A fax arrived: the title, and a body that names nothing of its sender */
	fax: string;
	fax_body: string;
	/** A new voicemail message: the title, and a body that names no caller */
	voicemail: string;
	voicemail_body: string;
	test: string;
	test_body: string;
	chat: string;
	chat_body: string;
	/** Somebody waits to be let into a meeting: the title, and a body that names nobody */
	knock: string;
	knock_body: string;
}

export const ENGLISH_TEXTS: SwTexts = {
	incoming: 'Incoming call',
	open_to_answer: 'Open NeoPBX to answer.',
	missed: 'Missed call',
	missed_fax: 'Missed call, sounded like a fax machine',
	fax: 'New fax',
	fax_body: 'Open NeoPBX to read it.',
	voicemail: 'New voicemail',
	voicemail_body: 'Open NeoPBX to listen to it.',
	test: 'NeoPBX notifications work',
	test_body: 'Incoming calls will show here when no NeoPBX tab is open.',
	chat: 'New chat message',
	chat_body: 'Open NeoPBX to read it.',
	knock: 'Someone is waiting for your meeting',
	knock_body: 'Open the meeting to let them in.'
};

/** What the server pushes (webpush.Message). */
export interface PushMessage {
	type: 'call' | 'missed' | 'test' | 'chat' | 'fax' | 'voicemail' | 'knock';
	call_id?: string;
	/** The fax of a "fax" push: one arrived in a box the person reads */
	fax_id?: string;
	/** The message of a "voicemail" push: a new one in a box the person reads */
	message_id?: string;
	conversation_id?: string;
	/** The link of the meeting of a "knock" push */
	meeting_link?: string;
	at?: string;
	from_name?: string;
	from_number?: string;
	/** A missed call fax detection took and that brought no page */
	as_fax?: boolean;
}

export function readPush(data: unknown): PushMessage | null {
	if (!data || typeof data !== 'object') return null;
	const m = data as Record<string, unknown>;
	if (
		m.type !== 'call' &&
		m.type !== 'missed' &&
		m.type !== 'test' &&
		m.type !== 'chat' &&
		m.type !== 'fax' &&
		m.type !== 'voicemail' &&
		m.type !== 'knock'
	)
		return null;
	const str = (k: string) => (typeof m[k] === 'string' ? (m[k] as string) : undefined);
	return {
		type: m.type,
		call_id: str('call_id'),
		fax_id: str('fax_id'),
		message_id: str('message_id'),
		conversation_id: str('conversation_id'),
		meeting_link: str('meeting_link'),
		at: str('at'),
		from_name: str('from_name'),
		from_number: str('from_number'),
		as_fax: m.as_fax === true || undefined
	};
}

export interface NotificationSpec {
	title: string;
	options: NotificationOptions & { renotify?: boolean };
}

/**
 * The notification of a push message. A call and its missed message share
 * a tag, so "missed" replaces "incoming". The caller shows only when the
 * server put them in (its setting); the click opens the app at
 * scope + "phone?answer=<call id>".
 */
export function notificationFor(
	m: PushMessage,
	texts: SwTexts,
	scope: string,
	icon: string
): NotificationSpec {
	const who = [m.from_name, m.from_number].filter(Boolean).join(' ');
	const tag = m.call_id
		? 'push-call-' + m.call_id
		: m.conversation_id
			? 'push-chat-' + m.conversation_id
			: m.fax_id
				? 'neopbx-fax-' + m.fax_id
				: m.message_id
					? 'neopbx-voicemail-' + m.message_id
					: m.meeting_link
						? 'push-knock-' + m.meeting_link
						: 'push-' + m.type;
	const base = { icon, badge: icon, tag, timestamp: m.at ? Date.parse(m.at) || Date.now() : Date.now() };
	switch (m.type) {
		case 'call':
			return {
				title: texts.incoming,
				options: {
					...base,
					body: who || texts.open_to_answer,
					requireInteraction: true,
					renotify: true,
					data: {
						url: scope + 'phone' + (m.call_id ? '?answer=' + encodeURIComponent(m.call_id) : ''),
						call_id: m.call_id ?? null
					}
				}
			};
		case 'chat':
			// The message names no sender and no text; the click opens the conversation
			return {
				title: texts.chat,
				options: {
					...base,
					body: texts.chat_body,
					data: {
						url:
							scope + 'phone/chat' + (m.conversation_id ? '?c=' + encodeURIComponent(m.conversation_id) : ''),
						call_id: null
					}
				}
			};
		case 'fax':
			// Names no sender: the Fax tab opens the fax if the person still may read it
			return {
				title: texts.fax,
				options: {
					...base,
					body: texts.fax_body,
					data: {
						url: scope + 'phone/fax' + (m.fax_id ? '?fax=' + encodeURIComponent(m.fax_id) : ''),
						call_id: null
					}
				}
			};
		case 'voicemail':
			// Names no caller: the Voicemail tab shows the message if the person still may
			return {
				title: texts.voicemail,
				options: {
					...base,
					body: texts.voicemail_body,
					data: { url: scope + 'phone/voicemail', call_id: null }
				}
			};
		case 'knock':
			// Names neither the meeting nor who waits; the click opens the meeting
			return {
				title: texts.knock,
				options: {
					...base,
					body: texts.knock_body,
					renotify: true,
					data: {
						url: scope + (m.meeting_link ? 'meet/' + encodeURIComponent(m.meeting_link) : 'meetings'),
						call_id: null
					}
				}
			};
		case 'missed':
			return {
				title: m.as_fax ? texts.missed_fax : texts.missed,
				options: { ...base, body: who, data: { url: scope + 'phone/history?show=missed', call_id: null } }
			};
		default:
			return {
				title: texts.test,
				options: { ...base, body: texts.test_body, data: { url: scope + 'phone/settings', call_id: null } }
			};
	}
}

/**
 * Whether the service worker answers a request from its cache: GET
 * requests of its own origin for the app's built files and static files.
 * The API, sockets, the boot script with the session's state, the
 * console's branding and uploads always go to the server.
 */
export function cacheable(url: URL, origin: string, assets: ReadonlySet<string>, method: string): boolean {
	if (method !== 'GET' || url.origin !== origin) return false;
	if (/^\/(?:api|ws|console-boot\.js|css|branding|uploads|metrics)(?:[/?]|$)/.test(url.pathname))
		return false;
	return assets.has(url.pathname);
}

/** Whether a request opens a page of the app (a navigation the shell can answer offline). */
export function isAppPage(url: URL, origin: string, scopePath: string): boolean {
	if (url.origin !== origin) return false;
	const p = url.pathname;
	if (!p.startsWith(scopePath)) return false;
	const rest = p.slice(scopePath.length);
	return rest === 'phone' || rest.startsWith('phone/');
}

/**
 * Whether a push's notification goes again as soon as it shows (#1564): a
 * chat message or a fax that a visible web caller tab already tells in the
 * page. The worker still shows it first, since a push without a
 * notification counts against the subscription (Safari) or brings the
 * browser's own notice (Chrome); a hidden tab, or none, keeps it. Who
 * waits for a meeting shows in every page but a meeting's own.
 */
export function shownInPage(
	m: PushMessage,
	windows: { url: string; visibilityState: string }[],
	scope: string
): boolean {
	if (m.type === 'knock')
		return windows.some(
			(w) => w.visibilityState === 'visible' && !new URL(w.url).pathname.startsWith(scope + 'meet/')
		);
	if (m.type !== 'chat' && m.type !== 'fax') return false;
	return windows.some(
		(w) => w.visibilityState === 'visible' && new URL(w.url).pathname.startsWith(scope + 'phone')
	);
}
