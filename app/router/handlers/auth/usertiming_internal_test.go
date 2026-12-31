package auth

import (
	"errors"
	"testing"

	"github.com/go-bumbu/userauth"
	"golang.org/x/crypto/bcrypt"
)

// fakeUsers answers GetUserByLogin from a fixed map; a missing login is
// ErrUserNotFound, and err (when set) is returned for every lookup.
type fakeUsers struct {
	byLogin map[string]userauth.User
	err     error
}

func (f fakeUsers) GetUser(id string) (userauth.User, error) {
	for _, u := range f.byLogin {
		if u.ID == id {
			return u, nil
		}
	}
	return userauth.User{}, userauth.ErrUserNotFound
}

func (f fakeUsers) GetUserByLogin(login string) (userauth.User, error) {
	if f.err != nil {
		return userauth.User{}, f.err
	}
	u, ok := f.byLogin[login]
	if !ok {
		return userauth.User{}, userauth.ErrUserNotFound
	}
	return u, nil
}

// An unknown or disabled login pays one dummy bcrypt compare, like a known
// user whose password is checked; the lookup result passes through unchanged.
func TestTimingSafeUsersGetUserByLogin(t *testing.T) {
	errStore := errors.New("store down")
	inner := fakeUsers{byLogin: map[string]userauth.User{
		"alice": {ID: "1", LoginID: "alice", Enabled: true},
		"carol": {ID: "2", LoginID: "carol", Enabled: false},
	}}
	for name, tc := range map[string]struct {
		users        userauth.UserGetter
		login        string
		wantCompares int
		wantErr      error
		wantID       string
	}{
		"unknown user":  {users: inner, login: "nobody", wantCompares: 1, wantErr: userauth.ErrUserNotFound},
		"disabled user": {users: inner, login: "carol", wantCompares: 1, wantID: "2"},
		"enabled user":  {users: inner, login: "alice", wantCompares: 0, wantID: "1"},
		"store failure": {users: fakeUsers{err: errStore}, login: "alice", wantCompares: 0, wantErr: errStore},
	} {
		t.Run(name, func(t *testing.T) {
			compares := 0
			u := mustNewTimingSafeUsers(tc.users, bcrypt.MinCost)
			u.compare = func(hash, pw []byte) error {
				compares++
				return bcrypt.CompareHashAndPassword(hash, pw)
			}
			got, err := u.GetUserByLogin(tc.login)
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got.ID != tc.wantID {
				t.Errorf("user id = %q, want %q", got.ID, tc.wantID)
			}
			if compares != tc.wantCompares {
				t.Errorf("bcrypt compares = %d, want %d", compares, tc.wantCompares)
			}
		})
	}
}

// The dummy hash is built once, at the cost real hashes use, so the dummy
// compare costs what a real one does.
func TestTimingSafeUsersDummyCost(t *testing.T) {
	u := mustNewTimingSafeUsers(fakeUsers{}, bcrypt.MinCost+1)
	cost, err := bcrypt.Cost(u.dummyHash)
	if err != nil {
		t.Fatal(err)
	}
	if cost != bcrypt.MinCost+1 {
		t.Errorf("dummy hash cost = %d, want %d", cost, bcrypt.MinCost+1)
	}
}
