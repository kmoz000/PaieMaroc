package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// SessionClaim is the data of session.claim: a group account signed in on
// the author's poste at At (UTC Unix ms). Account is the group-wide identity
// of the account ("<owner kid>/<username>", store.GroupAccountKey); Username
// is informative. Session is a random id of that sign-in.
type SessionClaim struct {
	Account  string `json:"account"`
	Username string `json:"username"`
	At       int64  `json:"at"`
	Session  string `json:"session"`
}

// NormalizeUsername is the lower-cased, trimmed form of a username.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// applySessionClaim hands a sign-in made on another poste to the app. The
// author's own claim coming back is ignored.
func (applier StoreApplier) applySessionClaim(ctx context.Context, author Member, change Change) error {
	var claim SessionClaim
	if err := json.Unmarshal(change.Data, &claim); err != nil {
		return err
	}
	claim.Username = NormalizeUsername(claim.Username)
	claim.Account = strings.TrimSpace(claim.Account)
	if claim.At <= 0 {
		return errors.New("ouverture de session sans heure")
	}
	if claim.Account == "" {
		return nil // no group account (local accounts never end a session elsewhere)
	}
	if applier.Self != nil && author.Kid != "" && author.Kid == applier.Self() {
		return nil
	}
	if applier.SessionClaimed == nil {
		return nil
	}
	return applier.SessionClaimed(ctx, claim, author)
}
