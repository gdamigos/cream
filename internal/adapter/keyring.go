package adapter

import (
	"errors"

	"github.com/zalando/go-keyring"
)

var ErrKeyNotFound = errors.New("keyring item not found")

// os keyring items that belong to the tools, not to cream's vault
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// a Runner that is also a Keyring (the test fake) replaces the os keyring, so tests never touch the real one
func (e *Env) Keyring() Keyring {
	if k, ok := e.Run.(Keyring); ok {
		return k
	}
	return osKeyring{}
}

type osKeyring struct{}

func (osKeyring) Get(service, user string) (string, error) {
	v, err := keyring.Get(service, user)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrKeyNotFound
	}
	return v, err
}

func (osKeyring) Set(service, user, secret string) error { return keyring.Set(service, user, secret) }

func (osKeyring) Delete(service, user string) error {
	if err := keyring.Delete(service, user); !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}
