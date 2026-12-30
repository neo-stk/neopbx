/**
 * The room port on livekit-client (pinned in package.json,
 * docs/meetings.md). The library is loaded only when a meeting starts, so
 * the console's other pages never load it. Remote audio plays through
 * audio elements this module keeps in a hidden container.
 *
 * With the blur on, LiveKit never gets the camera's own track: the blur takes
 * it, and only what it gives is published (blur.ts).
 */

import { BlurError, blurCamera, type BlurredCamera } from './blur.ts';
import type { BlurState, EndReason, Peer, RoomPort, Source } from './room.ts';
import { ATTR_HAND, ATTR_SPOTLIGHT, participantIdOf, roleOf } from './room.ts';
import { PICTURE, blurIsTooSlow, constraints, readMedia, type MediaPrefs } from './media.ts';
import { reading } from './stats.ts';

type LK = typeof import('livekit-client');

export async function liveKitRoom(): Promise<RoomPort> {
	const lk: LK = await import('livekit-client');
	// Test builds (NEOPBX_KIT) let a browser test send its microphone
	// untouched, so noise suppression does not wear its test tone down.
	const raw = __NEOPBX_KIT__ && (window as { neopbxRawAudio?: boolean }).neopbxRawAudio === true;
	let prefs = readMedia();
	const room = new lk.Room({ adaptiveStream: true, dynacast: true, disconnectOnPageLeave: true });

	/** ideal: a device that is gone gives way to the browser's choice */
	const from = (id: string) => (id ? { deviceId: { ideal: id } } : {});
	const sound = () =>
		raw
			? { echoCancellation: false, noiseSuppression: false, autoGainControl: false }
			: {
					echoCancellation: prefs.echoCancellation,
					noiseSuppression: prefs.noiseSuppression,
					autoGainControl: prefs.autoGainControl,
					...from(prefs.mic)
				};
	const picture = () => {
		const { width, height, frameRate } = PICTURE[prefs.quality];
		return { resolution: { width, height, frameRate }, ...from(prefs.camera) };
	};
	const encoding = () => {
		const { maxBitrate, frameRate } = PICTURE[prefs.quality];
		return { videoEncoding: { maxBitrate, maxFramerate: frameRate } };
	};
	/** With save data on, the others' pictures come small too */
	const receive = (pub: import('livekit-client').TrackPublication) => {
		if (pub instanceof lk.RemoteTrackPublication && pub.source === lk.Track.Source.Camera)
			pub.setVideoQuality(prefs.quality === 'save' ? lk.VideoQuality.LOW : lk.VideoQuality.HIGH);
	};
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

	const Camera = lk.Track.Source.Camera;
	type LocalTrack = import('livekit-client').LocalTrack;
	const blurs = new Set<(state: BlurState) => void>();
	const blurIs = (state: BlurState) => blurs.forEach((fn) => fn(state));
	let blurred: BlurredCamera | null = null;
	/** A camera that waits for its blur */
	let starting: AbortController | null = null;

	async function startCamera(): Promise<void> {
		if (!prefs.blur) {
			blurIs(null);
			await lp.setCameraEnabled(true, picture(), encoding());
			return;
		}
		if (blurred || starting) return;
		const mine = (starting = new AbortController());
		blurIs('starting');
		let state: BlurState = null;
		try {
			const [track] = (
				await navigator.mediaDevices.getUserMedia(constraints(prefs, false, true))
			).getVideoTracks();
			if (!track) throw new BlurError('camera');
			const got = await blurCamera(track, PICTURE[prefs.quality].frameRate, blurEnded, mine.signal);
			blurred = got;
			await lp.publishTrack(got.track, { source: Camera, ...encoding() });
			if (mine.signal.aborted) await lp.unpublishTrack(got.track);
		} catch (err) {
			if (mine.signal.aborted) return;
			dropBlurred();
			if (!(err instanceof BlurError) || err.why === 'camera') throw err;
			state = err.why;
		} finally {
			// Turned off meanwhile, somebody else says how it is
			if (starting === mine) {
				starting = null;
				blurIs(state);
			}
		}
	}
	function dropBlurred() {
		blurred?.stop();
		blurred = null;
	}
	function blurEnded(why: BlurError['why']) {
		if (why === 'slow') {
			blurIsTooSlow();
			prefs = { ...prefs, blur: false };
		}
		void stopCamera()
			.catch(() => undefined)
			.then(() => {
				blurIs(why === 'camera' ? null : why);
				changed();
			});
	}
	async function stopCamera(): Promise<void> {
		if (!starting && !blurred) return void (await lp.setCameraEnabled(false));
		starting?.abort();
		starting = null;
		const track = blurred?.track;
		dropBlurred();
		blurIs(null);
		if (track && lp.getTrackPublication(Camera)) await lp.unpublishTrack(track);
	}
	/** The server muted the camera or took it away: a blurred one goes off with its light */
	function cameraTaken(pub: import('livekit-client').TrackPublication, p: { identity: string }) {
		if (!blurred || p.identity !== lp.identity || pub.source !== Camera) return;
		if (pub.isMuted || blurred.track.readyState === 'ended') void stopCamera().then(changed, () => undefined);
	}

	const E = lk.RoomEvent;
	for (const ev of [
		E.ParticipantConnected,
		E.ParticipantDisconnected,
		E.TrackSubscribed,
		E.TrackUnsubscribed,
		// The room still has the track as it reports it unsubscribed; these two come once it is gone
		E.TrackSubscriptionStatusChanged,
		E.TrackUnpublished,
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
	room.on(E.TrackMuted, cameraTaken);
	room.on(E.LocalTrackUnpublished, cameraTaken);
	room.on(E.TrackSubscribed, (track, pub) => {
		receive(pub);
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
		starting?.abort();
		dropBlurred();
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
			phone: p.kind === lk.ParticipantKind.SIP,
			spotlight: attrs[ATTR_SPOTLIGHT] === '1'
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
			// Firefox and Safari on a phone choose the speaker themselves
			if (prefs.speaker) await room.switchActiveDevice('audiooutput', prefs.speaker).catch(() => undefined);
		},
		async disconnect() {
			left = true;
			starting?.abort();
			dropBlurred();
			await room.disconnect(true);
			audio.remove();
		},
		async setSource(source, on) {
			if (source === 'microphone') await lp.setMicrophoneEnabled(on, sound());
			else if (source === 'camera') await (on ? startCamera() : stopCamera());
			else await lp.setScreenShareEnabled(on, { audio: true });
			changed();
		},
		async setMedia(next: MediaPrefs) {
			const was = prefs;
			prefs = next;
			if (next.speaker !== was.speaker)
				await room.switchActiveDevice('audiooutput', next.speaker || 'default').catch(() => undefined);
			if (next.quality !== was.quality)
				for (const p of room.remoteParticipants.values()) p.trackPublications.forEach(receive);
			const mic = lp.getTrackPublication(lk.Track.Source.Microphone);
			const heard =
				next.mic !== was.mic ||
				next.echoCancellation !== was.echoCancellation ||
				next.noiseSuppression !== was.noiseSuppression ||
				next.autoGainControl !== was.autoGainControl;
			// A muted one takes them as it is turned on again
			if (heard && mic?.track) {
				if (mic.isMuted) await lp.unpublishTrack(mic.track as import('livekit-client').LocalTrack);
				else await mic.audioTrack?.restartTrack(sound());
			}
			const cam = lp.getTrackPublication(Camera);
			const seen = next.camera !== was.camera || next.quality !== was.quality || next.blur !== was.blur;
			if (seen && (cam?.track || starting)) {
				// Published anew: the sizes sent are set once, as it is published
				const on = !!starting || !cam?.isMuted;
				if (starting || blurred) await stopCamera();
				else await lp.unpublishTrack(cam?.track as LocalTrack);
				if (on) await startCamera();
			} else if (seen) blurIs(null);
			changed();
		},
		async stats() {
			const tracks = [lp, ...room.remoteParticipants.values()].flatMap((p) =>
				[...p.trackPublications.values()].flatMap((pub) => (pub.track ? [pub.track] : []))
			);
			const all = await Promise.all(tracks.map((x) => x.getRTCStatsReport().catch(() => undefined)));
			return reading(all.filter((x) => x !== undefined));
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
		onBlur(fn) {
			blurs.add(fn);
			return () => blurs.delete(fn);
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
