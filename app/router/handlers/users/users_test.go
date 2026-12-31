package users_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/app/router/handlers/users"
	"github.com/glebarez/sqlite"
	"github.com/go-bumbu/http/problemjson"
	"github.com/go-bumbu/userauth"
	"github.com/go-bumbu/userauth/service/user"
	userstoredb "github.com/go-bumbu/userauth/service/user/store/db"
	"github.com/gorilla/mux"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func newTestHandler(t *testing.T) (*user.Service, *mux.Router) {
	t.Helper()
	return newTestHandlerWith(t, user.Opts{}, &fakePurger{})
}

// newTestHandlerWith builds the handler over a fresh user service with opts
// (DefaultEnabled is forced on) and tokens as its PAT purger.
func newTestHandlerWith(t *testing.T, opts user.Opts, tokens users.TokenPurger) (*user.Service, *mux.Router) {
	t.Helper()
	svc := newUserService(t, opts)
	h := &users.Handler{Users: svc, Tokens: tokens, Problems: problems.New(false)}
	r := mux.NewRouter()
	h.Routes(r)
	return svc, r
}

func newUserService(t *testing.T, opts user.Opts) *user.Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := userstoredb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	opts.DefaultEnabled = true
	svc, err := user.NewService(store, opts)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// fakePurger records the users whose PATs were purged and fails with err
// when it is set.
type fakePurger struct {
	calls []string
	err   error
}

func (f *fakePurger) PurgeUser(userID string) error {
	f.calls = append(f.calls, userID)
	return f.err
}

// failingRevoker is a session registry that can never end a session.
type failingRevoker struct{}

func (failingRevoker) RevokeAll(string) (int, error) { return 0, errors.New("registry down") }

// mustCreate creates a user directly in the store and returns its stable UUID,
// which is what the update/delete routes are addressed by.
func mustCreate(t *testing.T, store *user.Service, login, pw string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	usr, err := store.CreateUser(user.Draft{LoginID: login, PasswordHash: string(hash)})
	if err != nil {
		t.Fatal(err)
	}
	return usr.ID
}

// mustAdmin creates an enabled user already in the admin group, for tests that
// need a specific admin population rather than a specific request.
func mustAdmin(t *testing.T, store *user.Service, login string) string {
	t.Helper()
	id := mustCreate(t, store, login, "pw")
	if err := store.SetGroups(id, []string{users.AdminGroup}); err != nil {
		t.Fatal(err)
	}
	return id
}

func mustRole(t *testing.T, store *user.Service, id string) string {
	t.Helper()
	role, err := users.RoleOf(store, id)
	if err != nil {
		t.Fatal(err)
	}
	return role
}

func mustGroups(t *testing.T, store *user.Service, id string) []string {
	t.Helper()
	groups, err := store.GetGroups(id)
	if err != nil {
		t.Fatal(err)
	}
	return groups
}

