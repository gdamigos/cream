package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gdamigos/cream/internal/adapter"
	"github.com/gdamigos/cream/internal/config"
	"github.com/gdamigos/cream/internal/fsutil"
	"github.com/gdamigos/cream/internal/vault"
)

// google antigravity cli, its login is one json item in the os keyring written with go-keyring
type Agy struct{}

const (
	agyService = "gemini"
	agyUser    = "antigravity-unified"
	agyTarget  = "OS keyring \"" + agyService + ":" + agyUser + "\""
)

func (Agy) ID() string { return "agy" }

func (Agy) Name() string { return "Antigravity" }

// the login is not a file, Snapshot backs it up
func (Agy) Files(env *adapter.Env) []string { return nil }

func agyInstalled(env *adapter.Env) bool {
	if _, err := env.Run.LookPath("agy"); err == nil {
		return true
	}
	return fsutil.Exists(env.Paths.InHome(".gemini", "antigravity-cli"))
}

func agyRead(env *adapter.Env) (string, bool, error) {
	v, err := env.Keyring().Get(agyService, agyUser)
	if errors.Is(err, adapter.ErrKeyNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, strings.TrimSpace(v) != "", nil
}

func agyLabel(secret string) string {
	var s struct {
		Email string `json:"id_token_email"`
	}
	if json.Unmarshal([]byte(secret), &s) != nil {
		return ""
	}
	return s.Email
}

func (a Agy) Status(ctx context.Context, env *adapter.Env) adapter.Status {
	s := adapter.Status{Installed: agyInstalled(env), Detail: agyTarget}
	if !s.Installed {
		return s
	}
	v, ok, err := agyRead(env)
	if err != nil {
		s.Warning = "can't read the OS keyring: " + err.Error()
		return s
	}
	if ok {
		s.LoggedIn = true
		s.Account = agyLabel(v)
		if s.Account == "" {
			s.Account = "(unknown account)"
		}
	}
	return s
}

func (a Agy) Import(ctx context.Context, env *adapter.Env, p *config.Profile) (*config.Account, error) {
	v, ok, err := agyRead(env)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("not logged in (run `agy login` first)")
	}
	if err := env.Vault.Set(vault.ProfileKey(p.Name, a.ID()), []byte(v)); err != nil {
		return nil, err
	}
	label := agyLabel(v)
	if label == "" {
		label = "antigravity account"
	}
	return &config.Account{Label: label, Imported: time.Now().UTC().Truncate(time.Second)}, nil
}

func (a Agy) Activate(ctx context.Context, env *adapter.Env, p *config.Profile, dryRun bool) ([]adapter.Change, error) {
	b, err := env.Vault.Get(vault.ProfileKey(p.Name, a.ID()))
	if errors.Is(err, vault.ErrNotFound) {
		return nil, adapter.ErrNotImported{Adapter: a.ID(), Profile: p.Name}
	}
	if err != nil {
		return nil, err
	}
	ch := []adapter.Change{{Adapter: a.ID(), Kind: "keyring", Target: agyTarget, Action: "replace"}}
	if dryRun {
		return ch, nil
	}
	return ch, env.Keyring().Set(agyService, agyUser, string(b))
}

func (a Agy) Lock(ctx context.Context, env *adapter.Env, key, account string, dryRun bool) (bool, []adapter.Change, error) {
	if !agyInstalled(env) {
		return false, nil, nil
	}
	v, ok, err := agyRead(env)
	if err != nil || !ok {
		return false, nil, err
	}
	if account != "" && agyLabel(v) != account {
		return false, nil, nil
	}
	ch := []adapter.Change{{Adapter: a.ID(), Kind: "keyring", Target: agyTarget, Action: "delete"}}
	if dryRun {
		return true, ch, nil
	}
	if err := env.Vault.Set(key, []byte(v)); err != nil {
		return false, nil, err
	}
	return true, ch, env.Keyring().Delete(agyService, agyUser)
}

func (a Agy) Unlock(ctx context.Context, env *adapter.Env, key string, dryRun bool) (bool, []adapter.Change, error) {
	b, err := env.Vault.Get(key)
	if errors.Is(err, vault.ErrNotFound) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	ch := []adapter.Change{{Adapter: a.ID(), Kind: "keyring", Target: agyTarget, Action: "restore"}}
	if dryRun {
		return true, ch, nil
	}
	if err := env.Keyring().Set(agyService, agyUser, string(b)); err != nil {
		return false, nil, err
	}
	return true, ch, env.Vault.Delete(key)
}

// agy reads one fixed keyring item and has no env var to point it at another
func (a Agy) SessionEnv(ctx context.Context, env *adapter.Env, p *config.Profile) ([]string, func() error, error) {
	return nil, nil, adapter.SkipError{Reason: "agy keeps a single login in the OS keyring, switch it with `cream use " + p.Name + " --only agy`"}
}

func (a Agy) Verify(ctx context.Context, env *adapter.Env) (string, error) {
	if _, err := env.Run.LookPath("agy"); err != nil {
		return "", errors.New("agy is not installed")
	}
	out, err := env.Run.Run(ctx, nil, nil, "agy", "login", "--status")
	return strings.TrimSpace(string(out)), err
}

// an empty snapshot means there was no login, so restoring it logs agy out
func (a Agy) Snapshot(env *adapter.Env) (adapter.Snapshot, error) {
	if !agyInstalled(env) {
		return nil, nil
	}
	// an unreadable keyring makes activate fail too, so it has nothing to roll back and must not block the other tools
	v, ok, err := agyRead(env)
	switch {
	case err != nil:
		return nil, nil //nolint:nilerr
	case !ok:
		return adapter.Snapshot{}, nil
	}
	return adapter.Snapshot{"keyring": []byte(v)}, nil
}

func (a Agy) RestoreSnapshot(env *adapter.Env, s adapter.Snapshot) error {
	if v, ok := s["keyring"]; ok {
		return env.Keyring().Set(agyService, agyUser, string(v))
	}
	return env.Keyring().Delete(agyService, agyUser)
}
