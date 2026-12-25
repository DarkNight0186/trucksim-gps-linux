package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randomHexID() string { return hex.EncodeToString(randomBytes(16)) }

func isHexID(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func unb64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.NewReplacer("+", "-", "/", "_").Replace(s), "=")
	return base64.RawURLEncoding.DecodeString(s)
}

func hmacSHA256(key []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

func gcm(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

// sealEnvelope is base64url(nonce || AES-256-GCM ciphertext || tag).
func sealEnvelope(key, plain []byte) (string, error) { return sealFor(key, plain, nil) }

// sealFor also binds the envelope to a context, so it cannot be moved elsewhere.
func sealFor(key, plain, context []byte) (string, error) {
	a, err := gcm(key)
	if err != nil {
		return "", err
	}
	nonce := randomBytes(a.NonceSize())
	return b64(a.Seal(nonce, nonce, plain, context)), nil
}

func openEnvelope(key []byte, envelope string) ([]byte, error) { return openFor(key, envelope, nil) }

func openFor(key []byte, envelope string, context []byte) ([]byte, error) {
	rawEnv, err := unb64(envelope)
	if err != nil {
		return nil, err
	}
	a, err := gcm(key)
	if err != nil {
		return nil, err
	}
	if len(rawEnv) < a.NonceSize()+a.Overhead() {
		return nil, errors.New("envelope too short")
	}
	return a.Open(nil, rawEnv[:a.NonceSize()], rawEnv[a.NonceSize():], context)
}

// validProof checks HMAC-SHA256(key, deviceId || nonce).
func validProof(key []byte, deviceID, proof, nonce string) bool {
	n, err1 := unb64(nonce)
	p, err2 := unb64(proof)
	return err1 == nil && err2 == nil && hmac.Equal(hmacSHA256(key, []byte(deviceID), n), p)
}
