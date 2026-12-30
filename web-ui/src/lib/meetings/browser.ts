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

export function browserDeps(): SessionDeps {
	return {
		info: api.meetingInfo,
		join: api.joinMeeting,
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
