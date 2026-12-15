package whatsapp

import (
	"context"
	"fmt"
	"os"
	"testing"
)

// cs sarvam <key>: a key Sarvam accepts is saved (only you can read it); a
// refused or malformed one is never saved.
func TestSaveSarvamKey(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	t.Setenv("SARVAM_API_KEY", "")
	old := checkSarvamKey
	defer func() { checkSarvamKey = old }()
	checkSarvamKey = func(_ context.Context, k string) error {
		if k != "good" {
			return fmt.Errorf("refused")
		}
		return nil
	}
	if SaveSarvamKey(context.Background(), "bad") == nil || SaveSarvamKey(context.Background(), "a b") == nil {
		t.Fatal("bad key accepted")
	}
	if ok, _ := SarvamKeySet(); ok {
		t.Fatal("bad key saved")
	}
	if err := SaveSarvamKey(context.Background(), " good\n"); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(SarvamKeyPath())
	if ok, _ := SarvamKeySet(); !ok || sarvamKey() != "good" || st.Mode().Perm() != 0o600 {
		t.Fatalf("saved: %v %q %v", ok, sarvamKey(), st.Mode())
	}
}
