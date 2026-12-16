package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// sigStore keeps Gemini's thought signatures that a tool call's id refers
// to (#2411), one file per signature under magpie's folder, named by its
// hash: the same signature is one file however often it comes, and two
// magpies writing it write the same bytes. A file is written whole
// (temp-and-rename) so a reader never sees half of one. A signature not
// read for sigKeep is removed; its call then goes to Gemini as unsigned
// history, which Gemini takes.
const (
	sigKeyBytes = 12 // 16 base64url characters in the id
	sigKeep     = 90 * 24 * time.Hour
)

var (
	sigDir = func() string { return filepath.Join(settings.Dir(), "gemini-signatures") }
	sigNow = time.Now // tests move it

	sigPruneMu   sync.Mutex
	sigPrunedAt  time.Time
	sigPruneTick = time.Hour // a write lists the folder at most this often
)

// Every request carries its whole conversation, and every call in it
// that refers to a kept signature had its file's time set again: a
// Chtimes per call per turn (on Windows an open, SetFileTime and close),
// so an agent 300 calls in at a few turns a second spent a core on it.
// The time is read only by pruning, which keeps what was used within
// sigKeep, so a file is marked when this process first uses it and then
// at most once a sigTouchEvery, far under sigKeep. Its content is held
// once read (sigHeld below).
const (
	sigTouchEvery  = 24 * time.Hour
	sigTouchedMost = 100_000 // paths remembered; past it all are let go
)

var (
	sigTouchMu sync.Mutex
	sigTouched = map[string]time.Time{} // path: when this process last set its time
)

// sigTouch sets path's time to now when this process hasn't for
// sigTouchEvery; written says the file was just written, so its time is
// now already.
func sigTouch(path string, written bool) {
	now := sigNow()
	sigTouchMu.Lock()
	last, ok := sigTouched[path]
	mark := !written && (!ok || now.Sub(last) >= sigTouchEvery)
	if written || mark {
		if !ok && len(sigTouched) >= sigTouchedMost {
			clear(sigTouched) // a path let go is marked again on its next use
		}
		sigTouched[path] = now
	}
	sigTouchMu.Unlock()
	if mark {
		os.Chtimes(path, now, now)
	}
}

// sigUntouch forgets path once its file is removed.
func sigUntouch(path string) {
	sigTouchMu.Lock()
	delete(sigTouched, path)
	if sig, ok := sigHeld[path]; ok {
		sigHeldBytes -= len(sig)
		delete(sigHeld, path)
	}
	sigTouchMu.Unlock()
}

// A file is named by its own hash, so what once hashed to its key is
// that key's for good: once read or written it is held here, and the
// next turns read none of it again (a read was an open, read and close
// per call per turn, 300 of them on a turn 300 calls in). The store
// forgets a key when its prune removes the file; a file removed or
// changed by hand still reads as it was until magpie starts again,
// never as another signature.
const sigHeldMost = 32 << 20 // bytes held; past it all are let go

var (
	sigHeld      = map[string]string{} // path: its signature, under sigTouchMu
	sigHeldBytes int
)

func sigHold(path, sig string) {
	sigTouchMu.Lock()
	if _, ok := sigHeld[path]; !ok {
		if sigHeldBytes+len(sig) > sigHeldMost {
			clear(sigHeld) // a key let go is read from its file again
			sigHeldBytes = 0
		}
		sigHeld[path] = sig
		sigHeldBytes += len(sig)
	}
	sigTouchMu.Unlock()
}

func sigHeldAt(path string) (string, bool) {
	sigTouchMu.Lock()
	sig, ok := sigHeld[path]
	sigTouchMu.Unlock()
	return sig, ok
}

func sigKey(sig string) string {
	h := sha256.Sum256([]byte(sig))
	return base64.RawURLEncoding.EncodeToString(h[:sigKeyBytes])
}

