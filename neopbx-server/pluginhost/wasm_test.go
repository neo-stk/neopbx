package pluginhost

// Minimal hand-assembled WebAssembly 1.0 binary modules for sandbox tests.
// Building them directly in Go avoids any external wat2wasm toolchain dependency.

func appendULEB128(dst []byte, v uint32) []byte {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if v == 0 {
			return dst
		}
	}
}

func appendSLEB128(dst []byte, v int32) []byte {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
			return append(dst, b)
		}
		dst = append(dst, b|0x80)
	}
}

func wasmSection(id byte, payload []byte) []byte {
	out := []byte{id}
	out = appendULEB128(out, uint32(len(payload)))
	return append(out, payload...)
}

func wasmModule(sections ...[]byte) []byte {
	out := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, s := range sections {
		out = append(out, s...)
	}
	return out
}

func wasmExport(name string, kind byte, idx uint32) []byte {
	out := appendULEB128(nil, uint32(len(name)))
	out = append(out, name...)
	out = append(out, kind)
	return appendULEB128(out, idx)
}

func wasmCodeBody(locals []byte, instrs []byte) []byte {
	body := append([]byte{}, locals...)
	body = append(body, instrs...)
	body = append(body, 0x0b) // end
	out := appendULEB128(nil, uint32(len(body)))
	return append(out, body...)
}

// wasmReturn42 exports run() -> i32 returning 42.
func wasmReturn42() []byte {
	// Type 0: () -> (i32)
	typeSec := wasmSection(1, []byte{1, 0x60, 0, 1, 0x7f})
	funcSec := wasmSection(3, []byte{1, 0})
	expSec := wasmSection(7, append([]byte{1}, wasmExport("run", 0x00, 0)...))
	body := wasmCodeBody([]byte{0}, append([]byte{0x41}, appendSLEB128(nil, 42)...))
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, funcSec, expSec, codeSec)
}

// wasmTrapUnreachable exports run() -> i32 that immediately traps with unreachable.
func wasmTrapUnreachable() []byte {
	typeSec := wasmSection(1, []byte{1, 0x60, 0, 1, 0x7f})
	funcSec := wasmSection(3, []byte{1, 0})
	expSec := wasmSection(7, append([]byte{1}, wasmExport("run", 0x00, 0)...))
	body := wasmCodeBody([]byte{0}, []byte{0x00}) // unreachable
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, funcSec, expSec, codeSec)
}

// wasmEndlessLoop exports run() -> i32 with an infinite loop: loop $l; br $l; end.
func wasmEndlessLoop() []byte {
	typeSec := wasmSection(1, []byte{1, 0x60, 0, 1, 0x7f})
	funcSec := wasmSection(3, []byte{1, 0})
	expSec := wasmSection(7, append([]byte{1}, wasmExport("run", 0x00, 0)...))
	// loop (void=0x40), br 0, end, i32.const 0
	instrs := []byte{0x03, 0x40, 0x0c, 0x00, 0x0b, 0x41, 0x00}
	body := wasmCodeBody([]byte{0}, instrs)
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, funcSec, expSec, codeSec)
}

// wasmWithHostImport imports env.secret() -> () and exports run() -> i32.
func wasmWithHostImport() []byte {
	// Type 0: () -> (), Type 1: () -> (i32)
	typeSec := wasmSection(1, []byte{2, 0x60, 0, 0, 0x60, 0, 1, 0x7f})
	// Import 1: "env"."secret" func type 0
	imp := []byte{1, 3, 'e', 'n', 'v', 6, 's', 'e', 'c', 'r', 'e', 't', 0x00, 0}
	impSec := wasmSection(2, imp)
	// Defined func 1 has type 1
	funcSec := wasmSection(3, []byte{1, 1})
	expSec := wasmSection(7, append([]byte{1}, wasmExport("run", 0x00, 1)...))
	body := wasmCodeBody([]byte{0}, []byte{0x10, 0x00, 0x41, 0x00}) // call 0, i32.const 0
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, impSec, funcSec, expSec, codeSec)
}

// wasmDeclareMemory exports memory with initial minPages and run() -> i32 returning memory.size.
func wasmDeclareMemory(minPages uint32) []byte {
	typeSec := wasmSection(1, []byte{1, 0x60, 0, 1, 0x7f})
	funcSec := wasmSection(3, []byte{1, 0})
	memPayload := append([]byte{1, 0x00}, appendULEB128(nil, minPages)...)
	memSec := wasmSection(5, memPayload)
	expPayload := []byte{2}
	expPayload = append(expPayload, wasmExport("memory", 0x02, 0)...)
	expPayload = append(expPayload, wasmExport("run", 0x00, 0)...)
	expSec := wasmSection(7, expPayload)
	// memory.size 0
	body := wasmCodeBody([]byte{0}, []byte{0x3f, 0x00})
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, funcSec, memSec, expSec, codeSec)
}

