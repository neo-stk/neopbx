package recording

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Encrypted recordings: the file is cut into chunks of chunkSize bytes and
// each chunk is sealed with AES-256-GCM under a key made from the server
// secret. A chunk can be opened alone, so a player can jump into the
// middle of a recording (HTTP ranges) without reading what comes before.
//
//	header   magic "NPREC1\x00\x00", chunk size (uint32), plain size
//	         (uint64), nonce prefix (8 bytes): 28 bytes
//	chunk i  AES-GCM of the plain bytes [i*chunkSize, (i+1)*chunkSize),
//	         nonce = prefix || i (uint32, big endian), the header as
//	         additional data; 16 bytes longer than the plain chunk
//
// The header is in every chunk's additional data, so chunks cannot be moved
// between files or reordered, and a cut file fails at its last chunk.

const (
	cryptMagic    = "NPREC1\x00\x00"
	headerSize    = 8 + 4 + 8 + 8
	chunkSize     = 64 << 10
	tagSize       = 16
	keyPurpose    = "neopbx recordings v1"
	speechPurpose = "neopbx recording speech v1"
	encryptedEx   = ".enc"
	SpeechPrefix  = "nprec-speech-v1:"
)

// ErrDecrypt is a file that does not open with this server's secret, or
// was changed.
var ErrDecrypt = errors.New("recording: the file does not open with this server's secret")

// Key is the key encrypted recordings are sealed with.
type Key struct{ aead, speech cipher.AEAD }

// NewKey makes the recordings' key from the server secret.
func NewKey(serverSecret string) (*Key, error) {
	if len(serverSecret) < 16 {
		return nil, errors.New("recording: the server secret is shorter than 16 characters")
	}
	audio, err := deriveKey(serverSecret, keyPurpose)
	if err != nil {
		return nil, err
	}
	speech, err := deriveKey(serverSecret, speechPurpose)
	if err != nil {
		return nil, err
	}
	return &Key{aead: audio, speech: speech}, nil
}

func deriveKey(serverSecret, purpose string) (cipher.AEAD, error) {
	mac := hmac.New(sha256.New, []byte(serverSecret))
	mac.Write([]byte(purpose))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (key *Key) SealSpeech(id, field, text string) (string, error) {
	if text == "" || (field == "segments" && text == "[]") {
		return text, nil
	}
	nonce := make([]byte, key.speech.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := key.speech.Seal(nonce, nonce, []byte(text), []byte(SpeechPrefix+field+":"+id))
	return SpeechPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (key *Key) OpenSpeech(id, field, text string) (string, error) {
	if text == "" || (field == "segments" && text == "[]") {
		return text, nil
	}
	encoded, ok := strings.CutPrefix(text, SpeechPrefix)
	if !ok {
		return "", ErrDecrypt
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	size := key.speech.NonceSize()
	if err != nil || len(raw) < size {
		return "", ErrDecrypt
	}
	plain, err := key.speech.Open(nil, raw[:size], raw[size:], []byte(SpeechPrefix+field+":"+id))
	if err != nil {
		return "", ErrDecrypt
	}
	return string(plain), nil
}

func nonceFor(prefix []byte, i uint32) []byte {
	n := make([]byte, 12)
	copy(n, prefix)
	binary.BigEndian.PutUint32(n[8:], i)
	return n
}

// Encrypt copies plain (size bytes) to w in the encrypted form.
func (k *Key) Encrypt(w io.Writer, plain io.Reader, size int64) error {
	header := make([]byte, headerSize)
	copy(header, cryptMagic)
	binary.BigEndian.PutUint32(header[8:], chunkSize)
	binary.BigEndian.PutUint64(header[12:], uint64(size))
	if _, err := rand.Read(header[20:]); err != nil {
		return err
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	buf := make([]byte, chunkSize)
	var done int64
	for i := uint32(0); done < size; i++ {
		n := int64(chunkSize)
		if size-done < n {
			n = size - done
		}
		if _, err := io.ReadFull(plain, buf[:n]); err != nil {
			return err
		}
		if _, err := w.Write(k.aead.Seal(nil, nonceFor(header[20:], i), buf[:n], header)); err != nil {
			return err
		}
		done += n
	}
	return nil
}

// Reader reads an encrypted file as its plain bytes. It is an
// io.ReadSeeker, so http.ServeContent answers ranges from it.
type Reader struct {
	k      *Key
	src    io.ReaderAt
	header []byte
	size   int64
	chunk  int64
	pos    int64
	// cached is the plain text of chunk cachedIdx.
	cachedIdx int64
	cached    []byte
}

// OpenReader reads the header of an encrypted file.
func (k *Key) OpenReader(src io.ReaderAt) (*Reader, error) {
	header := make([]byte, headerSize)
	if _, err := src.ReadAt(header, 0); err != nil {
		return nil, ErrDecrypt
	}
	if string(header[:8]) != cryptMagic {
		return nil, ErrDecrypt
	}
	chunk := int64(binary.BigEndian.Uint32(header[8:]))
	if chunk <= 0 || chunk > 16<<20 {
		return nil, ErrDecrypt
	}
	return &Reader{k: k, src: src, header: header, size: int64(binary.BigEndian.Uint64(header[12:])), chunk: chunk, cachedIdx: -1}, nil
}

// Size is the plain size.
func (r *Reader) Size() int64 { return r.size }

func (r *Reader) load(idx int64) error {
	if idx == r.cachedIdx {
		return nil
	}
	plainLen := r.chunk
	if rest := r.size - idx*r.chunk; rest < plainLen {
		plainLen = rest
	}
	sealed := make([]byte, plainLen+tagSize)
	off := headerSize + idx*(r.chunk+tagSize)
	n, err := r.src.ReadAt(sealed, off)
	if n < len(sealed) {
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		return ErrDecrypt
	}
	plain, err := r.k.aead.Open(sealed[:0], nonceFor(r.header[20:], uint32(idx)), sealed, r.header)
	if err != nil {
		return ErrDecrypt
	}
	r.cached, r.cachedIdx = plain, idx
	return nil
}

// Read reads plain bytes.
func (r *Reader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	idx := r.pos / r.chunk
	if err := r.load(idx); err != nil {
		return 0, err
	}
	n := copy(p, r.cached[r.pos-idx*r.chunk:])
	r.pos += int64(n)
	return n, nil
}

// Seek moves in the plain bytes.
func (r *Reader) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = r.pos + offset
	case io.SeekEnd:
		abs = r.size + offset
	default:
		return 0, fmt.Errorf("recording: bad whence %d", whence)
	}
	if abs < 0 {
		return 0, errors.New("recording: seek before the start")
	}
	r.pos = abs
	return abs, nil
}