func doJSON(t *testing.T, r *mux.Router, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestListUsers(t *testing.T) {
	store, r := newTestHandler(t)

	w := doJSON(t, r, http.MethodGet, "/users", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body struct {
		Users []map[string]any `json:"users"`
		Total int              `json:"total"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if len(body.Users) != 0 || body.Total != 0 {
		t.Fatalf("expected empty list, got %+v", body)
	}

	id := mustCreate(t, store, "alice", "pw")
	w = doJSON(t, r, http.MethodGet, "/users", "")
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if len(body.Users) != 1 || body.Total != 1 {
		t.Fatalf("expected one user, got %+v", body)
	}
	if body.Users[0]["login"] != "alice" || body.Users[0]["enabled"] != true {
		t.Fatalf("unexpected user payload: %+v", body.Users[0])
	}
	if body.Users[0]["id"] != id {
		t.Fatalf("expected id %q, got %v", id, body.Users[0]["id"])
	}
	if body.Users[0]["role"] != "user" {
		t.Fatalf("groupless user must list as role user, got %v", body.Users[0]["role"])
	}

	// membership in the admin group surfaces as role admin
	if err := store.SetGroups(id, []string{users.AdminGroup}); err != nil {
		t.Fatal(err)
	}
	w = doJSON(t, r, http.MethodGet, "/users", "")
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Users[0]["role"] != "admin" {
		t.Fatalf("admin-group member must list as role admin, got %v", body.Users[0]["role"])
	}
}

func TestCreateUser(t *testing.T) {
	t.Run("creates an enabled user by default and returns its id", func(t *testing.T) {
		store, r := newTestHandler(t)
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"bob","password":"secret-pw"}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d, body=%s", w.Code, w.Body.String())
		}
		var dto map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &dto)
		usr, err := store.GetUserByLogin("bob")
		if err != nil {
			t.Fatal(err)
		}
		if dto["id"] != usr.ID {
			t.Errorf("response id %v does not match stored uuid %q", dto["id"], usr.ID)
		}
		if !usr.Enabled {
			t.Error("user should be enabled by default")
		}
		if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("secret-pw")); err != nil {
			t.Errorf("stored hash does not verify the password: %v", err)
		}
		if dto["role"] != "user" {
			t.Errorf("default role must be user, got %v", dto["role"])
		}
		if groups := mustGroups(t, store, usr.ID); len(groups) != 0 {
			t.Errorf("regular user must have no groups, got %v", groups)
		}
	})

	t.Run("respects enabled=false", func(t *testing.T) {
		store, r := newTestHandler(t)
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"bob","password":"secret-pw","enabled":false}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d", w.Code)
		}
		usr, err := store.GetUserByLogin("bob")
		if err != nil {
			t.Fatal(err)
		}
		if usr.Enabled {
			t.Error("user should be disabled")
		}
	})

	t.Run("rejects missing fields", func(t *testing.T) {
		_, r := newTestHandler(t)
		// A missing/empty required field or an undecodable body stays 400;
		// a password that is present but shorter than the minimum or over
		// bcrypt's 72-byte input cap is well-formed-but-invalid input, so it
		// answers 422 instead.
		for name, tc := range map[string]struct {
			body string
			want int
		}{
			"empty login":        {`{"login":"  ","password":"longenough1"}`, http.StatusBadRequest},
			"empty password":     {`{"login":"x","password":""}`, http.StatusBadRequest},
			"invalid json":       {`{`, http.StatusBadRequest},
			"too short password": {`{"login":"x","password":"1234567"}`, http.StatusUnprocessableEntity},
			"too long password":  {`{"login":"x","password":"` + strings.Repeat("a", 73) + `"}`, http.StatusUnprocessableEntity},
		} {
			w := doJSON(t, r, http.MethodPost, "/users", tc.body)
			if w.Code != tc.want {
				t.Errorf("%s: expected %d, got %d", name, tc.want, w.Code)
			}
		}
	})

	t.Run("duplicate login conflicts", func(t *testing.T) {
		_, r := newTestHandler(t)
		doJSON(t, r, http.MethodPost, "/users", `{"login":"bob","password":"longenough1"}`)
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"bob","password":"longenough1"}`)
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d, body=%s", w.Code, w.Body.String())
		}
	})
}

// ValidPassword counts the minimum in runes (what the user sees) and the
// maximum in bytes (bcrypt's input limit).
func TestValidPassword(t *testing.T) {
	for name, tc := range map[string]struct {
		pw      string
		wantErr error // nil means accepted; errAny means any non-nil error
	}{
		"empty":                        {"", errAny},
		"seven characters":             {"1234567", users.ErrPasswordTooShort},
		"eight characters":             {"12345678", nil},
		"seven multi-byte runes":       {"ñññññññ", users.ErrPasswordTooShort}, // 14 bytes, 7 runes
		"eight multi-byte runes":       {"ññññññññ", nil},
		"72 bytes":                     {strings.Repeat("a", 72), nil},
		"73 bytes":                     {strings.Repeat("a", 73), users.ErrPasswordTooLong},
		"37 two-byte runes (74 bytes)": {strings.Repeat("ñ", 37), users.ErrPasswordTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			err := users.ValidPassword(tc.pw)
			switch {
			case tc.wantErr == nil && err != nil:
				t.Fatalf("ValidPassword(%q) = %v, want nil", tc.pw, err)
			case tc.wantErr == errAny && err == nil:
				t.Fatalf("ValidPassword(%q) = nil, want an error", tc.pw)
			case tc.wantErr != nil && tc.wantErr != errAny && !errors.Is(err, tc.wantErr):
				t.Fatalf("ValidPassword(%q) = %v, want %v", tc.pw, err, tc.wantErr)
			}
		})
	}
}

