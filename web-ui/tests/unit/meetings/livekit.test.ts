/**
 * What the meeting page reads of the room as LiveKit reports a change. The
 * room here reports in the library's order (RemoteParticipant.unpublishTrack).
 */
import { expect, test, vi } from 'vitest';
import type { Track } from 'livekit-client';
import { liveKitRoom } from '../../../src/lib/meetings/livekit.ts';

type Publication = { source: Track.Source; isMuted: boolean; isSubscribed: boolean; track?: object };

const { rooms, FakeRoom } = vi.hoisted(() => {
	const rooms: FakeRoom[] = [];
	class FakeRoom {
		heard = new Map<string, ((...args: unknown[]) => void)[]>();
		localParticipant = person('me');
		remoteParticipants = new Map([['kai', person('kai')]]);
		constructor() {
			rooms.push(this);
		}
		on(event: string, fn: (...args: unknown[]) => void) {
			this.heard.set(event, [...(this.heard.get(event) ?? []), fn]);
		}
		emit(event: string, ...args: unknown[]) {
			this.heard.get(event)?.forEach((fn) => fn(...args));
		}
	}
	function person(identity: string) {
		const publications: Publication[] = [];
		return {
			identity,
			name: identity,
			attributes: {},
			isSpeaking: false,
			audioLevel: 0,
			publications,
			createTracks: async () => [],
			getTrackPublication: (source: string) => publications.find((p) => p.source === source)
		};
	}
	return { rooms, FakeRoom };
});
vi.mock('livekit-client', async (original) => ({ ...(await original<object>()), Room: FakeRoom }));

test('a screen that is no longer shared is gone from the last change the page is told of', async () => {
	const { RoomEvent, Track } = await import('livekit-client');
	const port = await liveKitRoom();
	const room = rooms[0]!;
	const kai = room.remoteParticipants.get('kai')!;
	const shares: boolean[] = [];
	port.onChange(() => shares.push(port.peers().find((p) => p.identity === 'kai')!.screenOn));

	const track = { kind: Track.Kind.Video, detach: () => [] };
	const screen = { source: Track.Source.ScreenShare, isMuted: false, isSubscribed: true, track };
	kai.publications.push(screen);
	room.emit(RoomEvent.TrackSubscribed, track, screen, kai);
	expect(shares.at(-1)).toBe(true);

	room.emit(RoomEvent.TrackUnsubscribed, track, screen, kai);
	kai.publications.length = 0;
	room.emit(RoomEvent.TrackUnpublished, screen, kai);
	expect(shares.at(-1)).toBe(false);
});
