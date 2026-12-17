package secret

import (
	"path/filepath"
	"testing"
)

type rowState struct {
	nonce, ct []byte
	aad       int
}

func rowOf(t *testing.T, dir, name string) rowState {
	t.Helper()
	var r rowState
	err := storeFor(t, dir).DB().QueryRow(
		`SELECT nonce, ciphertext, aad FROM secrets WHERE name = ?`, name,
	).Scan(&r.nonce, &r.ct, &r.aad)
	if err != nil {
		t.Fatalf("row %s: %v", name, err)
	}
	return r
}

func TestNewRowIsBound(t *testing.T) {
	st, dir := openSecret(t)
	seed(t, st, "alpha")
	if r := rowOf(t, dir, "alpha"); r.aad != 1 {
		t.Fatalf("aad = %d, want 1", r.aad)
	}
	readable(t, st, "alpha")
}

// sealUnbound writes a row the way releases before S553 did.
func sealUnbound(t *testing.T, st *Store, dir, name, value string) {
	t.Helper()
	st.mu.RLock()
	key := st.keys[st.current]
	ver := st.current
	st.mu.RUnlock()
	gcm, err := newGCM(key)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	nonce[0] = 7
	ct := gcm.Seal(nil, nonce, []byte(value), nil)
	if _, err := storeFor(t, dir).DB().Exec(
		`INSERT INTO secrets (name, nonce, ciphertext, updated_at, key_version, aad)
		 VALUES (?, ?, ?, 'now', ?, 0)`, name, nonce, ct, ver); err != nil {
		t.Fatal(err)
	}
}

func TestOldRowIsResealedOnNew(t *testing.T) {
	st, dir := openSecret(t)
	sealUnbound(t, st, dir, "legacy", "value-of-legacy")
	if r := rowOf(t, dir, "legacy"); r.aad != 0 {
		t.Fatalf("setup aad = %d", r.aad)
	}
	again, err := New(storeFor(t, dir), filepath.Join(dir, KeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	if r := rowOf(t, dir, "legacy"); r.aad != 1 {
		t.Fatalf("aad after New = %d, want 1", r.aad)
	}
	readable(t, again, "legacy")
}

func TestSwappedCiphertextDoesNotOpen(t *testing.T) {
	st, dir := openSecret(t)
	seed(t, st, "alpha", "beta")
	a := rowOf(t, dir, "alpha")
	if _, err := storeFor(t, dir).DB().Exec(
		`UPDATE secrets SET nonce = ?, ciphertext = ? WHERE name = 'beta'`, a.nonce, a.ct); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get("beta"); err == nil {
		t.Fatalf("Get(beta) opened a swapped row: %q", got)
	}
	readable(t, st, "alpha")
}

func TestRekeyKeepsRowsBound(t *testing.T) {
	st, dir := openSecret(t)
	seed(t, st, "alpha", "beta")
	if _, err := st.Rekey(); err != nil {
		t.Fatal(err)
	}
	readable(t, st, "alpha", "beta")
	for _, n := range []string{"alpha", "beta"} {
		if r := rowOf(t, dir, n); r.aad != 1 {
			t.Fatalf("%s aad = %d after rekey", n, r.aad)
		}
	}
	again, err := New(storeFor(t, dir), filepath.Join(dir, KeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	readable(t, again, "alpha", "beta")
}

func TestSecondNewChangesNothing(t *testing.T) {
	st, dir := openSecret(t)
	seed(t, st, "alpha")
	sealUnbound(t, st, dir, "legacy", "value-of-legacy")
	keyPath := filepath.Join(dir, KeyFileName)
	if _, err := New(storeFor(t, dir), keyPath); err != nil {
		t.Fatal(err)
	}
	a1, l1 := rowOf(t, dir, "alpha"), rowOf(t, dir, "legacy")
	again, err := New(storeFor(t, dir), keyPath)
	if err != nil {
		t.Fatal(err)
	}
	a2, l2 := rowOf(t, dir, "alpha"), rowOf(t, dir, "legacy")
	if string(a1.ct) != string(a2.ct) || string(l1.ct) != string(l2.ct) ||
		string(a1.nonce) != string(a2.nonce) || string(l1.nonce) != string(l2.nonce) {
		t.Fatal("second New rewrote rows")
	}
	readable(t, again, "alpha", "legacy")
}
