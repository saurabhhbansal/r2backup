package cli

import (
	"context"
	"testing"
	"time"

	"github.com/saurabhhbansal/r2backup/internal/account"
	"github.com/saurabhhbansal/r2backup/internal/creds"
)

// A computer signed in without its keys -- the fetch right after signing in
// failed -- gets them from the account the next time the panel opens,
// instead of being asked for a Drime token the account was keeping.
func TestPanelOpenPullsKeysASignedInComputerIsMissing(t *testing.T) {
	tb := trayForTest(t)
	w, stop := newFakeWorker(t)
	defer stop()
	// A session the panel can read the email and expiry out of.
	w.mu.Lock()
	w.token = fakeToken(`{"sub":"me@example.com","exp":4000000000}`)
	w.mu.Unlock()
	check := pullCheck
	pullCheck = func(context.Context, creds.Credentials) error { return nil }
	t.Cleanup(func() { pullCheck = check })
	storeKeys(t, account.StoredKeys{Primary: &b2Keys, Purpose: purposeBoth})

	// Signed in, as if the sign-in finished and the key fetch did not.
	ctx := context.Background()
	c := accountClient()
	ch, err := c.Verify(ctx, "me@example.com", "123456")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.VerifyPIN(ctx, ch, testPIN)
	if err != nil {
		t.Fatal(err)
	}
	if err := account.SaveSession(s); err != nil {
		t.Fatal(err)
	}
	if tb.d.app.creds.Exists() {
		t.Fatal("keys here before the panel opened")
	}

	if _, err := call(t, tb, "panelOpened", nil); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); !tb.d.app.creds.Exists() && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if got, err := tb.d.app.creds.Load(); err != nil || got != b2Keys {
		t.Fatalf("keys after the panel opened: %v", err)
	}
	st, err := tb.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Notice == "" {
		t.Error("the panel was not told the keys came back")
	}
}

// Signed out, the panel opening asks the account for nothing.
func TestPanelOpenSignedOutPullsNothing(t *testing.T) {
	tb := trayForTest(t)
	t.Setenv(EnvAccountAPI, "http://127.0.0.1:1")
	tb.pullMissingKeys()
	if tb.d.app.creds.Exists() {
		t.Fatal("keys appeared while signed out")
	}
}
