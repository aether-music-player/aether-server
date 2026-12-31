package auth

import (
	"errors"
	"fmt"
	"sync"

	"github.com/go-bumbu/userauth"
	"golang.org/x/crypto/bcrypt"
)

// timingSafeUsers wraps the login flow's user lookup so an unknown or disabled
// login costs one bcrypt compare, like a known user whose password is checked.
// The login flow returns before any bcrypt for those two cases, so without it
// the response time would tell which accounts exist. The lookup result passes
// through unchanged; only the timing changes.
//
// Only the login flow's lookup is wrapped: the throttle guard runs before it
// and counts unknown logins too, so a throttled answer already costs the same
// for every account. This is a fix for go-bumbu/userauth's login flow, made
// here first; it belongs upstream.
type timingSafeUsers struct {
	userauth.UserGetter
	dummyHash []byte
	// compare is bcrypt.CompareHashAndPassword; tests count the calls.
	compare func(hash, pw []byte) error
}

// dummyPassword is what the dummy hash is built from and compared against.
// bcrypt's cost does not depend on the input, so a fixed value serves.
var dummyPassword = []byte("aether-login-timing-dummy")

// dummyHashes caches the dummy hash per cost, so it is built once per process
// (at startup, when Routes runs) rather than once per router.
var dummyHashes sync.Map // int cost -> []byte

// mustNewTimingSafeUsers wraps users with a dummy hash at cost: pass the cost
// real password hashes use, so the dummy compare costs the same as a real one.
// Like regexp.MustCompile it panics on a programmer error: bcrypt fails only
// on a cost above bcrypt.MaxCost, and callers pass a constant.
func mustNewTimingSafeUsers(users userauth.UserGetter, cost int) *timingSafeUsers {
	hash, ok := dummyHashes.Load(cost)
	if !ok {
		h, err := bcrypt.GenerateFromPassword(dummyPassword, cost)
		if err != nil {
			panic(fmt.Sprintf("auth: build the dummy login hash: %v", err))
		}
		hash, _ = dummyHashes.LoadOrStore(cost, h)
	}
	return &timingSafeUsers{UserGetter: users, dummyHash: hash.([]byte), compare: bcrypt.CompareHashAndPassword}
}

// GetUserByLogin looks the login up and, when it names no user or a disabled
// one, runs the dummy compare before returning the lookup's own result.
func (u *timingSafeUsers) GetUserByLogin(loginID string) (userauth.User, error) {
	usr, err := u.UserGetter.GetUserByLogin(loginID)
	if errors.Is(err, userauth.ErrUserNotFound) || (err == nil && !usr.Enabled) {
		_ = u.compare(u.dummyHash, dummyPassword)
	}
	return usr, err
}