var errAny = errors.New("any error")

// A token-shaped login is well-formed input that conflicts with a naming
// rule (the /rest token-auth namespace), so it is rejected as 422, not 400.
func TestCreateRejectsTokenShapedLogin(t *testing.T) {
	_, r := newTestHandler(t)
	for _, login := range []string{"abc123defg", "0123456789", "zzzzzzzzzz"} {
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"`+login+`","password":"longenough1"}`)
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("login %q: status %d, want 422", login, w.Code)
		}
	}
	// Nearby shapes stay allowed: wrong length, uppercase, symbols.
	for _, login := range []string{"abc123defgh", "abc123def", "Abc123defg", "abc-123defg"} {
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"`+login+`","password":"longenough1"}`)
		if w.Code == http.StatusUnprocessableEntity {
			t.Errorf("login %q: unexpectedly rejected", login)
		}
	}
}

func TestCreateUserRole(t *testing.T) {
	t.Run("creates an admin via role", func(t *testing.T) {
		store, r := newTestHandler(t)
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"root","password":"secret-pw","role":"admin"}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d, body=%s", w.Code, w.Body.String())
		}
		var dto map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &dto)
		if dto["role"] != "admin" {
			t.Errorf("response role = %v, want admin", dto["role"])
		}
		usr, err := store.GetUserByLogin("root")
		if err != nil {
			t.Fatal(err)
		}
		groups := mustGroups(t, store, usr.ID)
		if len(groups) != 1 || groups[0] != users.AdminGroup {
			t.Errorf("admin must be a member of %q only, got %v", users.AdminGroup, groups)
		}
	})

	t.Run("rejects an unknown role", func(t *testing.T) {
		_, r := newTestHandler(t)
		w := doJSON(t, r, http.MethodPost, "/users", `{"login":"x","password":"longenough1","role":"superuser"}`)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d, body=%s", w.Code, w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
			t.Fatalf("Content-Type = %q, want application/problem+json", ct)
		}
		var problem problemjson.ValidationDetails
		if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if len(problem.Errors) == 0 || problem.Errors[0].Pointer != "/role" {
			t.Fatalf("expected a /role field error, got %+v", problem.Errors)
		}
	})
}

func TestUpdateUser(t *testing.T) {
	t.Run("changes password", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "old")
		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"password":"new-password"}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("new-password")); err != nil {
			t.Errorf("new password does not verify: %v", err)
		}
	})

	// A password under MinPasswordLen is refused with 422 and the stored one
	// stays; an empty password means "no change", not a too-short one.
	t.Run("a too-short password is refused, an empty one changes nothing", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "old")
		before, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"password":"1234567"}`)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("7-character password: expected 422, got %d, body=%s", w.Code, w.Body.String())
		}
		w = doJSON(t, r, http.MethodPut, "/users/"+id, `{"password":""}`)
		if w.Code != http.StatusOK {
			t.Fatalf("empty password: expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if usr.HashPw != before.HashPw {
			t.Error("password hash must be unchanged")
		}
	})

	// Rename is refused, not silently ignored: per-user data (queue, stars,
	// playlists, history) is keyed on the LOGIN string, so a rename would
	// orphan it. See TestRenameIsRefused for the full contract.
	t.Run("a login change is refused", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")
		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"login":"alice2"}`)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if usr.LoginID != "alice" {
			t.Errorf("login = %q, want it unchanged as alice", usr.LoginID)
		}
	})

	t.Run("toggles enabled without touching the password", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")
		before, _ := store.GetUser(id)
		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"enabled":false}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if usr.Enabled {
			t.Error("user should be disabled")
		}
		if usr.HashPw != before.HashPw {
			t.Error("password hash must be unchanged")
		}
	})

	t.Run("missing user is 404", func(t *testing.T) {
		_, r := newTestHandler(t)
		w := doJSON(t, r, http.MethodPut, "/users/no-such-id", `{"enabled":true}`)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", w.Code)
		}
	})
}

