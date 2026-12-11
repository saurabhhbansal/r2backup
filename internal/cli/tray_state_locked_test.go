package cli

import (
	"testing"

	"github.com/saurabhhbansal/r2backup/internal/account"
	"github.com/saurabhhbansal/r2backup/internal/config"
	"github.com/saurabhhbansal/r2backup/internal/index"
	"github.com/saurabhhbansal/r2backup/internal/tray"
)

// holdIndex opens the index the way a running backup does, holding bbolt's
// lock until the test ends.
func holdIndex(t *testing.T) {
	t.Helper()
	p, err := config.IndexPath()
	if err != nil {
		t.Fatal(err)
	}
	held, err := index.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })
}

// A panel opened while a backup holds the index -- a scheduled run of a big
// folder holds it for an hour or more -- has nothing loaded yet to fall back
// on. It must still say who is signed in: a blank state reads as signed out,
// and the panel sends someone who has just signed in back to the sign-in
// screen every two seconds, for as long as the backup runs.
func TestPanelStateWhileABackupHoldsTheIndex(t *testing.T) {
	tb := trayForTest(t)
	if err := account.SaveToken(fakeToken(`{"sub":"me@example.com","exp":4000000000}`)); err != nil {
		t.Fatal(err)
	}
	holdIndex(t)

	st, err := tb.State(t.Context())
	if err != nil {
		t.Fatalf("State while the index is held: %v", err)
	}
	if !st.SignedIn || st.Email != "me@example.com" || st.Mode != accountModeAccount {
		t.Fatalf("signed in, index held: signedIn %v email %q mode %q", st.SignedIn, st.Email, st.Mode)
	}
	if st.Status.Kind == tray.KindAttention {
		t.Errorf("a backup holding the index is not a problem: %+v", st.Status)
	}
}

// Without an account the same: "no account" must stick, not bounce back to
// the getting-started screen with an error.
func TestPanelStateWithoutAccountWhileABackupHoldsTheIndex(t *testing.T) {
	tb := trayForTest(t)
	holdIndex(t)
	if _, err := call(t, tb, "useLocal", nil); err != nil {
		t.Fatal(err)
	}
	st, err := tb.State(t.Context())
	if err != nil {
		t.Fatalf("State while the index is held: %v", err)
	}
	if st.Mode != accountModeLocal || st.SignedIn {
		t.Fatalf("no account, index held: mode %q signedIn %v", st.Mode, st.SignedIn)
	}
}
