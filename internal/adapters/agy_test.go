package adapters

import (
	"errors"
	"strings"
	"testing"

	"github.com/gdamigos/cream/internal/adapter"
	"github.com/gdamigos/cream/internal/testutil"
)

func agyEnv(t *testing.T, login string) *testutil.Env {
	t.Helper()
	e := testutil.NewEnv(t, "linux")
	e.Runner.Bins["agy"] = true
	if login != "" {
		e.Runner.Keys[agyService+"/"+agyUser] = login
	}
	return e
}

func agyLogin(email, token string) string {
	return `{"token":{"access_token":"` + token + `","token_type":"Bearer"},"auth_method":"consumer","unified":true,"id_token_email":"` + email + `"}`
}

func TestAgyRoundTrip(t *testing.T) {
	e := agyEnv(t, fixture(t, "agy/keyring.json"))
	a := Agy{}
	if st := a.Status(ctx, e.Env); !st.Installed || !st.LoggedIn || st.Account != "dev@work.example.com" {
		t.Fatalf("status = %+v", st)
	}
	w := e.Profile(t, "work")
	if acct, err := a.Import(ctx, e.Env, w); err != nil || acct.Label != "dev@work.example.com" {
		t.Fatalf("%v %v", acct, err)
	}
	e.Runner.Keys[agyService+"/"+agyUser] = agyLogin("me@home.example.com", "SECRET2")
	h := e.Profile(t, "home")
	if _, err := a.Import(ctx, e.Env, h); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Activate(ctx, e.Env, w, true); err != nil || strings.Contains(e.Runner.Keys[agyService+"/"+agyUser], "FAKE-ACCESS") {
		t.Fatalf("dry run changed the keyring: %v", err)
	}
	if _, err := a.Activate(ctx, e.Env, w, false); err != nil {
		t.Fatal(err)
	}
	if e.Runner.Keys[agyService+"/"+agyUser] != fixture(t, "agy/keyring.json") {
		t.Fatal("keyring item not restored byte for byte")
	}
	if _, err := a.Activate(ctx, e.Env, e.Profile(t, "empty"), false); !errors.As(err, &adapter.ErrNotImported{}) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := a.SessionEnv(ctx, e.Env, w); !strings.Contains(err.Error(), "cream use work --only agy") {
		t.Fatalf("session env err = %v", err)
	}
}

func TestAgyNotInstalled(t *testing.T) {
	e := testutil.NewEnv(t, "linux")
	e.Runner.Keys[agyService+"/"+agyUser] = agyLogin("w@corp.com", "SECRET")
	a := Agy{}
	if st := a.Status(ctx, e.Env); st.Installed || st.LoggedIn {
		t.Fatalf("status = %+v", st)
	}
	if locked, _, err := a.Lock(ctx, e.Env, "k", "", false); locked || err != nil {
		t.Fatalf("lock: %v %v", locked, err)
	}
	if s, err := a.Snapshot(e.Env); s != nil || err != nil {
		t.Fatalf("snapshot: %v %v", s, err)
	}
}

func TestAgyLockUnlock(t *testing.T) {
	e := agyEnv(t, agyLogin("w@corp.com", "SECRET"))
	a := Agy{}
	if locked, _, err := a.Lock(ctx, e.Env, "k", "other@corp.com", false); locked || err != nil {
		t.Fatalf("locked another account: %v %v", locked, err)
	}
	if locked, _, err := a.Lock(ctx, e.Env, "k", "w@corp.com", false); err != nil || !locked {
		t.Fatalf("lock: %v %v", locked, err)
	}
	if _, ok := e.Runner.Keys[agyService+"/"+agyUser]; ok {
		t.Fatal("keyring item still there after lock")
	}
	if st := a.Status(ctx, e.Env); st.LoggedIn {
		t.Fatal("still logged in after lock")
	}
	if restored, _, err := a.Unlock(ctx, e.Env, "k", false); err != nil || !restored || !strings.Contains(e.Runner.Keys[agyService+"/"+agyUser], "SECRET") {
		t.Fatalf("unlock: %v %v", restored, err)
	}
	if _, err := e.Mem.Get("k"); err == nil {
		t.Fatal("lock entry kept after unlock")
	}
}

func TestAgySnapshot(t *testing.T) {
	e := agyEnv(t, agyLogin("w@corp.com", "SECRET"))
	a := Agy{}
	s, err := a.Snapshot(e.Env)
	if err != nil {
		t.Fatal(err)
	}
	e.Runner.Keys[agyService+"/"+agyUser] = agyLogin("h@home.com", "OTHER")
	if err := a.RestoreSnapshot(e.Env, s); err != nil || !strings.Contains(e.Runner.Keys[agyService+"/"+agyUser], "SECRET") {
		t.Fatalf("restore: %v", err)
	}
	// no login at snapshot time means restoring logs agy out
	delete(e.Runner.Keys, agyService+"/"+agyUser)
	empty, err := a.Snapshot(e.Env)
	if err != nil || empty == nil {
		t.Fatalf("empty snapshot: %v %v", empty, err)
	}
	e.Runner.Keys[agyService+"/"+agyUser] = agyLogin("h@home.com", "OTHER")
	if err := a.RestoreSnapshot(e.Env, empty); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Runner.Keys[agyService+"/"+agyUser]; ok {
		t.Fatal("restoring an empty snapshot kept the login")
	}
}