// TestUpdatePasswordPurgesTokens pins D5/D7 on the admin reset: a password in
// the body removes every PAT of the user, even when ending the sessions
// failed, and a cleanup failure answers 500 after the password was written,
// without applying the rest of the body.
func TestUpdatePasswordPurgesTokens(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		opts       user.Opts
		purgeErr   error
		wantStatus int
		wantPurged bool
		wantHashed bool // the stored password is now new-password
	}{
		{
			name:       "a password change purges the tokens",
			body:       `{"password":"new-password"}`,
			wantStatus: http.StatusOK,
			wantPurged: true,
			wantHashed: true,
		},
		{
			name:       "a failed purge answers 500 after the change",
			body:       `{"password":"new-password","enabled":false,"role":"admin"}`,
			purgeErr:   errors.New("db down"),
			wantStatus: http.StatusInternalServerError,
			wantPurged: true,
			wantHashed: true,
		},
		{
			name:       "a failed session revocation still purges, then answers 500",
			body:       `{"password":"new-password","enabled":false,"role":"admin"}`,
			opts:       user.Opts{OnCredentialChange: []user.SessionRevoker{failingRevoker{}}},
			wantStatus: http.StatusInternalServerError,
			wantPurged: true,
			wantHashed: true,
		},
		{
			name:       "an update without a password purges nothing",
			body:       `{"enabled":false}`,
			wantStatus: http.StatusOK,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			purger := &fakePurger{err: tc.purgeErr}
			store, r := newTestHandlerWith(t, tc.opts, purger)
			id := mustCreate(t, store, "alice", "old-password")

			w := doJSON(t, r, http.MethodPut, "/users/"+id, tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantPurged && (len(purger.calls) != 1 || purger.calls[0] != id) {
				t.Errorf("purged %v, want exactly [%s]", purger.calls, id)
			}
			if !tc.wantPurged && len(purger.calls) != 0 {
				t.Errorf("purged %v, want nothing", purger.calls)
			}
			usr, err := store.GetUser(id)
			if err != nil {
				t.Fatal(err)
			}
			hashed := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("new-password")) == nil
			if hashed != tc.wantHashed {
				t.Errorf("new password stored = %v, want %v", hashed, tc.wantHashed)
			}
			if tc.wantStatus == http.StatusInternalServerError {
				if !strings.Contains(w.Body.String(), "password changed") {
					t.Errorf("body = %s, want it to say the password changed", w.Body.String())
				}
				// The rest of the body is not applied after the failure.
				if !usr.Enabled {
					t.Error("enabled was applied after the cleanup failure")
				}
				if role := mustRole(t, store, id); role != users.RoleUser {
					t.Errorf("role = %q, want it untouched after the cleanup failure", role)
				}
			}
		})
	}
}

// TestSetPassword covers the outcomes of the shared password write: done,
// written with a failed cleanup (sessions, tokens, or both), and not written.
func TestSetPassword(t *testing.T) {
	purgeErr := errors.New("db down")
	tests := []struct {
		name        string
		opts        user.Opts
		purgeErr    error
		unknownUser bool
		wantErrs    []error // errors.Is targets; none means a nil error
		wantWritten bool
		wantPurged  bool
	}{
		{name: "done", wantWritten: true, wantPurged: true},
		{
			name:        "sessions not ended",
			opts:        user.Opts{OnCredentialChange: []user.SessionRevoker{failingRevoker{}}},
			wantErrs:    []error{user.ErrSessionRevocationFailed},
			wantWritten: true,
			wantPurged:  true,
		},
		{
			name:        "tokens not removed",
			purgeErr:    purgeErr,
			wantErrs:    []error{users.ErrTokenPurgeFailed, purgeErr},
			wantWritten: true,
			wantPurged:  true,
		},
		{
			name:        "neither",
			opts:        user.Opts{OnCredentialChange: []user.SessionRevoker{failingRevoker{}}},
			purgeErr:    purgeErr,
			wantErrs:    []error{user.ErrSessionRevocationFailed, users.ErrTokenPurgeFailed, purgeErr},
			wantWritten: true,
			wantPurged:  true,
		},
		{name: "nothing written", unknownUser: true, wantErrs: []error{userauth.ErrUserNotFound}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newUserService(t, tc.opts)
			id := mustCreate(t, store, "alice", "old-password")
			target := id
			if tc.unknownUser {
				target = "no-such-id"
			}
			hash, err := bcrypt.GenerateFromPassword([]byte("new-password"), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			purger := &fakePurger{err: tc.purgeErr}

			err = users.SetPassword(store, purger, target, string(hash))
			if len(tc.wantErrs) == 0 && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			for _, want := range tc.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("err = %v, want it to wrap %v", err, want)
				}
			}
			if err != nil && users.PasswordWritten(err) != tc.wantWritten {
				t.Errorf("PasswordWritten = %v, want %v", !tc.wantWritten, tc.wantWritten)
			}
			if got := len(purger.calls) == 1 && purger.calls[0] == target; got != tc.wantPurged {
				t.Errorf("purged %v, want purged = %v", purger.calls, tc.wantPurged)
			}
			usr, err := store.GetUser(id)
			if err != nil {
				t.Fatal(err)
			}
			if got := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("new-password")) == nil; got != tc.wantWritten {
				t.Errorf("new password stored = %v, want %v", got, tc.wantWritten)
			}
		})
	}
}

