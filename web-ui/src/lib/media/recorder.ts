/**
 * Records the microphone in the browser and hands the recording over as a
 * WAV file. Each browser records in a format of its own (WebM, MP4), which
 * the server does not read, so the browser that made the recording decodes
 * it and it leaves as 16-bit PCM, like any uploaded WAV file. The server
 * checks and converts it all the same.
 */
import { levelOf } from '#lib/webcaller/audio.ts';

/** The rate of the WAV file: the highest the server keeps. */
export const RECORDING_RATE = 16_000;

/** Samples (-1 to 1) of one channel as a 16-bit PCM WAV file. */
export function encodeWAV(samples: Float32Array, rate: number): Blob {
	const view = new DataView(new ArrayBuffer(44 + samples.length * 2));
	const text = (at: number, s: string) => {
		for (let i = 0; i < s.length; i++) view.setUint8(at + i, s.charCodeAt(i));
	};
	text(0, 'RIFF');
	view.setUint32(4, 36 + samples.length * 2, true);
	text(8, 'WAVEfmt ');
	view.setUint32(16, 16, true);
	view.setUint16(20, 1, true);
	view.setUint16(22, 1, true);
	view.setUint32(24, rate, true);
	view.setUint32(28, rate * 2, true);
	view.setUint16(32, 2, true);
	view.setUint16(34, 16, true);
	text(36, 'data');
	view.setUint32(40, samples.length * 2, true);
	samples.forEach((v, i) => {
		const s = Math.max(-1, Math.min(1, v));
		view.setInt16(44 + i * 2, Math.round(s < 0 ? s * 0x8000 : s * 0x7fff), true);
	});
	return new Blob([view.buffer], { type: 'audio/wav' });
}

/** Whether this browser can record at all (only on HTTPS or localhost). */
export function canRecord(): boolean {
	return (
		typeof MediaRecorder !== 'undefined' &&
		typeof navigator !== 'undefined' &&
		!!navigator.mediaDevices?.getUserMedia
	);
}

export interface Recording {
	/** The level of the microphone now, 0 to 100. */
	level(): number;
	/** Ends the recording and closes the microphone. */
	stop(): Promise<File>;
	/** Closes the microphone and drops the recording. */
	cancel(): void;
}

/**
 * Opens the microphone and records. Rejects with the DOMException of
 * getUserMedia (microphoneState and microphoneProblem read it).
 */
export async function startRecording(name = 'recording.wav'): Promise<Recording> {
	const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
	const ctx = new AudioContext();
	const close = () => {
		stream.getTracks().forEach((track) => track.stop());
		if (ctx.state !== 'closed') void ctx.close();
	};
	try {
		const analyser = ctx.createAnalyser();
		analyser.fftSize = 1024;
		ctx.createMediaStreamSource(stream).connect(analyser);
		const block = new Float32Array(analyser.fftSize);
		const recorder = new MediaRecorder(stream);
		const parts: Blob[] = [];
		recorder.ondataavailable = (e) => parts.push(e.data);
		recorder.start();
		return {
			level() {
				analyser.getFloatTimeDomainData(block);
				return levelOf(block);
			},
			async stop() {
				try {
					await new Promise<void>((resolve, reject) => {
						recorder.onstop = () => resolve();
						recorder.onerror = () => reject(new Error('recording failed'));
						if (recorder.state === 'inactive') resolve();
						else recorder.stop();
					});
					const data = await new Blob(parts, { type: recorder.mimeType }).arrayBuffer();
					const decoded = await ctx.decodeAudioData(data);
					// One channel at the server's rate, mixed and resampled by the browser
					const frames = Math.max(1, Math.ceil(decoded.duration * RECORDING_RATE));
					const offline = new OfflineAudioContext(1, frames, RECORDING_RATE);
					const source = offline.createBufferSource();
					source.buffer = decoded;
					source.connect(offline.destination);
					source.start();
					const mono = await offline.startRendering();
					return new File([encodeWAV(mono.getChannelData(0), RECORDING_RATE)], name, { type: 'audio/wav' });
				} finally {
					close();
				}
			},
			cancel() {
				if (recorder.state !== 'inactive') recorder.stop();
				close();
			}
		};
	} catch (err) {
		close();
		throw err;
	}
}
