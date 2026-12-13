package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

const SpeechPrefix = "nprec-speech-v1:"

var ErrDecrypt = errors.New("recording: the file does not open with this server's secret")

type SpeechKey struct{ speech cipher.AEAD }

func NewAudioKey(secret string) (cipher.AEAD, error) {
	return deriveKey(secret, "neopbx recordings v1")
}

func NewSpeechKey(secret string) (*SpeechKey, error) {
	speech, err := deriveKey(secret, "neopbx recording speech v1")
	if err != nil {
		return nil, err
	}
	return &SpeechKey{speech: speech}, nil
}

func deriveKey(serverSecret, purpose string) (cipher.AEAD, error) {
	if len(serverSecret) < 16 {
		return nil, errors.New("recording: the server secret is shorter than 16 characters")
	}
	mac := hmac.New(sha256.New, []byte(serverSecret))
	mac.Write([]byte(purpose))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (key *SpeechKey) SealSpeech(id, field, text string) (string, error) {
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

func (key *SpeechKey) OpenSpeech(id, field, text string) (string, error) {
	if text == "" || (field == "segments" && text == "[]") {
		return text, nil
	}
	encoded, ok := strings.CutPrefix(text, SpeechPrefix)
	if !ok || key == nil {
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