func TestUpdateUserRole(t *testing.T) {
	t.Run("promotes and demotes via role", func(t *testing.T) {
		store, r := newTestHandler(t)
		// A standing admin keeps the demotion below out of the last-admin guard
		// (TestLastAdminGuard covers that path); this case is about the group
		// bookkeeping of promote/demote.
		mustAdmin(t, store, "root")
		id := mustCreate(t, store, "alice", "pw")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"admin"}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		var dto map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &dto)
		if dto["role"] != "admin" {
			t.Errorf("response role = %v, want admin", dto["role"])
		}
		groups := mustGroups(t, store, id)
		if len(groups) != 1 || groups[0] != users.AdminGroup {
			t.Fatalf("promotion must add the admin group, got %v", groups)
		}

		w = doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"user"}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		if groups := mustGroups(t, store, id); len(groups) != 0 {
			t.Fatalf("demotion must remove the admin group, got %v", groups)
		}
	})

	t.Run("role change keeps unrelated group memberships", func(t *testing.T) {
		store, r := newTestHandler(t)
		mustAdmin(t, store, "root")
		id := mustCreate(t, store, "alice", "pw")
		if err := store.SetGroups(id, []string{"beta-testers"}); err != nil {
			t.Fatal(err)
		}

		doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"admin"}`)
		groups := mustGroups(t, store, id)
		if len(groups) != 2 || groups[0] != users.AdminGroup || groups[1] != "beta-testers" {
			t.Fatalf("promotion must keep other groups, got %v", groups)
		}

		doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"user"}`)
		groups = mustGroups(t, store, id)
		if len(groups) != 1 || groups[0] != "beta-testers" {
			t.Fatalf("demotion must only remove the admin group, got %v", groups)
		}
	})

	t.Run("rejects an unknown role", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")
		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"superuser"}`)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d, body=%s", w.Code, w.Body.String())
		}
	})
}

func TestDeleteUser(t *testing.T) {
	store, r := newTestHandler(t)
	// A second admin exists so deleting alice is not a last-admin removal.
	mustAdmin(t, store, "root")
	id := mustCreate(t, store, "alice", "pw")

	w := doJSON(t, r, http.MethodDelete, "/users/"+id, "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", w.Code)
	}
	if _, err := store.GetUser(id); err == nil {
		t.Error("user should be gone")
	}

	w = doJSON(t, r, http.MethodDelete, "/users/"+id, "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on second delete, got %d", w.Code)
	}
}

// TestRenameIsRefused pins the reason rename is closed off: owner-keyed data
// (play queue, stars, playlists, history) is keyed on the login STRING, not the
// user UUID, so renaming would leave that data behind under the old key and
// silently hide it from its owner. Until the owner columns key on the UUID, a
// login change is rejected rather than half-applied.
func TestRenameIsRefused(t *testing.T) {
	t.Run("a changed login is 400 and mutates nothing", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"login":"alice2","enabled":false}`)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if usr.LoginID != "alice" {
			t.Errorf("login = %q, want alice", usr.LoginID)
		}
		// The rename is rejected before any other field is applied, so the
		// request is all-or-nothing rather than partially committed.
		if !usr.Enabled {
			t.Error("enabled must not be applied when the request is rejected")
		}
	})

	// Sending the login unchanged is how the edit dialog submits a form that
	// simply displays it, so it must not trip the guard.
	t.Run("resubmitting the same login is accepted", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"login":"alice","enabled":false}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if usr.Enabled {
			t.Error("enabled=false should have been applied")
		}
	})

	t.Run("whitespace-only differences do not count as a rename", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustCreate(t, store, "alice", "pw")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"login":"  alice  "}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
	})
}

