// Package osperm checks and requests the operating-system permissions Radex Paie & RH
// relies on: a writable data folder, writable Documents/Desktop/Downloads, inbound firewall access for the ZKTeco PUSH/ADMS
// collector, the network profile (Windows) or Local Network privacy (macOS), and
// printers. Requests always go through an explicit OS prompt (UAC elevation on
// Windows, System Settings on macOS); nothing is changed silently.
package osperm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Status values.
const (
	StatusOK      = "ok"
	StatusWarning = "warning"
	StatusMissing = "missing"
	StatusUnknown = "unknown"
	// StatusUnchecked: not probed yet because probing would show an OS prompt.
	StatusUnchecked = "unchecked"
)

// Identifiers of checks.
const (
	CheckDataDir        = "data_dir"
	CheckFirewall       = "firewall"
	CheckNetworkProfile = "network_profile"
	CheckLocalNetwork   = "local_network"
	CheckPrinters       = "printers"
)

// FirewallRuleName is the inbound rule created by the Windows installer
// (project.nsi, keep in sync);
// LegacyFirewallRuleName is the rule of pre-rename installations.
const (
	FirewallRuleName       = "Radex Paie & RH - Collecteur pointeuses"
	LegacyFirewallRuleName = "PaieMaroc - Collecteur pointeuses"
)

// Check is one permission line shown in the UI.
type Check struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Status      string `json:"status"`
	Detail      string `json:"detail"`
	ActionLabel string `json:"actionLabel,omitempty"`
	CanRequest  bool   `json:"canRequest"`
}

// Options describe the running installation.
type Options struct {
	OS            string   // runtime.GOOS
	DataDir       string   // application data directory
	Executable    string   // absolute path of the running executable
	CollectorPort int      // ADMS/PUSH port (0 when the collector is disabled)
	DeviceHosts   []string // host:port of configured LAN attendance devices
	// ProbeFiles allows touching the user folders on macOS, which shows the
	// privacy (TCC) prompts: only for an explicit « Vérifier / Autoriser ».
	ProbeFiles bool
}

// Runner executes an external command and returns its combined output.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// System is the permission service; every field is replaceable in tests.
// UserFolders and ProbeWrite drive the files check: when either is nil no user
// folder is probed (tests build System literals and never touch the real home).
type System struct {
	Run         Runner
	Dial        func(ctx context.Context, address string) error
	UserFolders func() []Folder
	ProbeWrite  func(dir string) error
}

// New returns a System backed by real commands and the real user folders
// (none in e2e builds, see userfolders_e2e.go).
func New() *System {
	return &System{Run: runCommand, Dial: dialTCP, UserFolders: defaultUserFolders, ProbeWrite: ProbeWrite}
}

