package pluginhost

import "fmt"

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

// wasmCallerLookup builds a realistic WebAssembly caller-lookup module with
// `entries` embedded directory records (128 bytes each: 32-byte digit key +
// 96-byte JSON response). Given a JSON payload like `{"number":"+49 (30) 23125-417"}`,
// it strips non-digits into a scratch buffer, scans all `entries` records
// sequentially (placing the matching record last for worst-case linear scan),
// and returns the matching JSON payload.
func wasmCallerLookup(entries int) []byte {
	if entries < 1 {
		entries = 1
	}
	const (
		normBuf   = 512
		inBuf     = 1024
		tableBase = 4096
		recStride = 128
		valOff    = 32
	)
	tableBytes := make([]byte, entries*recStride)
	for i := 0; i < entries; i++ {
		off := i * recStride
		var key, val string
		if i == entries-1 {
			key = "493023125417"
			val = `{"name":"Nordlicht Baeckerei","source":"crm"}`
		} else {
			key = fmt.Sprintf("49309900%04d", i)
			val = fmt.Sprintf(`{"name":"Contact %04d","source":"crm"}`, i)
		}
		copy(tableBytes[off:off+valOff-1], key)
		copy(tableBytes[off+valOff:off+recStride-1], val)
	}
	totalMemBytes := tableBase + len(tableBytes)
	pages := (totalMemBytes + WasmPageBytes - 1) / WasmPageBytes
	if pages < 2 {
		pages = 2
	}

	// Type 0: (i32) -> (i32)
	// Type 1: (i32, i32) -> (i64)
	typeSec := wasmSection(1, []byte{
		2,
		0x60, 1, 0x7f, 1, 0x7f,
		0x60, 2, 0x7f, 0x7f, 1, 0x7e,
	})
	funcSec := wasmSection(3, []byte{2, 0, 1})
	memPayload := []byte{1, 0x00}
	memPayload = appendULEB128(memPayload, uint32(pages))
	memSec := wasmSection(5, memPayload)

	expPayload := []byte{3}
	expPayload = append(expPayload, wasmExport("memory", 0x02, 0)...)
	expPayload = append(expPayload, wasmExport("alloc", 0x00, 0)...)
	expPayload = append(expPayload, wasmExport("run", 0x00, 1)...)
	expSec := wasmSection(7, expPayload)

	allocBody := wasmCodeBody([]byte{0}, append([]byte{0x41}, appendSLEB128(nil, inBuf)...))

	// run(inPtr=0, inLen=1) -> i64
	// Locals (6 x i32):
	//   2: i (loop index)
	//   3: b (byte)
	//   4: nlen (normalized digit length)
	//   5: recOff (current record byte offset)
	//   6: j (char compare index)
	//   7: outLen (matched JSON length)
	locals := []byte{1, 6, 0x7f}
	var ins []byte
	i32Const := func(v int32) {
		ins = append(ins, 0x41)
		ins = appendSLEB128(ins, v)
	}

	// Phase 1: extract ASCII digits ('0'..'9') from input into normBuf (max 30 digits).
	ins = append(ins,
		0x02, 0x40, // block $normDone
		0x03, 0x40, // loop $norm
		0x20, 0x02, // i
		0x20, 0x01, // inLen
		0x4f,       // i32.ge_u
		0x0d, 0x01, // br_if $normDone

		// b = mem[inPtr + i]
		0x20, 0x00,
		0x20, 0x02,
		0x6a,             // i32.add
		0x2d, 0x00, 0x00, // i32.load8_u
		0x22, 0x03, // local.tee 3 (b)

		// if b >= '0' && b <= '9' && nlen < 30
		0x41, '0',
		0x4f, // i32.ge_u
		0x20, 0x03,
		0x41, '9',
		0x4d, // i32.le_u
		0x71, // i32.and
		0x20, 0x04,
		0x41, 30,
		0x49,       // i32.lt_u
		0x71,       // i32.and
		0x04, 0x40, // if
	)
	i32Const(normBuf)
	ins = append(ins,
		0x20, 0x04,
		0x6a,       // normBuf + nlen
		0x20, 0x03, // b
		0x3a, 0x00, 0x00, // i32.store8
		0x20, 0x04, 0x41, 0x01, 0x6a, 0x21, 0x04, // nlen++
		0x0b, // end if

		// i++
		0x20, 0x02, 0x41, 0x01, 0x6a, 0x21, 0x02,
		0x0c, 0x00, // br $norm
		0x0b, // end loop
		0x0b, // end block $normDone
	)

	// Phase 2: linear scan through `entries` records at tableBase.
	ins = append(ins, 0x41, 0x00, 0x21, 0x02) // i = 0
	ins = append(ins,
		0x02, 0x40, // block $scanDone
		0x03, 0x40, // loop $scan
		0x20, 0x02, // i
	)
	i32Const(int32(entries))
	ins = append(ins,
		0x4f,       // i32.ge_u
		0x0d, 0x01, // br_if $scanDone
	)
	// recOff = tableBase + i * recStride
	i32Const(tableBase)
	ins = append(ins, 0x20, 0x02)
	i32Const(recStride)
	ins = append(ins,
		0x6c,       // i32.mul
		0x6a,       // i32.add
		0x21, 0x05, // local.set 5 (recOff)
		0x41, 0x00, 0x21, 0x06, // j = 0

		// block $mismatch
		0x02, 0x40,
		0x03, 0x40, // loop $cmp
		0x20, 0x06, // j
		0x20, 0x04, // nlen
		0x4f,       // i32.ge_u
		0x0d, 0x01, // br_if $mismatch? Wait: if j >= nlen, all digits matched!
	)
	// Fix: check j == nlen -> check trailing NUL and return!
	// Pop last 2 bytes (br_if) and handle cleanly:
	ins = ins[:len(ins)-2]
	ins = append(ins,
		0x04, 0x40, // if j >= nlen (all digits matched so far)
		// check mem[recOff + nlen] == 0
		0x20, 0x05, 0x20, 0x04, 0x6a, 0x2d, 0x00, 0x00,
		0x45,       // i32.eqz
		0x04, 0x40, // if exact match -> compute outLen and return
		0x41, 0x00, 0x21, 0x07, // outLen = 0
		0x02, 0x40, // block $lenDone
		0x03, 0x40, // loop $len
		0x20, 0x05,
	)
	i32Const(valOff)
	ins = append(ins,
		0x6a, 0x20, 0x07, 0x6a, 0x2d, 0x00, 0x00, // mem[recOff + valOff + outLen]
		0x45,       // i32.eqz
		0x0d, 0x01, // br_if $lenDone
		0x20, 0x07, 0x41, 0x01, 0x6a, 0x21, 0x07, // outLen++
		0x0c, 0x00, // br $len
		0x0b, // end loop
		0x0b, // end block $lenDone
		// return ((recOff + valOff) << 32) | outLen
		0x20, 0x05,
	)
	i32Const(valOff)
	ins = append(ins,
		0x6a,
		0xad,       // i64.extend_i32_u
		0x42, 0x20, // i64.const 32
		0x86, // i64.shl
		0x20, 0x07,
		0xad,       // i64.extend_i32_u
		0x84,       // i64.or
		0x0f,       // return
		0x0b,       // end if exact match
		0x0c, 0x02, // br $mismatch (prefix matched but key longer)
		0x0b, // end if j >= nlen
	)

	// Compare mem[normBuf + j] vs mem[recOff + j]
	i32Const(normBuf)
	ins = append(ins,
		0x20, 0x06, 0x6a, 0x2d, 0x00, 0x00,
		0x20, 0x05, 0x20, 0x06, 0x6a, 0x2d, 0x00, 0x00,
		0x47,       // i32.ne
		0x0d, 0x01, // br_if $mismatch
		0x20, 0x06, 0x41, 0x01, 0x6a, 0x21, 0x06, // j++
		0x0c, 0x00, // br $cmp
		0x0b, // end loop $cmp
		0x0b, // end block $mismatch

		// i++
		0x20, 0x02, 0x41, 0x01, 0x6a, 0x21, 0x02,
		0x0c, 0x00, // br $scan
		0x0b, // end loop $scan
		0x0b, // end block $scanDone

		// No match -> return 0
		0x42, 0x00,
	)

	runBody := wasmCodeBody(locals, ins)
	codePayload := append([]byte{2}, allocBody...)
	codePayload = append(codePayload, runBody...)
	codeSec := wasmSection(10, codePayload)

	// Data section (id 11): active segment initializing memory 0 at offset tableBase.
	dataPayload := []byte{1, 0x00, 0x41}
	dataPayload = appendSLEB128(dataPayload, tableBase)
	dataPayload = append(dataPayload, 0x0b)
	dataPayload = appendULEB128(dataPayload, uint32(len(tableBytes)))
	dataPayload = append(dataPayload, tableBytes...)
	dataSec := wasmSection(11, dataPayload)

	return wasmModule(typeSec, funcSec, memSec, expSec, codeSec, dataSec)
}
