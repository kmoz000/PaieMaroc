package relaysync

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Protocol v2 (PROTOCOL.md "Protocol v2"): installation kinds, one content
// key per (epoch, domain), regrant. Every function here runs under
// engine.mu, which makes key generation single-flight per instance.

// siteDomainRE is the relay's site id syntax (a key domain other than "*").
var siteDomainRE = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,31}$`)

func validDomain(domain string) bool {
	return domain == DomainCommon || domain == DomainAll || siteDomainRE.MatchString(domain)
}

// keyMaster reports whether this instance generates and wraps domain keys:
// the owner or an admin of all sites (V2.3).
func (engine *Engine) keyMaster() bool {
	cfg := engine.cfg
	return cfg.Status == StatusActive && (cfg.Role == RoleOwner || (cfg.Role == RoleAdmin && cfg.Sites == "*"))
}

// verifyRoster verifies the room's claims with the rules of its protocol.
func (engine *Engine) verifyRoster(state RoomState, policy AdmissionPolicy) (Roster, error) {
	if engine.cfg.v2() {
		return VerifyRosterV2(state.Room, state.Salt, state.OwnerKid, state.Members, policy)
	}
	return VerifyRosterWithAdmission(state.Room, state.Salt, state.OwnerKid, state.Members, policy)
}

// fetchKeysV2 reads GET /keys and stores the keys this instance does not
// hold yet. A wrap that does not verify is ignored (recorded): the domain it
// was for stays unavailable rather than stopping every domain.
func (engine *Engine) fetchKeysV2(ctx context.Context, roster Roster) (bool, error) {
	wraps, err := engine.client.Keys(ctx)
	if err != nil {
		return false, err
	}
	room, me := engine.cfg.Room, engine.identity.Kid()
	changed := false
	for _, wrap := range wraps {
		if !validDomain(wrap.Domain) || engine.cfg.domainKey(wrap.Epoch, wrap.Domain) != nil {
			continue
		}
		raw, err := UnB64(wrap.Wrap)
		if err == nil {
			err = VerifyWrapV2(roster, wrap.By, room, wrap.Epoch, wrap.Domain, me, raw, wrap.Sig)
		}
		var key []byte
		if err == nil {
			key, err = engine.identity.UnwrapKeyV2(raw, room, wrap.Epoch, wrap.Domain)
		}
		if err != nil {
			engine.recordError(fmt.Errorf("clé %d/%s ignorée : %w", wrap.Epoch, wrap.Domain, err))
			continue
		}
		if engine.cfg.setDomainKey(wrap.Epoch, wrap.Domain, key) {
			changed = true
		}
	}
	engine.wantKeys = false
	return changed, nil
}

// coveringMembers lists the active, verified, non-revoked members whose
// claim covers domain, with their keys.
func (engine *Engine) coveringMembers(domain string) []Member {
	var out []Member
	for _, listed := range engine.members {
		if listed.Status != StatusActive {
			continue
		}
		if _, revoked := engine.cfg.Revoked[listed.Kid]; revoked {
			continue
		}
		member, ok := engine.roster.Members[listed.Kid]
		if !ok || !ClaimCoversDomain(member.Sites, domain) {
			continue
		}
		out = append(out, member)
	}
	return out
}

// ensureDomainKey returns the current epoch's key of domain. When it is not
// held, the relay is read first (another administrator may have created it,
// or a previous attempt was accepted without this instance learning it);
// only after a successful read that shows no key does a key master create
// it, wrap it to every member covering the domain (itself included) and store
// it once the relay accepted the wraps. Any error leaves nothing created.
func (engine *Engine) ensureDomainKey(ctx context.Context, domain string) ([]byte, error) {
	epoch := engine.epoch
	if key := engine.cfg.domainKey(epoch, domain); key != nil {
		return key, nil
	}
	if !validDomain(domain) {
		return nil, fmt.Errorf("domaine de clé invalide : %q", domain)
	}
	changed, err := engine.fetchKeysV2(ctx, engine.roster)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
			return nil, err
		}
	}
	if key := engine.cfg.domainKey(epoch, domain); key != nil {
		return key, nil
	}
	// Two key masters creating the same key at once: the relay keeps the
	// first wraps of an (epoch, domain, member) and refuses the second batch
	// whole (409 wrap_exists, V2.10), so the loser stores nothing and reads
	// the winner's key on its next attempt.
	if domain == DomainCommon || !engine.keyMaster() || !ClaimCoversDomain(engine.cfg.Sites, domain) {
		return nil, fmt.Errorf("clé du domaine %s (époque %d) indisponible : en attente du site principal", domain, epoch)
	}
	key := NewContentKey()
	var wraps []KeyWrap
	for _, member := range engine.coveringMembers(domain) {
		keys, ok := engine.roster.KeysOf(member.Kid)
		if !ok {
			continue
		}
		wrap, sig, err := WrapForV2(engine.identity, keys, engine.cfg.Room, epoch, domain, key)
		if err != nil {
			return nil, err
		}
		wraps = append(wraps, KeyWrap{Epoch: epoch, Domain: domain, Kid: member.Kid, Wrap: wrap, Sig: sig})
	}
	if !slices.ContainsFunc(wraps, func(w KeyWrap) bool { return w.Kid == engine.identity.Kid() }) {
		return nil, errors.New("cette instance n'est pas listée comme membre actif : clé non créée")
	}
	if err := engine.addWraps(ctx, wraps); err != nil {
		return nil, err
	}
	engine.cfg.setDomainKey(epoch, domain, key)
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return nil, err
	}
	engine.logf("relaysync: clé du site %s créée (époque %d, %d destinataire(s))", domain, epoch, len(wraps))
	return key, nil
}

// maxWrapsPerRequest keeps a wraps request under the relay's 512 KiB JSON
// body (about 290 wraps, PROTOCOL.md V2.8).
const maxWrapsPerRequest = 250

// addWraps sends wraps in requests the relay accepts.
func (engine *Engine) addWraps(ctx context.Context, wraps []KeyWrap) error {
	for start := 0; start < len(wraps); start += maxWrapsPerRequest {
		if err := engine.client.AddWraps(ctx, wraps[start:min(start+maxWrapsPerRequest, len(wraps))]); err != nil {
			return err
		}
	}
	return nil
}

// memberDomains lists the domains a claim covers at epoch: "*" plus its
// sites, or every site domain held for an all-sites claim.
func (engine *Engine) memberDomains(sites string, epoch int64) []string {
	domains := []string{DomainCommon}
	if sites == "*" {
		return append(domains, engine.cfg.heldDomains(epoch)...)
	}
	return append(domains, strings.Split(sites, ",")...)
}

// admitOneV2 admits a pending member of a v2 room: claim2 of the token's
// kind, and wraps of every epoch × every domain the member covers (the
// current keys of its sites are created first when missing).
func (engine *Engine) admitOneV2(ctx context.Context, member Member, token TokenInfo) error {
	room := engine.cfg.Room
	if token.ID == "" || member.Kind != token.Kind ||
		!CanGrantKind(engine.cfg.Role, engine.cfg.Sites, engine.cfg.Role == RoleOwner, member.Role, member.Sites, member.Kind) {
		return nil // another administrator (or the owner, for a branch) may admit it
	}
	sealKey := engine.cfg.key(token.SealedEpoch)
	if sealKey == nil {
		return nil
	}
	grant, err := OpenGrant(sealKey, room, token.ID, token.Sealed)
	if err != nil {
		return err
	}
	keys, err := member.Keys()
	reject := err != nil || grant.Role != member.Role || grant.Sites != member.Sites || grant.Role != token.Role ||
		grant.Kind != member.Kind || !CheckJoinMAC(grant.MACSecret, room, member.TokenID, member.Kid, KeysHash(keys), member.JoinMAC)
	if reject {
		if err := engine.revokeMember(ctx, member.Kid); err != nil {
			return err
		}
		return fmt.Errorf("demande d'adhésion %s refusée : preuve d'invitation invalide", member.Kid)
	}
	return engine.admitWithClaim(ctx, member, keys)
}

// admitWithClaim signs the member's claim2 and sends the wraps of every
// epoch and domain it covers (POST /admit).
func (engine *Engine) admitWithClaim(ctx context.Context, member Member, keys PublicKeys) error {
	room := engine.cfg.Room
	if member.Sites != "*" {
		for _, site := range strings.Split(member.Sites, ",") {
			if _, err := engine.ensureDomainKey(ctx, site); err != nil {
				return err
			}
		}
	}
	iat := max(engine.now().UnixMilli(), engine.latestPolicyTS()+1, engine.cfg.RevokedTS[member.Kid]+1)
	request := AdmitRequest{
		Role: member.Role, Sites: member.Sites, Kind: member.Kind, IAT: iat,
		ClaimSig: B64(SignClaimV2(engine.identity, room, member.Kid, member.Role, member.Sites, keys, iat, member.Kind)),
	}
	var siteWraps []KeyWrap
	for epoch := int64(1); epoch <= engine.epoch; epoch++ {
		for _, domain := range engine.memberDomains(member.Sites, epoch) {
			key := engine.cfg.domainKey(epoch, domain)
			if key == nil {
				if domain == DomainCommon {
					return fmt.Errorf("clé de l'époque %d indisponible", epoch)
				}
				continue // no event of that site was written in that epoch
			}
			wrap, sig, err := WrapForV2(engine.identity, keys, room, epoch, domain, key)
			if err != nil {
				return err
			}
			if domain == DomainCommon {
				request.Wraps = append(request.Wraps, KeyWrap{Epoch: epoch, Domain: domain, Wrap: wrap, Sig: sig})
			} else {
				siteWraps = append(siteWraps, KeyWrap{Epoch: epoch, Domain: domain, Kid: member.Kid, Wrap: wrap, Sig: sig})
			}
		}
	}
	// The site keys go with the admission when the body allows it, else
	// through POST /wraps once the member is active (V2.8).
	inline := len(request.Wraps)+len(siteWraps) <= maxWrapsPerRequest
	if inline {
		for _, wrap := range siteWraps {
			wrap.Kid = ""
			request.Wraps = append(request.Wraps, wrap)
		}
	}
	if err := engine.admitMissingWraps(ctx, member.Kid, &request); err != nil && !IsAPIError(err, "not_pending") {
		return err
	}
	if !inline {
		if err := engine.addMissingWraps(ctx, siteWraps); err != nil {
			return fmt.Errorf("membre %s admis, envoi des clés de sites à reprendre : %w", member.Kid, err)
		}
	}
	engine.logf("relaysync: membre %s (%s, %s) admis", member.Label, member.Kind, member.Kid)
	return nil
}

// rekeyV2 rotates every domain (one global epoch): new keys for "*", every
// site domain held and every site named in an active claim, each wrapped to
// exactly the active members covering it.
func (engine *Engine) rekeyV2(ctx context.Context) error {
	if !engine.keyMaster() {
		return errors.New("seul le site principal ou un administrateur de tous les sites renouvelle les clés")
	}
	newEpoch := engine.epoch + 1
	domains := map[string]bool{DomainCommon: true}
	for _, domain := range engine.cfg.heldDomains(engine.epoch) {
		domains[domain] = true
	}
	var active []Member
	for _, listed := range engine.members {
		if listed.Status != StatusActive {
			continue
		}
		if _, revoked := engine.cfg.Revoked[listed.Kid]; revoked {
			return fmt.Errorf("le relais présente le membre révoqué %s comme actif : rotation de clé refusée", listed.Kid)
		}
		member, ok := engine.roster.Members[listed.Kid]
		if !ok {
			return fmt.Errorf("membre %s non vérifiable : rotation de clé impossible", listed.Kid)
		}
		active = append(active, member)
		if member.Sites != "*" {
			for _, site := range strings.Split(member.Sites, ",") {
				domains[site] = true
			}
		}
	}
	keys := map[string][]byte{}
	var wraps []KeyWrap
	for domain := range domains {
		keys[domain] = NewContentKey()
		for _, member := range active {
			if !ClaimCoversDomain(member.Sites, domain) {
				continue
			}
			public, _ := engine.roster.KeysOf(member.Kid)
			wrap, sig, err := WrapForV2(engine.identity, public, engine.cfg.Room, newEpoch, domain, keys[domain])
			if err != nil {
				return err
			}
			wraps = append(wraps, KeyWrap{Epoch: newEpoch, Domain: domain, Kid: member.Kid, Wrap: wrap, Sig: sig})
		}
	}
	// Keys are stored only once the relay accepted them (our own wraps
	// restore them after a crash).
	if err := engine.client.Rekey(ctx, newEpoch, wraps); err != nil {
		return err
	}
	for domain, key := range keys {
		engine.cfg.setDomainKey(newEpoch, domain, key)
	}
	engine.cfg.RekeyPending = false
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.epoch = newEpoch
	engine.noteEpoch(newEpoch)
	engine.setStatus(func(status *Status) { status.Epoch = newEpoch })
	return nil
}

// startBackfill replays the chain from the start once this member's claim
// gained sites (regrant) and the current keys of all its sites are held, so
// the history of the added sites is applied. Changes are idempotent upserts
// and deletes applied again in chain order.
func (engine *Engine) startBackfill(ctx context.Context) error {
	cfg := engine.cfg
	if cfg.Backfill == "" || !cfg.v2() || cfg.Status != StatusActive {
		return nil
	}
	if cfg.Sites != "*" {
		for _, site := range strings.Split(cfg.Sites, ",") {
			if cfg.domainKey(engine.epoch, site) == nil {
				engine.wantKeys = true // wraps of the added sites not sent yet
				return nil
			}
		}
	}
	if engine.state != nil {
		if err := engine.state.SaveRelayCursor(ctx, cfg.Room, 0, GenesisHash, 0); err != nil {
			return err
		}
	}
	engine.cursor, engine.curEpoch = Head{Hash: GenesisHash}, 0
	cfg.Backfill = ""
	if err := SaveConfig(engine.cfgPath, cfg); err != nil {
		return err
	}
	engine.logf("relaysync: sites ajoutés (%s) : relecture de l'historique", cfg.Sites)
	engine.syncStatusFromConfig()
	engine.setStatus(func(status *Status) { status.LastSeq = 0 })
	return nil
}

// Regrant upgrades an active member of a v2 room with more sites (V2.5):
// the owner (any kind, branch included) or an all-sites admin (clones it may
// manage) signs a new claim, then wraps every epoch's key of the member's
// sites so it reads their history. Only additions are possible: removing a
// site means revoking the instance (key rotation) and inviting it again.
// Calling it again with the same sites re-sends the wraps (retry).
func (engine *Engine) Regrant(ctx context.Context, kid string, sites []string) (Member, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.cfg.v2() {
		return Member{}, errors.New("l'ajout de sites à une installation demande un groupe en protocole 2")
	}
	if !engine.keyMaster() {
		return Member{}, errors.New("seul le site principal (ou un administrateur de tous les sites) peut attribuer des sites")
	}
	if err := engine.refresh(ctx); err != nil {
		return Member{}, err
	}
	member, ok := engine.roster.Members[kid]
	if _, revoked := engine.cfg.Revoked[kid]; !ok || revoked || member.Status != StatusActive || kid == engine.identity.Kid() {
		return Member{}, errors.New("installation introuvable, non vérifiable ou inactive")
	}
	newSites := SitesString(sites)
	switch {
	case member.Sites == "*":
		return Member{}, errors.New("cette installation couvre déjà tous les sites")
	case !SitesSubset(member.Sites, newSites):
		return Member{}, errors.New("seul l'ajout de sites est possible ; pour retirer un site, révoquez l'installation puis invitez-la de nouveau")
	case member.Kind == InstallBranch && engine.cfg.Role != RoleOwner:
		return Member{}, errors.New("seul le site principal (propriétaire du groupe) gère un site succursale")
	case !CanRevoke(engine.cfg.Role, engine.cfg.Sites, member.Role, member.Sites) ||
		!CanGrantKind(engine.cfg.Role, engine.cfg.Sites, engine.cfg.Role == RoleOwner, member.Role, newSites, member.Kind):
		return Member{}, errors.New("sites non autorisés pour cette installation (un site succursale ne reçoit jamais SITE-01 ni « tous les sites »)")
	}
	added := []string{}
	if newSites != "*" {
		for _, site := range strings.Split(newSites, ",") {
			if !validDomain(site) {
				return Member{}, fmt.Errorf("identifiant de site invalide : %s", site)
			}
			if !SitesCover(member.Sites, site) {
				added = append(added, site)
			}
		}
	}
	// Keys of the added sites exist before the claim names them.
	for _, site := range added {
		if _, err := engine.ensureDomainKey(ctx, site); err != nil {
			return Member{}, err
		}
	}
	oldSites := member.Sites
	if newSites != oldSites {
		keys, ok := engine.roster.KeysOf(kid)
		if !ok {
			return Member{}, errors.New("clés publiques de l'installation non vérifiables")
		}
		iat := max(engine.now().UnixMilli(), engine.latestPolicyTS()+1, member.IAT+1)
		request := RegrantRequest{Role: member.Role, Sites: newSites, Kind: member.Kind, IAT: iat,
			ClaimSig: B64(SignClaimV2(engine.identity, engine.cfg.Room, kid, member.Role, newSites, keys, iat, member.Kind))}
		if err := engine.client.Regrant(ctx, kid, request); err != nil {
			return Member{}, err
		}
		if err := engine.refresh(ctx); err != nil {
			return Member{}, err
		}
		if member = engine.roster.Members[kid]; member.Sites != newSites {
			return Member{}, errors.New("le relais n'a pas enregistré les nouveaux sites : nouvel essai nécessaire")
		}
	} else {
		oldSites = "" // retry: send every site's wraps again
	}
	keys, _ := engine.roster.KeysOf(kid)
	var wraps []KeyWrap
	for epoch := int64(1); epoch <= engine.epoch; epoch++ {
		for _, site := range engine.memberDomains(newSites, epoch)[1:] {
			if oldSites != "" && SitesCover(oldSites, site) {
				continue // already held by the member
			}
			key := engine.cfg.domainKey(epoch, site)
			if key == nil {
				continue
			}
			wrap, sig, err := WrapForV2(engine.identity, keys, engine.cfg.Room, epoch, site, key)
			if err != nil {
				return Member{}, err
			}
			wraps = append(wraps, KeyWrap{Epoch: epoch, Domain: site, Kid: kid, Wrap: wrap, Sig: sig})
		}
	}
	if err := engine.addWraps(ctx, wraps); err != nil {
		return Member{}, fmt.Errorf("sites attribués, mais l'envoi des clés a échoué (relancez la même attribution) : %w", err)
	}
	engine.logf("relaysync: sites de %s (%s) : %s", member.Label, kid, newSites)
	return member, nil
}

// maxWrapRetries bounds the « send only what is missing » loop below.
const maxWrapRetries = 256

// dropWrap removes the (epoch, domain) slot named by 409 wrap_exists.
func dropWrap(wraps []KeyWrap, apiErr *APIError) ([]KeyWrap, bool) {
	if apiErr == nil || apiErr.Code != "wrap_exists" || apiErr.Epoch <= 0 || apiErr.Domain == "" {
		return wraps, false
	}
	kept := wraps[:0:0]
	for _, wrap := range wraps {
		if wrap.Epoch != apiErr.Epoch || wrap.Domain != apiErr.Domain {
			kept = append(kept, wrap)
		}
	}
	return kept, len(kept) < len(wraps)
}

// admitMissingWraps admits with only the wraps the member is missing: a
// member re-joining after a revocation keeps the wraps it already had
// (first wrap wins, V2.10), so a slot the relay reports as taken
// (409 wrap_exists) is dropped and the rest sent again.
func (engine *Engine) admitMissingWraps(ctx context.Context, kid string, request *AdmitRequest) error {
	for range maxWrapRetries {
		err := engine.client.Admit(ctx, kid, *request)
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			return err
		}
		wraps, dropped := dropWrap(request.Wraps, apiErr)
		if !dropped {
			return err
		}
		request.Wraps = wraps
	}
	return errors.New("relaysync: trop de clés déjà présentes, admission abandonnée")
}

// addMissingWraps is addWraps that skips the slots already held.
func (engine *Engine) addMissingWraps(ctx context.Context, wraps []KeyWrap) error {
	for range maxWrapRetries {
		err := engine.addWraps(ctx, wraps)
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			return err
		}
		kept := wraps[:0:0]
		for _, wrap := range wraps {
			if wrap.Epoch != apiErr.Epoch || wrap.Domain != apiErr.Domain || apiErr.Code != "wrap_exists" {
				kept = append(kept, wrap)
			}
		}
		if len(kept) == len(wraps) {
			return err
		}
		wraps = kept
	}
	return errors.New("relaysync: trop de clés déjà présentes, envoi abandonné")
}