// keepSignature stores sig and gives the key an id refers to it by, or ""
// when it couldn't be stored: the id then carries the signature itself.
func keepSignature(sig string) string {
	key, dir := sigKey(sig), sigDir()
	path := filepath.Join(dir, key)
	if held, ok := sigHeldAt(path); ok && held == sig {
		sigTouch(path, false)
		return key
	}
	if b, err := os.ReadFile(path); err == nil && string(b) == sig {
		sigHold(path, sig)
		sigTouch(path, false)
		return key
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return ""
	}
	_, werr := tmp.WriteString(sig)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		os.Remove(tmp.Name())
		return ""
	}
	sigHold(path, sig)
	sigTouch(path, true)
	pruneSignatures(dir)
	return key
}

// keptSignature is the signature stored under key, or "" when magpie no
// longer has it or its file doesn't hash to key.
func keptSignature(key string) string {
	if len(key) != base64.RawURLEncoding.EncodedLen(sigKeyBytes) {
		return ""
	}
	if _, err := base64.RawURLEncoding.DecodeString(key); err != nil {
		return ""
	}
	path := filepath.Join(sigDir(), key)
	if sig, ok := sigHeldAt(path); ok {
		sigTouch(path, false)
		return sig
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 || sigKey(string(b)) != key {
		return ""
	}
	sig := string(b)
	sigHold(path, sig)
	sigTouch(path, false)
	return sig
}

// pruneSignatures removes, at most once per sigPruneTick, the signatures
// not read for sigKeep and temp files a write left behind.
func pruneSignatures(dir string) {
	now := sigNow()
	sigPruneMu.Lock()
	if now.Sub(sigPrunedAt) < sigPruneTick {
		sigPruneMu.Unlock()
		return
	}
	sigPrunedAt = now
	sigPruneMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		age := now.Sub(info.ModTime())
		if age > sigKeep || (e.Name()[0] == '.' && age > time.Hour) {
			path := filepath.Join(dir, e.Name())
			if os.Remove(path) == nil {
				sigUntouch(path)
			}
		}
	}
}

// Which provider gave a signature (a reply's tool call or text): a
// signature goes back only to the provider that gave it (ownSignatures).
// Vertex AI and AI Studio serve the same Gemini models, and a routing
// group of both falls over from one to the other mid-conversation; the
// other answers a signature it didn't give with 400 "Corrupted thought
// signature" (mimi001234 on Discord). It is kept beside the signature,
// <key>.by, the provider's id in it, keyed by the signature's hash, so
// it reads the same whichever way the signature came back: in a call's
// id, in extra_content, or in a Gemini client's own thoughtSignature.
const signerExt = ".by"

// noteSigner records that provider by gave sig. A record that couldn't
// be written leaves the signature's giver unknown (signerOf).
func noteSigner(sig, by string) {
	if sig == "" || by == "" || sig == skipSignature {
		return
	}
	dir := sigDir()
	path := filepath.Join(dir, sigKey(sig)+signerExt)
	if b, err := os.ReadFile(path); err == nil && string(b) == by {
		sigTouch(path, false)
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	_, werr := tmp.WriteString(by)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		os.Remove(tmp.Name())
		return
	}
	sigTouch(path, true)
	pruneSignatures(dir)
}

// signerOf is the id of the provider that gave sig, or "" when magpie
// doesn't know: a signature from before signers were kept, one whose
// record couldn't be written or read, or one a client made up.
func signerOf(sig string) string {
	if sig == "" || sig == skipSignature {
		return ""
	}
	path := filepath.Join(sigDir(), sigKey(sig)+signerExt)
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sigTouch(path, false)
	return string(b)
}

// foreignSignature says sig is known to come from a provider other than
// by. A signature whose giver isn't known goes as it did before signers
// were kept: dropping it would cost every conversation from before the
// upgrade its signatures on the very provider that gave them, and the
// one that can't read it says so (signatureRefused), which is answered
// by asking again without.
func foreignSignature(sig, by string) bool {
	from := signerOf(sig)
	return from != "" && from != by
}