func dialTCP(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := (&netDialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}

// Checks returns every check relevant on the current OS.
func (system *System) Checks(ctx context.Context, options Options) []Check {
	checks := []Check{checkDataDir(options.DataDir), system.filesCheck(ctx, options)}
	switch options.OS {
	case "windows":
		checks = append(checks,
			system.windowsFirewall(ctx, options),
			system.windowsNetworkProfile(ctx, options),
			system.printers(ctx, options))
	case "darwin":
		checks = append(checks,
			system.macLocalNetwork(ctx, options),
			system.macFirewall(ctx, options),
			system.printers(ctx, options))
	default:
		checks = append(checks, system.printers(ctx, options))
	}
	return checks
}

// Request triggers the OS prompt for one check and returns the refreshed state.
func (system *System) Request(ctx context.Context, id string, options Options) (Check, error) {
	var err error
	switch {
	case options.OS == "windows" && id == CheckFirewall:
		err = system.requestWindowsFirewall(ctx, options)
	case options.OS == "windows" && id == CheckFiles:
		err = system.requestWindowsFiles(ctx, options)
	case options.OS == "darwin" && id == CheckFiles:
		err = system.requestMacFiles(ctx, options)
	case options.OS == "windows" && id == CheckNetworkProfile:
		_, err = system.Run(ctx, "cmd", "/c", "start", "", "ms-settings:network-status")
	case options.OS == "windows" && id == CheckPrinters:
		_, err = system.Run(ctx, "cmd", "/c", "start", "", "ms-settings:printers")
	case options.OS == "darwin" && id == CheckLocalNetwork:
		_, err = system.Run(ctx, "open", "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork")
	case options.OS == "darwin" && id == CheckFirewall:
		_, err = system.Run(ctx, "open", "x-apple.systempreferences:com.apple.Network-Settings.extension?Firewall")
	case options.OS == "darwin" && id == CheckPrinters:
		_, err = system.Run(ctx, "open", "x-apple.systempreferences:com.apple.Print-Scan-Settings.extension")
	case id == CheckDataDir:
		if mkErr := os.MkdirAll(options.DataDir, 0o700); mkErr != nil {
			err = mkErr
		}
	default:
		return Check{}, fmt.Errorf("autorisation %q non disponible sur ce système", id)
	}
	if err != nil {
		return Check{}, err
	}
	for _, check := range system.Checks(ctx, options) {
		if check.ID == id {
			return check, nil
		}
	}
	return Check{}, errors.New("vérification introuvable après la demande")
}

func checkDataDir(dir string) Check {
	check := Check{ID: CheckDataDir, Label: "Dossier de données (base de paie)", ActionLabel: "Créer le dossier", CanRequest: true}
	if strings.TrimSpace(dir) == "" {
		check.Status, check.Detail = StatusUnknown, "Dossier de données non initialisé."
		return check
	}
	probe := filepath.Join(dir, ".radexpaierh-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		check.Status = StatusMissing
		check.Detail = fmt.Sprintf("Écriture impossible dans %s : %v. Vérifiez les droits du dossier ou l'antivirus (accès contrôlé aux dossiers).", dir, err)
		return check
	}
	_ = os.Remove(probe)
	check.Status, check.Detail, check.CanRequest = StatusOK, "Accès en écriture à "+dir, false
	return check
}

func (system *System) printers(ctx context.Context, options Options) Check {
	check := Check{ID: CheckPrinters, Label: "Imprimantes (bulletins, documents RH)", ActionLabel: "Ouvrir les réglages d'impression"}
	var out string
	var err error
	if options.OS == "windows" {
		out, err = system.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", "(Get-Printer | Measure-Object).Count")
	} else {
		out, err = system.Run(ctx, "lpstat", "-p")
	}
	count := countPrinters(options.OS, out)
	switch {
	case err != nil && count == 0 && options.OS != "windows":
		check.Status, check.Detail = StatusWarning, "Aucune imprimante installée : utilisez « Enregistrer en PDF »."
	case err != nil:
		check.Status, check.Detail = StatusUnknown, "Impossible de lister les imprimantes."
	case count == 0:
		check.Status, check.Detail = StatusWarning, "Aucune imprimante installée : utilisez « Enregistrer en PDF »."
	default:
		check.Status, check.Detail = StatusOK, fmt.Sprintf("%d imprimante(s) disponible(s).", count)
	}
	check.CanRequest = options.OS == "windows" || options.OS == "darwin"
	return check
}

// countPrinters parses `Get-Printer | Measure-Object` (Windows) or `lpstat -p` output.
func countPrinters(goos, out string) int {
	out = strings.TrimSpace(out)
	if goos == "windows" {
		var n int
		if _, err := fmt.Sscanf(out, "%d", &n); err == nil {
			return n
		}
		return 0
	}
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "printer ") || strings.HasPrefix(strings.TrimSpace(line), "imprimante ") {
			n++
		}
	}
	return n
}

// ParseNetworkCategories splits the output of
// `(Get-NetConnectionProfile).NetworkCategory -join ','`.
func ParseNetworkCategories(out string) []string {
	categories := []string{}
	for _, part := range strings.FieldsFunc(out, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		if part = strings.TrimSpace(part); part != "" {
			categories = append(categories, part)
		}
	}
	return categories
}

// FirewallRuleArgs returns the netsh arguments creating the inbound collector rule.
func FirewallRuleArgs(executable string) []string {
	return []string{"advfirewall", "firewall", "add", "rule",
		"name=" + FirewallRuleName, "dir=in", "action=allow",
		"program=" + executable, "protocol=TCP", "profile=private,domain", "enable=yes"}
}

// elevatedPowerShell builds a PowerShell command that runs netsh through a UAC prompt.
func elevatedPowerShell(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		// Inside a single-quoted PowerShell string, ' is escaped by doubling; netsh
		// values containing spaces need double quotes.
		value := strings.ReplaceAll(arg, "'", "''")
		if strings.ContainsAny(value, " ") {
			if k := strings.Index(value, "="); k >= 0 {
				value = value[:k+1] + `"` + value[k+1:] + `"`
			} else {
				value = `"` + value + `"`
			}
		}
		quoted[i] = value
	}
	return "Start-Process -FilePath netsh -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '" + strings.Join(quoted, " ") + "'"
}

func (system *System) windowsFirewall(ctx context.Context, options Options) Check {
	check := Check{ID: CheckFirewall, Label: "Pare-feu Windows (collecteur PUSH/ADMS)", ActionLabel: "Autoriser (UAC)", CanRequest: true}
	for _, name := range []string{FirewallRuleName, LegacyFirewallRuleName} {
		out, err := system.Run(ctx, "netsh", "advfirewall", "firewall", "show", "rule", "name="+name)
		if err == nil && strings.Contains(out, name) {
			check.Status, check.Detail, check.CanRequest = StatusOK, "Règle entrante active sur les réseaux privés et de domaine.", false
			return check
		}
	}
	if options.CollectorPort == 0 {
		check.Status = StatusWarning
		check.Detail = "Aucune règle pare-feu. Nécessaire uniquement si les pointeuses envoient leurs pointages (mode PUSH/ADMS)."
		return check
	}
	check.Status = StatusMissing
	check.Detail = fmt.Sprintf("Le collecteur écoute sur le port %d mais aucune règle n'autorise les pointeuses à le joindre.", options.CollectorPort)
	return check
}

