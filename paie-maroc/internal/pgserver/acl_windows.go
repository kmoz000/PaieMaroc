//go:build windows

package pgserver

import (
	"context"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Modify: read, write, execute and delete, without changing permissions.
const accessModify windows.ACCESS_MASK = 0x1301BF

func currentUserSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// canElevate: already elevated, or an administrator under UAC (split token
// with a linked full token). Standard users have neither.
func canElevate() bool {
	token := windows.GetCurrentProcessToken()
	if token.IsElevated() {
		return true
	}
	linked, err := token.GetLinkedToken()
	if err != nil {
		return false
	}
	linked.Close()
	return true
}

// secureRoot removes inherited access from the cluster root (ProgramData lets
// BUILTIN\Users read) and grants only RootACL, as the folder's owner — no
// elevation. Existing installs are repaired when their DACL is too open.
func (server *Server) secureRoot(ctx context.Context) error {
	userSID, err := currentUserSID()
	if err != nil {
		return err
	}
	allowed := RootACL(userSID, server.serviceRegistered(ctx))
	root := server.cfg.Root
	sd, err := windows.GetNamedSecurityInfo(root, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	present := []string{}
	if dacl != nil {
		for i := uint32(0); i < uint32(dacl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				return err
			}
			present = append(present, (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String())
		}
	}
	if !ACLTooOpen(control&windows.SE_DACL_PROTECTED != 0, present, allowed) {
		return nil
	}
	entries := make([]windows.EXPLICIT_ACCESS, 0, len(allowed))
	for _, entry := range allowed {
		sid, err := windows.StringToSid(entry.SID)
		if err != nil {
			return err
		}
		mask := windows.ACCESS_MASK(windows.GENERIC_ALL)
		if entry.Access == "M" {
			mask = accessModify
		}
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: mask,
			AccessMode:        windows.SET_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	// PROTECTED: inheritance from ProgramData is cut; children inherit this DACL.
	if err := windows.SetNamedSecurityInfo(root, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("protection du dossier %s: %w", root, err)
	}
	server.logf("Droits du dossier PostgreSQL restreints à l'utilisateur, SYSTEM et Administrateurs.")
	return nil
}
