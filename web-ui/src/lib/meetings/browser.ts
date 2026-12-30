/** The real deps of a meeting session: the API and LiveKit. */

import * as api from '#lib/api/meetings.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { liveKitRoom } from './livekit.ts';
import type { SessionDeps } from './session.svelte.ts';

/** Fetched, as a link cannot carry the participant's key, and handed to the browser as a download */
async function saveFile(meeting: string, key: string, file: { id: string; name: string }): Promise<void> {
	const { path, headers } = api.meetingFileRequest(meeting, key, file.id);
	const res = await fetch(link(path), { headers, credentials: 'same-origin' });
	if (!res.ok) throw new Error(t('api_errors.chat_file_not_found'));
	const url = URL.createObjectURL(await res.blob());
	const a = document.createElement('a');
	a.href = url;
	a.download = file.name;
	a.click();
	// The browser reads it after the click
	setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

const GUEST_KEY = 'neopbx.meet.guest';
let guest = '';

/**
 * Says to the server that whoever joins again from this tab is the same
 * person, so that a guest votes once in a poll. It is random and goes with
 * the tab; without storage it lasts until the page is loaded again.
 */
function guestKey(): string {
	try {
		guest ||= sessionStorage.getItem(GUEST_KEY) ?? '';
	} catch {
		// Storage is off
	}
	if (!guest) {
		const bytes = crypto.getRandomValues(new Uint8Array(24));
		guest = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
	}
	try {
		sessionStorage.setItem(GUEST_KEY, guest);
	} catch {
		// Storage is off
	}
	return guest;
}

export function browserDeps(): SessionDeps {
	return {
		info: api.meetingInfo,
		join: (link, name, passcode) => api.joinMeeting(link, name, passcode, guestKey()),
		me: (link, key) => api.meetingMe(link, key),
		token: api.meetingToken,
		leave: api.leaveMeeting,
		participants: api.meetingParticipants,
		messages: api.meetingMessages,
		post: api.postMessage,
		act: api.actOnParticipant,
		meetingAct: api.actOnMeeting,
		hand: api.raiseHand,
		dialOut: api.dialOut,
		questions: api.meetingQuestions,
		ask: api.askQuestion,
		actOnQuestion: api.actOnQuestion,
		polls: api.meetingPolls,
		startPoll: api.startPoll,
		vote: api.votePoll,
		actOnPoll: api.actOnPoll,
		sendFile: (link, key, file) => api.sendMeetingFile(link, key, file, file.name),
		saveFile,
		room: liveKitRoom,
		wait: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
		now: () => Date.now()
	};
}