func (system *System) requestWindowsFirewall(ctx context.Context, options Options) error {
	if strings.TrimSpace(options.Executable) == "" {
		return errors.New("chemin de l'application inconnu")
	}
	for _, name := range []string{FirewallRuleName, LegacyFirewallRuleName} {
		_, _ = system.Run(ctx, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+name)
	}
	if _, err := system.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		elevatedPowerShell(FirewallRuleArgs(options.Executable))); err != nil {
		return fmt.Errorf("autorisation pare-feu refusée ou annulée : %w", err)
	}
	return nil
}

func (system *System) windowsNetworkProfile(ctx context.Context, _ Options) Check {
	check := Check{ID: CheckNetworkProfile, Label: "Profil réseau Windows", ActionLabel: "Ouvrir les paramètres réseau", CanRequest: true}
	out, err := system.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-NetConnectionProfile).NetworkCategory -join ','")
	if err != nil {
		check.Status, check.Detail = StatusUnknown, "Profil réseau indisponible."
		return check
	}
	categories := ParseNetworkCategories(out)
	for _, category := range categories {
		if strings.EqualFold(category, "Public") {
			check.Status = StatusWarning
			check.Detail = "Réseau « Public » : Windows bloque les connexions entrantes des pointeuses. Passez le réseau de l'entreprise en « Privé »."
			return check
		}
	}
	if len(categories) == 0 {
		check.Status, check.Detail = StatusWarning, "Aucune connexion réseau active."
		return check
	}
	check.Status, check.Detail, check.CanRequest = StatusOK, "Réseau "+strings.Join(categories, ", ")+".", false
	return check
}

func (system *System) macLocalNetwork(ctx context.Context, options Options) Check {
	check := Check{ID: CheckLocalNetwork, Label: "Réseau local (pointeuses sur le LAN)", ActionLabel: "Ouvrir Confidentialité ▸ Réseau local", CanRequest: true}
	if len(options.DeviceHosts) == 0 {
		check.Status = StatusUnknown
		check.Detail = "macOS demandera l'accès au réseau local à la première connexion à une pointeuse : répondez « Autoriser »."
		return check
	}
	var lastErr error
	for _, host := range options.DeviceHosts {
		if err := system.Dial(ctx, host); err == nil {
			check.Status, check.Detail, check.CanRequest = StatusOK, "Pointeuse joignable ("+host+").", false
			return check
		} else {
			lastErr = err
		}
	}
	message := strings.ToLower(fmt.Sprint(lastErr))
	if strings.Contains(message, "no route to host") || strings.Contains(message, "permission denied") {
		check.Status = StatusMissing
		check.Detail = "macOS bloque l'accès au réseau local. Activez Radex Paie & RH dans Réglages ▸ Confidentialité et sécurité ▸ Réseau local."
		return check
	}
	check.Status = StatusWarning
	check.Detail = "Aucune pointeuse ne répond : vérifiez l'adresse, l'alimentation, ou l'autorisation Réseau local."
	return check
}

func (system *System) macFirewall(ctx context.Context, options Options) Check {
	check := Check{ID: CheckFirewall, Label: "Coupe-feu macOS (collecteur PUSH/ADMS)", ActionLabel: "Ouvrir les réglages du coupe-feu", CanRequest: true}
	out, err := system.Run(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate")
	switch {
	case err != nil:
		check.Status, check.Detail = StatusUnknown, "État du coupe-feu indisponible."
	case strings.Contains(strings.ToLower(out), "disabled") || strings.Contains(out, "State = 0"):
		check.Status, check.Detail, check.CanRequest = StatusOK, "Coupe-feu désactivé : les pointeuses peuvent joindre le collecteur.", false
	case options.CollectorPort == 0:
		check.Status, check.Detail = StatusOK, "Coupe-feu actif. Si vous activez le collecteur PUSH, acceptez l'invite « Autoriser les connexions entrantes »."
		check.CanRequest = false
	default:
		blocked, _ := system.Run(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getappblocked", options.Executable)
		if strings.Contains(strings.ToLower(blocked), "blocked") && !strings.Contains(strings.ToLower(blocked), "permitted") {
			check.Status = StatusMissing
			check.Detail = "Le coupe-feu bloque les connexions entrantes vers Radex Paie & RH. Autorisez l'application dans les réglages du coupe-feu."
		} else {
			check.Status, check.Detail, check.CanRequest = StatusOK, "Coupe-feu actif, Radex Paie & RH autorisé.", false
		}
	}
	return check
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	hideWindow(command)
	out, err := command.CombinedOutput()
	return string(out), err
}