// wasmEcho exports memory (1 page), alloc(len) -> ptr (fixed offset 1024),
// and run(ptr, len) -> i64 returning (ptr<<32)|len.
func wasmEcho() []byte {
	// Type 0: (i32) -> (i32)
	// Type 1: (i32, i32) -> (i64)
	typeSec := wasmSection(1, []byte{
		2,
		0x60, 1, 0x7f, 1, 0x7f,
		0x60, 2, 0x7f, 0x7f, 1, 0x7e,
	})
	funcSec := wasmSection(3, []byte{2, 0, 1})
	// 16 initial pages (1 MiB) to hold payloads easily
	memSec := wasmSection(5, []byte{1, 0x00, 16})
	expPayload := []byte{3}
	expPayload = append(expPayload, wasmExport("memory", 0x02, 0)...)
	expPayload = append(expPayload, wasmExport("alloc", 0x00, 0)...)
	expPayload = append(expPayload, wasmExport("run", 0x00, 1)...)
	expSec := wasmSection(7, expPayload)

	// alloc: return i32.const 1024
	allocBody := wasmCodeBody([]byte{0}, append([]byte{0x41}, appendSLEB128(nil, 1024)...))
	// run(ptr=0, len=1): (i64.extend_i32_u(ptr) << 32) | i64.extend_i32_u(len)
	runInstrs := []byte{
		0x20, 0x00, // local.get 0 (ptr)
		0xad,       // i64.extend_i32_u
		0x42, 0x20, // i64.const 32
		0x86,       // i64.shl
		0x20, 0x01, // local.get 1 (len)
		0xad, // i64.extend_i32_u
		0x84, // i64.or
	}
	runBody := wasmCodeBody([]byte{0}, runInstrs)
	codePayload := append([]byte{2}, allocBody...)
	codePayload = append(codePayload, runBody...)
	codeSec := wasmSection(10, codePayload)
	return wasmModule(typeSec, funcSec, memSec, expSec, codeSec)
}

// wasmMemoryHogTouch grows linear memory in chunks of chunkPages (64 KiB each),
// writes to every 4 KiB OS page so physical RSS is committed, and stops when
// memory.grow fails (-1). When spinAfterOOM is true it spins in an infinite
// loop while holding the allocated pages until killed by deadline or watchdog.
func wasmMemoryHogTouch(chunkPages int32, spinAfterOOM bool) []byte {
	typeSec := wasmSection(1, []byte{1, 0x60, 0, 1, 0x7f})
	funcSec := wasmSection(3, []byte{1, 0})
	memSec := wasmSection(5, []byte{1, 0x00, 1})
	expPayload := []byte{2}
	expPayload = append(expPayload, wasmExport("memory", 0x02, 0)...)
	expPayload = append(expPayload, wasmExport("run", 0x00, 0)...)
	expSec := wasmSection(7, expPayload)

	// Locals: 3 x i32:
	//   local 0: oldPages (return of memory.grow)
	//   local 1: offset (byte offset being touched)
	//   local 2: endOffset (byte offset end of newly grown chunk)
	locals := []byte{1, 3, 0x7f}

	var instrs []byte
	// block $done (0x02 0x40)
	//   loop $grow (0x03 0x40)
	//     i32.const chunkPages
	//     memory.grow 0 (0x40 0x00)
	//     local.tee 0
	//     i32.const -1
	//     i32.eq (0x46)
	//     br_if 1 ($done)
	//     local.get 0; i32.const 16; i32.shl; local.set 1   (offset = oldPages * 65536)
	//     memory.size 0; i32.const 16; i32.shl; local.set 2 (endOffset = newPages * 65536)
	//     loop $touch (0x03 0x40)
	//       local.get 1; local.get 2; i32.ge_u (0x4f); br_if 1? -> wrap in block!
	instrs = append(instrs,
		0x02, 0x40, // block $done
		0x03, 0x40, // loop $grow
		0x41,
	)
	instrs = appendSLEB128(instrs, chunkPages)
	instrs = append(instrs,
		0x40, 0x00, // memory.grow 0
		0x22, 0x00, // local.tee 0 (oldPages)
		0x41, 0x7f, // i32.const -1
		0x46,       // i32.eq
		0x0d, 0x01, // br_if 1 ($done)

		// local 1 = oldPages << 16
		0x20, 0x00,
		0x41, 0x10,
		0x74, // i32.shl
		0x21, 0x01,

		// local 2 = memory.size << 16
		0x3f, 0x00,
		0x41, 0x10,
		0x74, // i32.shl
		0x21, 0x02,

		// block $touched; loop $touch
		0x02, 0x40,
		0x03, 0x40,
		0x20, 0x01, // offset
		0x20, 0x02, // endOffset
		0x4f,       // i32.ge_u
		0x0d, 0x01, // br_if 1 ($touched)

		// i32.store(offset, 0x55)
		0x20, 0x01,
		0x41,
	)
	instrs = appendSLEB128(instrs, 0x55)
	instrs = append(instrs,
		0x36, 0x02, 0x00, // i32.store align=2 offset=0
		// offset += 4096
		0x20, 0x01,
		0x41,
	)
	instrs = appendSLEB128(instrs, 4096)
	instrs = append(instrs,
		0x6a,       // i32.add
		0x21, 0x01, // local.set 1
		0x0c, 0x00, // br 0 ($touch)
		0x0b, // end $touch
		0x0b, // end $touched

		0x0c, 0x00, // br 0 ($grow)
		0x0b, // end $grow
		0x0b, // end $done
	)

	if spinAfterOOM {
		instrs = append(instrs, 0x03, 0x40, 0x0c, 0x00, 0x0b)
	}
	// return memory.size (pages)
	instrs = append(instrs, 0x3f, 0x00)

	body := wasmCodeBody(locals, instrs)
	codeSec := wasmSection(10, append([]byte{1}, body...))
	return wasmModule(typeSec, funcSec, memSec, expSec, codeSec)
}
