package main

import (
	"context"
	"crypto/rand"
	"log"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// One session per group account across the sync group. A sign-in of a group
// account (created by the group owner through the account directory, see
// store.GroupAccountOfUser) queues a session.claim {account, at} in the relay
// outbox (never waits for the relay: offline, it is sent on reconnection);
// every other poste applying it revokes that account's « Rester connecté »
// tokens issued before it and, when its own open session is that account's
// and older, ends it: the window shows the login screen with « Session
// ouverte sur un autre poste ». Purely local accounts (each poste's own
// "admin"…) never claim and are never ended; two different group accounts
// never affect each other. Newest sign-in wins; equal times: main site
// first, then kid. A sign-in is stamped past the newest claim of that account
// already seen here, so a poste whose clock is behind still wins with its
// later sign-in.

// SessionEndedOtherPoste is AuthState.SessionEnded after such a logout.
const SessionEndedOtherPoste = "other_poste"

// sessionEndedEvent tells the window its session ended (Wails event).
const sessionEndedEvent = "auth:session-ended"

// sessionClaimInterval is the minimum time between two claims of one account
// from this poste (repeated sign-ins do not flood the relay).
const sessionClaimInterval = 10 * time.Second

// groupSessionState is guarded by mu; the window session id is set and
// cleared under mu too (openGroupSession, relaySessionClaimed), so a claim
// never ends a session opened after it was judged.
type groupSessionState struct {
	mu        sync.Mutex
	userID    int64  // user of the open window session (0: none)
	account   string // its group account ("" local account)
	at        int64  // when that session was opened (UTC Unix ms)
	ended     string // why the last session ended without logout
	lastClaim map[string]time.Time
}

func sessionClockKey(account string) string { return "session:" + account }

// relaySelf is this poste in the group (zero without a group).
func (app *App) relaySelf(ctx context.Context) (*relaysync.Engine, relaysync.Status) {
	engine := app.relayEngine()
	if engine == nil {
		return nil, relaysync.Status{}
	}
	return engine, engine.Status(ctx)
}

// openGroupSession opens the window session of userID and, for a sign-in
// (publish) of a group account, queues its claim for the other postes.
func (app *App) openGroupSession(userID int64, username string, opened time.Time, publish bool) {
	ctx := app.ctx
	engine, status := app.relaySelf(ctx)
	account := ""
	if engine != nil {
		var err error
		if account, err = app.store.GroupAccountOfUser(ctx, userID, status.Kid); err != nil {
			log.Printf("session: compte de groupe: %v", err)
			account = ""
		}
	}
	at := opened.UTC().UnixMilli()
	publish = publish && account != "" && app.canPublishSessionClaim(status)
	if publish {
		// Past every claim of this account seen here (clock skew between postes).
		if clocks, err := app.store.EntityClocks(ctx, []string{sessionClockKey(account)}); err == nil {
			if seen, ok := clocks[sessionClockKey(account)]; ok && seen.At >= at {
				at = seen.At + 1
			}
		}
	}
	state := &app.groupSession
	state.mu.Lock()
	app.setSession(userID)
	state.userID, state.account, state.at, state.ended = userID, account, at, ""
	last, claimed := state.lastClaim[account]
	state.mu.Unlock()
	if !publish || (claimed && time.Since(last) < sessionClaimInterval) {
		return
	}
	self := store.EntityClock{At: at, Rank: relaysync.WriterRank(status.Kind, status.Role), Kid: status.Kid}
	if err := app.store.AdvanceEntityClocks(ctx, []string{sessionClockKey(account)}, self); err != nil {
		log.Printf("session: horloge: %v", err)
	}
	if app.relayPublishSessionClaim(engine, status, account, username, at) {
		state.mu.Lock()
		if state.lastClaim == nil {
			state.lastClaim = map[string]time.Time{}
		}
		state.lastClaim[account] = time.Now()
		state.mu.Unlock()
	}
}

// closeGroupSession forgets the window session (logout, or reason set when
// another poste ended it).
func (app *App) closeGroupSession(reason string) {
	state := &app.groupSession
	state.mu.Lock()
	state.userID, state.account, state.at, state.ended = 0, "", 0, reason
	state.mu.Unlock()
}

func (app *App) groupSessionEnded() string {
	state := &app.groupSession
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.ended
}

// canPublishSessionClaim: a member whose role can write payroll.
func (app *App) canPublishSessionClaim(status relaysync.Status) bool {
	return status.State != "pending" && status.State != "revoked" &&
		status.Membership != "pending" && status.Membership != "revoked" && relaysync.RoleAllows(status.Role, relaysync.ScopePayroll)
}

// relayPublishSessionClaim queues the claim of a sign-in.
func (app *App) relayPublishSessionClaim(engine *relaysync.Engine, status relaysync.Status, account, username string, at int64) bool {
	change, err := relaysync.NewChange(relaysync.KindSessionClaim, firstSite(status.Sites),
		relaysync.SessionClaim{Account: account, Username: relaysync.NormalizeUsername(username), At: at, Session: relaysync.B64(randomSessionID())})
	if err == nil {
		err = engine.Enqueue(app.ctx, change)
	}
	if err != nil {
		log.Printf("relais: ouverture de session non publiée: %v", err)
		return false
	}
	return true
}

// relaySessionClaimed applies a sign-in made on another poste (applier
// callback, inside the apply loop: it only touches the store and the window).
// Writes: relay_entity_clock "session:<account>" (newest claim seen), DELETE
// of that group account's remembered_sessions issued at or before the claim.
func (app *App) relaySessionClaimed(ctx context.Context, claim relaysync.SessionClaim, author relaysync.Member) error {
	_, status := app.relaySelf(ctx)
	incoming := store.EntityClock{At: claim.At, Rank: relaysync.WriterRank(author.Kind, author.Role), Kid: author.Kid}
	if err := app.store.AdvanceEntityClocks(ctx, []string{sessionClockKey(claim.Account)}, incoming); err != nil {
		return err
	}
	users, err := app.store.UsersOfGroupAccount(ctx, claim.Account, status.Kid)
	if err != nil {
		return err
	}
	claimedAt := time.UnixMilli(claim.At).UTC()
	if revoked, err := app.store.RevokeRememberedSessionsOfUsersBefore(ctx, users, claimedAt); err != nil {
		return err
	} else if revoked > 0 {
		log.Printf("session: %d session(s) mémorisée(s) révoquée(s), ouverture sur le poste %s", revoked, author.Label)
	}
	if app.principal != nil {
		return nil
	}
	local := store.EntityClock{Rank: relaysync.WriterRank(status.Kind, status.Role), Kid: status.Kid}
	state := &app.groupSession
	state.mu.Lock()
	local.At = state.at
	mine := state.account != "" && state.account == claim.Account && state.userID != 0 && app.currentSessionID() == state.userID
	if !mine || !incoming.Beats(local) {
		state.mu.Unlock()
		return nil // another account, a local account, or this session is the newer one
	}
	state.userID, state.account, state.at, state.ended = 0, "", 0, SessionEndedOtherPoste
	// This poste's own token was revoked above (issued before the claim): the
	// next start finds it refused and forgets it.
	app.setSession(0)
	state.mu.Unlock()
	log.Printf("session: fermée, %s s'est connecté sur le poste %s", claim.Username, author.Label)
	emitRelayUI(sessionEndedEvent, map[string]string{"reason": SessionEndedOtherPoste})
	return nil
}

func randomSessionID() []byte {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	return id
}
