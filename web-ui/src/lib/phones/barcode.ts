/**
 * Reading a MAC address from the barcodes the camera sees, with the
 * browser's BarcodeDetector (Chromium on Android, macOS and ChromeOS).
 */
import { readMAC } from './phones.ts';

interface Detector {
	detect(source: HTMLVideoElement): Promise<{ rawValue: string }[]>;
}
interface DetectorClass {
	new (options: { formats: string[] }): Detector;
	getSupportedFormats(): Promise<string[]>;
}

/** The barcodes phone makers print the MAC address in */
const FORMATS = ['code_128', 'code_39', 'code_93', 'qr_code', 'data_matrix'];

const detectorClass = () => (globalThis as { BarcodeDetector?: DetectorClass }).BarcodeDetector;

/** The formats of FORMATS this browser reads; none without a camera or a detector */
export async function barcodeFormats(): Promise<string[]> {
	const Class = detectorClass();
	if (!Class || !navigator.mediaDevices?.getUserMedia) return [];
	try {
		const known = await Class.getSupportedFormats();
		return FORMATS.filter((f) => known.includes(f));
	} catch {
		return [];
	}
}

/** A label also has a serial number: the MAC address in view, null for none, 'several' for more than one */
export function macInView(values: readonly string[]): string | null {
	const found = new Set(values.map(readMAC).filter((m) => m !== null));
	return found.size > 1 ? 'several' : ([...found][0] ?? null);
}

/** Reads the barcodes a playing video shows now */
export function barcodeReader(formats: string[]): (video: HTMLVideoElement) => Promise<string | null> {
	const Class = detectorClass();
	if (!Class) throw new Error('no BarcodeDetector');
	const detector = new Class({ formats });
	return async (video) => macInView((await detector.detect(video)).map((b) => b.rawValue));
}
