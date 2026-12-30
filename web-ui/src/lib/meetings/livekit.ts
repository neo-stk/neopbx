/**
 * The room port on livekit-client (pinned in package.json,
 * docs/meetings.md). The library is loaded only when a meeting starts, so
 * the console's other pages never load it. Remote audio plays through
 * audio elements this module keeps in a hidden container.
 */

import type { EndReason, Peer, RoomPort, Source } from './room.ts';
import { ATTR_HAND, participantIdOf, roleOf } from './room.ts';

type LK = typeof import('livekit-client');

export async function liveKitRoom(): Promise<RoomPort> {
	const lk: LK = await import('livekit-client');
	// Test builds (NEOPBX_KIT) let a browser test send its microphone
	// untouched, so noise suppression does not wear its test tone down.
	const raw = __NEOPBX_KIT__ && (window as { neopbxRawAudio?: boolean }).neopbxRawAudio === true;
	const room = new lk.Room({
		adaptiveStream: true,
		dynacast: true,
		disconnectOnPageLeave: true,
		audioCaptureDefaults: raw
			? { echoCancellation: false, noiseSuppression: false, autoGainControl: false }
			: undefined
	});
	const changes = new Set<() => void>();
	const datas = new Set<(topic: string, payload: Uint8Array) => void>();
	const ends = new Set<(reason: EndReason) => void>();
	const audio = document.createElement('div');
	audio.hidden = true;
	audio.dataset.meetingAudio = '';
	document.body.append(audio);
	const changed = () => changes.forEach((fn) => fn());

	const sourceOf: Record<Source, import('livekit-client').Track.Source> = {
		camera: lk.Track.Source.Camera,
		microphone: lk.Track.Source.Microphone,
		screen_share: lk.Track.Source.ScreenShare
	};

	// A microphone or camera the browser opens after the room was left, as when
	// its question is answered late, closes at once
	let left = false;
	const lp = room.localParticipant;
	const createTracks = lp.createTracks.bind(lp);
	lp.createTracks = async (options) => {
		const tracks = await createTracks(options);
		if (!left) return tracks;
		tracks.forEach((tr) => tr.stop());
		throw new Error('the meeting was left');
	};

	const E = lk.RoomEvent;
	for (const ev of [
		E.ParticipantConnected,
		E.ParticipantDisconnected,
		E.TrackSubscribed,
		E.TrackUnsubscribed,
		E.TrackMuted,
		E.TrackUnmuted,
		E.LocalTrackPublished,
		E.LocalTrackUnpublished,
		E.ActiveSpeakersChanged,
		E.ParticipantAttributesChanged,
		E.ParticipantNameChanged,
		E.ConnectionStateChanged
	]) {
		room.on(ev, changed);
	}
	room.on(E.TrackSubscribed, (track) => {
		if (track.kind === lk.Track.Kind.Audio) audio.append(track.attach());
	});
	room.on(E.TrackUnsubscribed, (track) => {
		if (track.kind === lk.Track.Kind.Audio) track.detach().forEach((el) => el.remove());
	});
	room.on(E.DataReceived, (payload, _p, _kind, topic) => datas.forEach((fn) => fn(topic ?? '', payload)));
	room.on(E.Disconnected, (reason) => {
		const R = lk.DisconnectReason;
		const why: EndReason =
			reason === R.CLIENT_INITIATED
				? 'left'
				: reason === R.PARTICIPANT_REMOVED
					? 'removed'
					: reason === R.ROOM_DELETED
						? 'ended'
						: reason === undefined
							? 'network'
							: 'other';
		ends.forEach((fn) => fn(why));
		audio.replaceChildren();
	});

	function peerOf(p: import('livekit-client').Participant, local: boolean): Peer {
		const attrs = p.attributes ?? {};
		const pub = (s: Source) => p.getTrackPublication(sourceOf[s]);
		const on = (s: Source) => {
			const x = pub(s);
			return !!x && !x.isMuted && (local || x.isSubscribed);
		};
		return {
			identity: p.identity,
			participantId: participantIdOf(p.identity, attrs),
			name: p.name || p.identity,
			role: roleOf(attrs),
			hand: attrs[ATTR_HAND] === '1',
			local,
			speaking: p.isSpeaking,
			audioLevel: p.audioLevel,
			micOn: on('microphone'),
			cameraOn: on('camera'),
			screenOn: on('screen_share'),
			phone: p.kind === lk.ParticipantKind.SIP
		};
	}

	function find(identity: string) {
		if (room.localParticipant.identity === identity) return room.localParticipant;
		return room.remoteParticipants.get(identity) ?? null;
	}

	return {
		async connect(url, token) {
			await room.connect(url, token, { autoSubscribe: true });
			await room.startAudio().catch(() => undefined);
		},
		async disconnect() {
			left = true;
			await room.disconnect(true);
			audio.remove();
		},
		async setSource(source, on, deviceId) {
			if (source === 'microphone') await lp.setMicrophoneEnabled(on, deviceId ? { deviceId } : undefined);
			else if (source === 'camera') await lp.setCameraEnabled(on, deviceId ? { deviceId } : undefined);
			else await lp.setScreenShareEnabled(on, { audio: true });
			changed();
		},
		async setDevice(use, deviceId) {
			// LiveKit calls the system's own "default", which not every browser lists
			await room.switchActiveDevice(
				use === 'microphone' ? 'audioinput' : 'audiooutput',
				deviceId || (use === 'microphone' ? 'default' : ''),
				!!deviceId
			);
		},
		peers() {
			return [
				peerOf(room.localParticipant, true),
				...[...room.remoteParticipants.values()].map((p) => peerOf(p, false))
			];
		},
		onChange(fn) {
			changes.add(fn);
			return () => changes.delete(fn);
		},
		onData(fn) {
			datas.add(fn);
			return () => datas.delete(fn);
		},
		onEnded(fn) {
			ends.add(fn);
			return () => ends.delete(fn);
		},
		attach(identity, source, el) {
			const track = find(identity)?.getTrackPublication(sourceOf[source])?.track;
			if (!track) return () => undefined;
			track.attach(el);
			return () => track.detach(el);
		},
		track(identity, source) {
			return find(identity)?.getTrackPublication(sourceOf[source])?.track?.mediaStreamTrack ?? null;
		}
	};
}