// TestLastAdminGuard covers the lockout hole: the users CRUD is the only path
// that can grant the admin role, and bootstrapAdmin only seeds while the store
// is EMPTY, so removing the final admin is unrecoverable without hand-editing
// the database. Demote, disable and delete are each refused for the last one.
func TestLastAdminGuard(t *testing.T) {
	t.Run("the last admin cannot demote itself", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"user"}`)
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d, body=%s", w.Code, w.Body.String())
		}
		if role := mustRole(t, store, id); role != users.RoleAdmin {
			t.Errorf("role = %q, want it still admin", role)
		}
	})

	t.Run("the last admin cannot be disabled", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"enabled":false}`)
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d, body=%s", w.Code, w.Body.String())
		}
		usr, err := store.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		if !usr.Enabled {
			t.Error("the last admin must stay enabled")
		}
	})

	t.Run("the last admin cannot be deleted", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")

		w := doJSON(t, r, http.MethodDelete, "/users/"+id, "")
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d, body=%s", w.Code, w.Body.String())
		}
		if _, err := store.GetUser(id); err != nil {
			t.Errorf("the last admin must survive: %v", err)
		}
	})

	// A disabled admin cannot log in, so it cannot administer either: it must
	// not count towards the quorum that keeps the guard satisfied.
	t.Run("a disabled admin does not count as a remaining admin", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")
		other := mustAdmin(t, store, "ghost")
		if err := store.SetEnabled(other, false); err != nil {
			t.Fatal(err)
		}

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"user"}`)
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409 with only a disabled peer admin, got %d, body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("demote, disable and delete succeed with a second enabled admin", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")
		mustAdmin(t, store, "root2")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"role":"user"}`)
		if w.Code != http.StatusOK {
			t.Fatalf("demote: expected 200, got %d, body=%s", w.Code, w.Body.String())
		}

		id2 := mustAdmin(t, store, "root3")
		w = doJSON(t, r, http.MethodPut, "/users/"+id2, `{"enabled":false}`)
		if w.Code != http.StatusOK {
			t.Fatalf("disable: expected 200, got %d, body=%s", w.Code, w.Body.String())
		}

		id3 := mustAdmin(t, store, "root4")
		w = doJSON(t, r, http.MethodDelete, "/users/"+id3, "")
		if w.Code != http.StatusNoContent {
			t.Fatalf("delete: expected 204, got %d, body=%s", w.Code, w.Body.String())
		}
	})

	// Only the admin population is protected; a regular user is freely removed
	// even when it is the only account besides the admin.
	t.Run("a regular user is unaffected by the guard", func(t *testing.T) {
		store, r := newTestHandler(t)
		mustAdmin(t, store, "root")
		id := mustCreate(t, store, "alice", "pw")

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"enabled":false}`)
		if w.Code != http.StatusOK {
			t.Fatalf("disable regular user: expected 200, got %d, body=%s", w.Code, w.Body.String())
		}
		w = doJSON(t, r, http.MethodDelete, "/users/"+id, "")
		if w.Code != http.StatusNoContent {
			t.Fatalf("delete regular user: expected 204, got %d, body=%s", w.Code, w.Body.String())
		}
	})

	// Re-disabling an already-disabled admin is a no-op, not a lockout: the
	// guard must key on whether the change removes the last ENABLED admin.
	t.Run("a no-op enabled write on a disabled admin is allowed", func(t *testing.T) {
		store, r := newTestHandler(t)
		id := mustAdmin(t, store, "root")
		if err := store.SetEnabled(id, false); err != nil {
			t.Fatal(err)
		}

		w := doJSON(t, r, http.MethodPut, "/users/"+id, `{"enabled":false}`)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for a no-op write, got %d, body=%s", w.Code, w.Body.String())
		}
	})
}
